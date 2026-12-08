package sysconfig_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/sysconfig"
	"github.com/clbi/prowiki/internal/testdb"
)

var ctx = audit.WithActor(context.Background(), audit.SystemActor)

func patch(t *testing.T, js string) sysconfig.Patch {
	t.Helper()
	var p sysconfig.Patch
	if err := json.Unmarshal([]byte(js), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPatchJSON(t *testing.T) {
	var p sysconfig.Patch
	if err := json.Unmarshal([]byte(`{"nope": 1}`), &p); err == nil || !strings.Contains(err.Error(), `unknown field "nope"`) {
		t.Fatalf("unknown setting: %v", err)
	}
	p = patch(t, `{"digestHour": null, "sessionTtlMinutes": 60, "reset": ["smtp"]}`)
	if len(p.Values) != 1 || len(p.Reset) != 1 {
		t.Fatalf("patch: %+v", p)
	}
	off := func(js string) string { return strings.Join(patch(t, js).TurnsOff(), ",") }
	for js, want := range map[string]string{
		`{"s3": {"bucket": " "}}`:                  "s3",
		`{"reset": ["s3", "sharepoint"]}`:          "s3,sharepoint",
		`{"s3": {"bucket": "b"}}`:                  "",
		`{"localStorage": {"dir": ""}}`:            "local",
		`{"sharepoint": {"siteUrl": "https://x"}}`: "",
		`{"sharepoint": {"siteUrl": ""}}`:          "sharepoint",
	} {
		if got := off(js); got != want {
			t.Errorf("TurnsOff(%s) = %q, want %q", js, got, want)
		}
	}
	cur := sysconfig.Values{S3: sysconfig.S3{Bucket: "b", Endpoint: "https://s3.us-east-1.amazonaws.com", Region: "us-east-1", AccessKeyID: "k"},
		LocalStorage: sysconfig.LocalStorage{Dir: "/data"}, SharePoint: sysconfig.SharePoint{SiteURL: "https://x", Library: "Docs"}}
	moves := func(js string) string { return strings.Join(patch(t, js).Relocates(cur), ",") }
	for js, want := range map[string]string{
		`{"s3": {"bucket": "b", "accessKeyId": "new"}}`:                                "",
		`{"s3": {"bucket": "c", "accessKeyId": "k"}}`:                                  "s3",
		`{"s3": {"bucket": "b", "accessKeyId": "k", "prefix": "p"}}`:                   "s3",
		`{"localStorage": {"dir": "/data"}}`:                                           "",
		`{"localStorage": {"dir": "/elsewhere"}}`:                                      "local",
		`{"sharepoint": {"siteUrl": "https://x", "library": "Docs", "clientId": "c"}}`: "",
		`{"sharepoint": {"siteUrl": "https://x", "library": "Other"}}`:                 "sharepoint",
		`{"reset": ["s3"]}`: "s3",
	} {
		if got := moves(js); got != want {
			t.Errorf("Relocates(%s) = %q, want %q", js, got, want)
		}
	}
}

func TestEverySettingHasAnEnvVar(t *testing.T) {
	for _, name := range sysconfig.Names() {
		if !strings.HasPrefix(sysconfig.EnvVar(name), "PROWIKI_") {
			t.Errorf("%s: env var %q", name, sysconfig.EnvVar(name))
		}
	}
}

// The store, through its interface: environment locks, validation, saving,
// resetting and reading settings saved by earlier versions.
func TestStore(t *testing.T) {
	pool := testdb.New(t)
	cfg := config.Config{DefaultRole: "member", SessionTTL: 8 * time.Hour, SecretKey: "k"}
	env := map[string]string{"PROWIKI_DIGEST_HOUR": "7", "OPENAI_API_KEY": "sk-env"}
	cfg.OpenAIAPIKey = "sk-env"
	s, err := sysconfig.New(cfg, func(k string) string { return env[k] }, pool, nil)
	if err != nil {
		t.Fatal(err)
	}

	// A row saved before settings were described as a table still loads.
	if _, err := pool.Exec(ctx, `INSERT INTO app_settings (key, value) VALUES ('system', '{"defaultRole":"guest","sessionTtlMinutes":30,"digestHour":3,"localAccounts":false}')`); err != nil {
		t.Fatal(err)
	}
	if err := s.Load(ctx); err != nil {
		t.Fatal(err)
	}
	v := s.Current()
	if v.DefaultRole != "guest" || v.SessionTTLMinutes != 30 || v.DigestHour != 7 || v.OpenAIAPIKey != "sk-env" {
		t.Fatalf("loaded: role %s ttl %d digest %d (locked) openai %q", v.DefaultRole, v.SessionTTLMinutes, v.DigestHour, v.OpenAIAPIKey)
	}
	for js, msg := range map[string]string{
		`{"digestHour": 4}`:          "digestHour is set by the environment variable PROWIKI_DIGEST_HOUR",
		`{"openaiApiKey": "x"}`:      "openaiApiKey is set by the environment variable PROWIKI_OPENAI_API_KEY",
		`{"defaultRole": "admin"}`:   "the default role must be member or guest",
		`{"sessionTtlMinutes": 1}`:   "sessions must last 5 minutes to 90 days",
		`{"attachmentMaxMb": "big"}`: "attachmentMaxMb:",
		`{"smtp": {"host": "a b"}}`:  "host name without a port",
		`{"s3": {"bucket": "b"}}`:    "enter the access key id",
		`{"reset": ["nope"]}`:        `unknown setting "nope"`,
		`{"localAccounts": false}`:   "add an identity provider",
	} {
		_, err := s.Update(ctx, pool, patch(t, js), "")
		if !errors.Is(err, sysconfig.ErrInvalid) || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v", js, err)
		}
	}

	v, err = s.Update(ctx, pool, patch(t, `{"localAccounts": true, "attachmentMaxMb": 50, "anthropicApiKey": " sk-a ",
		"smtp": {"host": "mail.example.com", "from": "wiki@example.com", "password": "pw"}}`), "")
	if err != nil {
		t.Fatal(err)
	}
	if v.AttachmentMaxMB != 50 || v.AnthropicAPIKey != "sk-a" || v.SMTP.Port != 587 || v.SMTP.Password != "pw" || !v.LocalAccounts {
		t.Fatalf("saved: %+v", v)
	}
	// A fresh store reads the same values, with secrets sealed in the row.
	var raw string
	if err := pool.QueryRow(ctx, `SELECT value::text FROM app_settings WHERE key = 'system'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "sk-a") || strings.Contains(raw, `"pw"`) || !strings.Contains(raw, `"secrets"`) {
		t.Fatalf("stored row leaks or misses secrets: %s", raw)
	}
	other, err := sysconfig.New(cfg, func(k string) string { return env[k] }, pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if got := other.Current(); got.AnthropicAPIKey != "sk-a" || got.SMTP.Host != "mail.example.com" || got.DefaultRole != "guest" {
		t.Fatalf("reloaded: %+v", got)
	}

	// Leaving the password out keeps it; resetting email removes it.
	if v, err = s.Update(ctx, pool, patch(t, `{"smtp": {"host": "smtp.example.com", "from": "wiki@example.com"}}`), ""); err != nil || v.SMTP.Password != "pw" {
		t.Fatalf("keep password: %v %q", err, v.SMTP.Password)
	}
	if v, err = s.Update(ctx, pool, patch(t, `{"reset": ["smtp", "anthropicApiKey", "defaultRole"]}`), ""); err != nil {
		t.Fatal(err)
	}
	if v.SMTP.Host != "" || v.SMTP.Password != "" || v.AnthropicAPIKey != "" || v.DefaultRole != "member" {
		t.Fatalf("reset: %+v", v)
	}
}

func TestStorageChoice(t *testing.T) {
	var v sysconfig.Values
	if v.Storage() != "db" || v.StorageProblem() != nil {
		t.Fatalf("default: %s %v", v.Storage(), v.StorageProblem())
	}
	// A bucket set before the choice existed keeps files going to S3.
	v.S3.Bucket = "files"
	if v.Storage() != "s3" {
		t.Fatalf("legacy bucket: %s", v.Storage())
	}
	v.AttachmentStorage = "sharepoint"
	v.SharePoint = sysconfig.SharePoint{SiteURL: "https://contoso.sharepoint.com/sites/x", ProviderID: "entra"}
	if err := v.StorageProblem(); err == nil || !strings.Contains(err.Error(), "entra does not exist") {
		t.Fatalf("missing provider: %v", err)
	}
	v.Providers = []sysconfig.Provider{{OIDCProvider: config.OIDCProvider{ID: "entra", Type: "entra", TenantID: "t", ClientID: "c", ClientSecret: "s"}}}
	if tenant, client, secret, err := v.SharePointCredentials(); err != nil || tenant != "t" || client != "c" || secret != "s" {
		t.Fatalf("provider credentials: %s %s %s %v", tenant, client, secret, err)
	}
	v.SharePoint.ProviderID = ""
	if err := v.StorageProblem(); err == nil {
		t.Fatal("no credentials accepted")
	}
}

// Plain settings read their own environment variable, with a default and
// the same checks as a value saved in the app.
func TestEnvironmentValues(t *testing.T) {
	cfg := config.Config{DefaultRole: "member", SessionTTL: 8 * time.Hour}
	newStore := func(env map[string]string) (*sysconfig.Store, error) {
		return sysconfig.New(cfg, func(k string) string { return env[k] }, nil, nil)
	}
	s, err := newStore(nil)
	if err != nil {
		t.Fatal(err)
	}
	v := s.Current()
	if v.AttachmentMaxMB != 25 || v.DigestHour != 7 || !v.MembersCanCreateSpaces || v.SecurityAlertThreshold != 20 ||
		v.SecurityAlertWindowMinutes != 10 || v.SecurityBlockMinutes != 60 || v.SecurityAutoBlock || v.AppName != "" {
		t.Fatalf("defaults: %+v", v)
	}
	s, err = newStore(map[string]string{"PROWIKI_APP_NAME": " Ops Wiki ", "PROWIKI_ACCENT_COLOR": " #2E7D32 ", "PROWIKI_ATTACHMENT_MAX_MB": "100",
		"PROWIKI_DISABLED_SPACE_TYPES": "crm, support", "PROWIKI_ATTACHMENT_STORAGE": "S3", "PROWIKI_MEMBERS_CAN_CREATE_SPACES": "false"})
	if err != nil {
		t.Fatal(err)
	}
	v = s.Current()
	if v.AppName != "Ops Wiki" || v.Accent() != "#2e7d32" || v.AttachmentMaxMB != 100 || strings.Join(v.DisabledSpaceTypes, ",") != "crm,support" ||
		v.AttachmentStorage != "s3" || v.MembersCanCreateSpaces || !s.Locked(sysconfig.AttachmentMax) {
		t.Fatalf("from environment: %+v", v)
	}
	for env, want := range map[string]string{
		"PROWIKI_ATTACHMENT_MAX_MB":         "PROWIKI_ATTACHMENT_MAX_MB: the attachment limit must be 1 to 5120 MB",
		"PROWIKI_DIGEST_HOUR":               "PROWIKI_DIGEST_HOUR: must be a whole number",
		"PROWIKI_MEMBERS_CAN_CREATE_SPACES": "PROWIKI_MEMBERS_CAN_CREATE_SPACES: must be true or false",
		"PROWIKI_ACCENT_COLOR":              "PROWIKI_ACCENT_COLOR: the accent colour must look like #1f6f8b",
	} {
		val := map[string]string{"PROWIKI_ATTACHMENT_MAX_MB": "0", "PROWIKI_DIGEST_HOUR": "seven", "PROWIKI_MEMBERS_CAN_CREATE_SPACES": "maybe", "PROWIKI_ACCENT_COLOR": "green"}[env]
		if _, err := newStore(map[string]string{env: val}); err == nil || err.Error() != want {
			t.Errorf("%s=%s: got %v, want %s", env, val, err, want)
		}
	}
}
