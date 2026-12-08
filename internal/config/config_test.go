package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	c, err := load(env(map[string]string{"PROWIKI_DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPAddr != ":8080" || c.DatabaseSchema != "prowiki" || !c.MigrateOnStart || c.DevMode {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.LogLevel != slog.LevelInfo || c.ShutdownTimeout != 15*time.Second {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestLoadErrors(t *testing.T) {
	cases := map[string]map[string]string{
		"missing db":   {},
		"bad schema":   {"PROWIKI_DATABASE_URL": "x", "PROWIKI_DATABASE_SCHEMA": "Bad-Schema"},
		"bad bool":     {"PROWIKI_DATABASE_URL": "x", "PROWIKI_DEV_MODE": "maybe"},
		"bad level":    {"PROWIKI_DATABASE_URL": "x", "PROWIKI_LOG_LEVEL": "loud"},
		"bad format":   {"PROWIKI_DATABASE_URL": "x", "PROWIKI_LOG_FORMAT": "xml"},
		"bad duration": {"PROWIKI_DATABASE_URL": "x", "PROWIKI_SHUTDOWN_TIMEOUT": "soon"},
		"bad max size": {"PROWIKI_DATABASE_URL": "x", "PROWIKI_ATTACHMENT_MAX_MB": "0"},
		"s3 no keys":   {"PROWIKI_DATABASE_URL": "x", "PROWIKI_S3_BUCKET": "files"},
	}
	for name, m := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := load(env(m)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestLoadAttachments(t *testing.T) {
	c, err := load(env(map[string]string{"PROWIKI_DATABASE_URL": "x"}))
	if err != nil || c.AttachmentMaxBytes != 25<<20 || c.S3Bucket != "" {
		t.Fatalf("defaults: %v %+v", err, c)
	}
	c, err = load(env(map[string]string{"PROWIKI_DATABASE_URL": "x", "PROWIKI_ATTACHMENT_MAX_MB": "100", "PROWIKI_S3_BUCKET": "files",
		"PROWIKI_S3_REGION": "eu-north-1", "PROWIKI_S3_ACCESS_KEY_ID": "k", "PROWIKI_S3_SECRET_ACCESS_KEY": "s"}))
	if err != nil || c.AttachmentMaxBytes != 100<<20 || c.S3Endpoint != "https://s3.eu-north-1.amazonaws.com" {
		t.Fatalf("s3: %v %+v", err, c)
	}
}

func TestBaseURLTrailingSlash(t *testing.T) {
	c, err := load(env(map[string]string{"PROWIKI_DATABASE_URL": "x", "PROWIKI_BASE_URL": "https://wiki.example.com/"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL != "https://wiki.example.com" {
		t.Fatalf("got %q", c.BaseURL)
	}
}

func TestLoadProviders(t *testing.T) {
	c, err := load(env(map[string]string{
		"PROWIKI_DATABASE_URL":             "x",
		"PROWIKI_OIDC_PROVIDERS":           "entra, kc",
		"PROWIKI_OIDC_ENTRA_TENANT_ID":     "t1",
		"PROWIKI_OIDC_ENTRA_CLIENT_ID":     "id",
		"PROWIKI_OIDC_ENTRA_CLIENT_SECRET": "secret",
		"PROWIKI_OIDC_ENTRA_GRAPH_SYNC":    "true",
		"PROWIKI_OIDC_KC_TYPE":             "keycloak",
		"PROWIKI_OIDC_KC_ISSUER":           "https://kc.example.com/realms/acme/",
		"PROWIKI_OIDC_KC_CLIENT_ID":        "prowiki",
		"PROWIKI_OIDC_KC_CLIENT_SECRET":    "s",
		"PROWIKI_OIDC_KC_GROUPS_CLAIM":     "roles",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.OIDCProviders) != 2 {
		t.Fatalf("got %d providers", len(c.OIDCProviders))
	}
	e, k := c.OIDCProviders[0], c.OIDCProviders[1]
	if e.Issuer != "https://login.microsoftonline.com/t1/v2.0" || e.Name != "Microsoft" || e.GroupsClaim != "groups" || !e.GraphSync || e.TenantID != "t1" {
		t.Fatalf("entra: %+v", e)
	}
	if k.Issuer != "https://kc.example.com/realms/acme" || k.Name != "Keycloak" || k.GroupsClaim != "roles" {
		t.Fatalf("keycloak: %+v", k)
	}
	if !e.TrustEmail || k.TrustEmail {
		t.Fatalf("trust email defaults: entra %v, keycloak %v", e.TrustEmail, k.TrustEmail)
	}
}

func TestLoadProviderTrustEmail(t *testing.T) {
	c, err := load(env(map[string]string{
		"PROWIKI_DATABASE_URL":          "x",
		"PROWIKI_OIDC_PROVIDERS":        "kc",
		"PROWIKI_OIDC_KC_TYPE":          "keycloak",
		"PROWIKI_OIDC_KC_ISSUER":        "https://kc.example.com/realms/acme",
		"PROWIKI_OIDC_KC_CLIENT_ID":     "prowiki",
		"PROWIKI_OIDC_KC_CLIENT_SECRET": "s",
		"PROWIKI_OIDC_KC_TRUST_EMAIL":   "true",
	}))
	if err != nil || !c.OIDCProviders[0].TrustEmail {
		t.Fatalf("got %+v %v", c.OIDCProviders, err)
	}
}

func TestLoadProvidersErrors(t *testing.T) {
	cases := map[string]map[string]string{
		"entra without tenant": {"PROWIKI_OIDC_PROVIDERS": "entra", "PROWIKI_OIDC_ENTRA_CLIENT_ID": "a", "PROWIKI_OIDC_ENTRA_CLIENT_SECRET": "b"},
		"missing secret":       {"PROWIKI_OIDC_PROVIDERS": "kc", "PROWIKI_OIDC_KC_TYPE": "keycloak", "PROWIKI_OIDC_KC_ISSUER": "https://x", "PROWIKI_OIDC_KC_CLIENT_ID": "a"},
		"unknown type":         {"PROWIKI_OIDC_PROVIDERS": "x", "PROWIKI_OIDC_X_TYPE": "saml"},
		"graph sync on keycloak": {"PROWIKI_OIDC_PROVIDERS": "kc", "PROWIKI_OIDC_KC_TYPE": "keycloak", "PROWIKI_OIDC_KC_ISSUER": "https://x",
			"PROWIKI_OIDC_KC_CLIENT_ID": "a", "PROWIKI_OIDC_KC_CLIENT_SECRET": "b", "PROWIKI_OIDC_KC_GRAPH_SYNC": "true"},
	}
	for name, m := range cases {
		t.Run(name, func(t *testing.T) {
			m["PROWIKI_DATABASE_URL"] = "x"
			if _, err := load(env(m)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestEntraTenantFromIssuer(t *testing.T) {
	c, err := load(env(map[string]string{
		"PROWIKI_DATABASE_URL":             "x",
		"PROWIKI_OIDC_PROVIDERS":           "entra",
		"PROWIKI_OIDC_ENTRA_ISSUER":        "https://login.microsoftonline.com/abc-123/v2.0",
		"PROWIKI_OIDC_ENTRA_CLIENT_ID":     "id",
		"PROWIKI_OIDC_ENTRA_CLIENT_SECRET": "secret",
		"PROWIKI_OIDC_ENTRA_GRAPH_SYNC":    "1",
	}))
	if err != nil || c.OIDCProviders[0].TenantID != "abc-123" || !c.OIDCProviders[0].GraphSync {
		t.Fatalf("%+v %v", c.OIDCProviders, err)
	}
}

func TestLoadBranding(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "logo.svg")
	if err := os.WriteFile(file, []byte("<svg/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := load(env(map[string]string{"PROWIKI_DATABASE_URL": "x", "PROWIKI_APP_NAME": " Ops Wiki ", "PROWIKI_ACCENT_COLOR": " #2E7D32 ", "PROWIKI_LOGO_FILE": file}))
	if err != nil || c.AppName != "Ops Wiki" || c.AccentColor != "#2e7d32" || c.LogoType != "image/svg+xml" || string(c.Logo) != "<svg/>" {
		t.Fatalf("%v %+v", err, c)
	}
	for _, bad := range []map[string]string{
		{"PROWIKI_LOGO_FILE": filepath.Join(dir, "missing.png")},
		{"PROWIKI_LOGO_FILE": filepath.Join(dir, "logo.txt")},
		{"PROWIKI_APP_NAME": strings.Repeat("x", 41)},
		{"PROWIKI_ACCENT_COLOR": "green"},
		{"PROWIKI_ACCENT_COLOR": "#2e7d3"},
	} {
		bad["PROWIKI_DATABASE_URL"] = "x"
		if _, err := load(env(bad)); err == nil {
			t.Fatalf("%v: expected error", bad)
		}
	}
}

func TestLoadBackup(t *testing.T) {
	c, err := load(env(map[string]string{"PROWIKI_DATABASE_URL": "x"}))
	if err != nil || c.BackupTarget != "" || c.BackupSchedule != "daily" || c.BackupHour != 2 || c.BackupKeep != 14 {
		t.Fatalf("defaults: %v %+v", err, c)
	}
	c, err = load(env(map[string]string{"PROWIKI_DATABASE_URL": "x", "PROWIKI_BACKUP_TARGET": "S3", "PROWIKI_BACKUP_SCHEDULE": "Sunday",
		"PROWIKI_BACKUP_HOUR": "23", "PROWIKI_BACKUP_KEEP": "30", "PROWIKI_BACKUP_PASSPHRASE": "sixteen chars ok"}))
	if err != nil || c.BackupTarget != "s3" || c.BackupSchedule != "sunday" || c.BackupHour != 23 || c.BackupKeep != 30 {
		t.Fatalf("set: %v %+v", err, c)
	}
	for _, m := range []map[string]string{
		{"PROWIKI_BACKUP_TARGET": "ftp", "PROWIKI_BACKUP_PASSPHRASE": "sixteen chars ok"},
		{"PROWIKI_BACKUP_TARGET": "local"},
		{"PROWIKI_BACKUP_TARGET": "local", "PROWIKI_BACKUP_PASSPHRASE": "too short"},
		{"PROWIKI_BACKUP_SCHEDULE": "hourly"},
		{"PROWIKI_BACKUP_HOUR": "24"},
		{"PROWIKI_BACKUP_KEEP": "0"},
	} {
		m["PROWIKI_DATABASE_URL"] = "x"
		if _, err := load(env(m)); err == nil {
			t.Errorf("%v: expected error", m)
		}
	}
}
