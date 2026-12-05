package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/sysconfig"
	"github.com/clbi/prowiki/internal/testdb"
)

func TestSystemSettingsAPI(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: 8 * time.Hour, DevMode: true, DefaultRole: "member",
		BootstrapAdminEmail: "root@example.com", MembersCanCreateSpaces: true, AttachmentMaxBytes: 25 << 20, DigestHour: 7,
		SMTPPort: 587, SMTPTLS: "starttls", SecretKey: "test secret key"}
	env := map[string]string{"PROWIKI_DIGEST_HOUR": "7"}
	sys := sysconfig.New(cfg, func(k string) string { return env[k] }, pool, log)
	if err := sys.Load(ctx); err != nil {
		t.Fatal(err)
	}
	svc := auth.NewService(cfg, pool, log)
	svc.SetSystem(sys)
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: svc, Frontend: http.NotFoundHandler(), Version: "test", BaseURL: cfg.BaseURL, System: sys})

	root := devLogin(t, h, "root@example.com")
	ann := devLogin(t, h, "ann@example.com")
	bob := devLogin(t, h, "bob@example.com")
	var me struct {
		User struct{ ID, GlobalRole string }
	}
	root.do("GET", "/api/v1/me", "", &me)
	if me.User.GlobalRole != "superadmin" {
		t.Fatalf("bootstrap admin: %+v", me)
	}
	rootID := me.User.ID
	ann.do("GET", "/api/v1/me", "", &me)
	annID := me.User.ID
	bob.do("GET", "/api/v1/me", "", &me)
	bobID := me.User.ID

	// A superadmin makes Ann an admin. Admins manage users but not system
	// settings, and cannot hand out or touch the superadmin role.
	if code := root.do("PATCH", "/api/v1/admin/users/"+annID, `{"globalRole":"admin"}`, nil); code != 200 {
		t.Fatalf("make admin: %d", code)
	}
	for _, path := range []string{"/api/v1/admin/system-settings", "/api/v1/admin/ai-settings", "/api/v1/admin/scim"} {
		if code := ann.do("GET", path, "", nil); code != http.StatusForbidden {
			t.Fatalf("admin GET %s: %d", path, code)
		}
	}
	if code := ann.do("GET", "/api/v1/admin/users", "", nil); code != 200 {
		t.Fatalf("admin lists users: %d", code)
	}
	if code := ann.do("PATCH", "/api/v1/admin/users/"+bobID, `{"globalRole":"superadmin"}`, nil); code != http.StatusForbidden {
		t.Fatalf("admin grants superadmin: %d", code)
	}
	if code := ann.do("PATCH", "/api/v1/admin/users/"+rootID, `{"status":"disabled"}`, nil); code != http.StatusForbidden {
		t.Fatalf("admin disables superadmin: %d", code)
	}
	if code := ann.do("PATCH", "/api/v1/admin/users/"+bobID, `{"globalRole":"guest"}`, nil); code != 200 {
		t.Fatalf("admin changes member: %d", code)
	}
	if code := root.do("PATCH", "/api/v1/admin/users/"+rootID, `{"globalRole":"admin"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("superadmin demotes self: %d", code)
	}

	// Settings start from the environment; PROWIKI_DIGEST_HOUR locks one.
	var view struct {
		DefaultRole            string
		MembersCanCreateSpaces bool
		SessionTTLMinutes      int
		DigestHour             int
		SMTP                   struct {
			Host, From, TLS string
			Port            int
			PasswordSet     bool
		}
		APIKeys        map[string]bool
		Locked         map[string]string
		SecretsEnabled bool
	}
	if code := root.do("GET", "/api/v1/admin/system-settings", "", &view); code != 200 {
		t.Fatalf("get: %d", code)
	}
	if view.SessionTTLMinutes != 480 || view.DigestHour != 7 || view.Locked["digestHour"] != "PROWIKI_DIGEST_HOUR" || !view.SecretsEnabled || view.SMTP.Host != "" {
		t.Fatalf("view: %+v", view)
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"digestHour":9}`, nil); code != http.StatusBadRequest {
		t.Fatalf("locked setting: %d", code)
	}
	for _, bad := range []string{`{"defaultRole":"admin"}`, `{"sessionTtlMinutes":1}`, `{"smtp":{"host":"mail.example.com","from":"nope"}}`} {
		if code := root.do("PUT", "/api/v1/admin/system-settings", bad, nil); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", bad, code)
		}
	}

	// Members may no longer create spaces, and new users become guests.
	if code := root.do("PUT", "/api/v1/admin/system-settings",
		`{"membersCanCreateSpaces":false,"defaultRole":"guest","sessionTtlMinutes":60,
		  "smtp":{"host":"mail.example.com","username":"prowiki","password":"smtp-pass-123","from":"ProWiki <wiki@example.com>"},
		  "anthropicApiKey":"sk-ant-secret-456"}`, &view); code != 200 {
		t.Fatalf("save: %d", code)
	}
	if view.MembersCanCreateSpaces || view.DefaultRole != "guest" || view.SMTP.Port != 587 || view.SMTP.TLS != "starttls" || !view.SMTP.PasswordSet ||
		!view.APIKeys["anthropicApiKey"] || view.APIKeys["openaiApiKey"] {
		t.Fatalf("saved: %+v", view)
	}
	if code := root.do("PATCH", "/api/v1/admin/users/"+bobID, `{"globalRole":"member"}`, nil); code != 200 {
		t.Fatalf("member again: %d", code)
	}
	if code := bob.do("POST", "/api/v1/spaces", `{"key":"BOB","name":"Bob"}`, nil); code != http.StatusForbidden {
		t.Fatalf("member creates space: %d", code)
	}
	carol := devLogin(t, h, "carol@example.com")
	carol.do("GET", "/api/v1/me", "", &me)
	if me.User.GlobalRole != "guest" {
		t.Fatalf("new user role: %s", me.User.GlobalRole)
	}

	// Secrets are encrypted at rest and never written to the audit log.
	var stored, audits string
	if err := pool.QueryRow(ctx, `SELECT value::text FROM app_settings WHERE key = 'system'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT coalesce(string_agg(coalesce(before::text, '') || coalesce(after::text, ''), ''), '') FROM audit_log WHERE object_id = 'system'`).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{stored, audits} {
		if strings.Contains(s, "smtp-pass-123") || strings.Contains(s, "sk-ant-secret-456") {
			t.Fatalf("secret in plain text: %s", s)
		}
	}
	if audits == "" {
		t.Fatal("no audit entry")
	}

	// Another replica loads and decrypts the same settings.
	other := sysconfig.New(cfg, func(k string) string { return env[k] }, pool, log)
	if err := other.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if v := other.Current(); v.SMTP.Password != "smtp-pass-123" || v.AnthropicAPIKey != "sk-ant-secret-456" || v.SessionTTL() != time.Hour || v.DigestHour != 7 {
		t.Fatalf("reloaded: %+v", v)
	}

	// Keeping the password: a nil password leaves it; reset goes back to the environment.
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"smtp":{"host":"smtp.example.com","from":"wiki@example.com","tls":"tls"}}`, &view); code != 200 ||
		!view.SMTP.PasswordSet || view.SMTP.Port != 465 {
		t.Fatalf("keep password: %d %+v", code, view)
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"reset":["smtp","membersCanCreateSpaces"],"anthropicApiKey":""}`, &view); code != 200 ||
		view.SMTP.Host != "" || view.SMTP.PasswordSet || !view.MembersCanCreateSpaces || view.APIKeys["anthropicApiKey"] {
		t.Fatalf("reset: %d %+v", code, view)
	}
	if code := root.do("POST", "/api/v1/admin/system-settings/test-email", "", nil); code != http.StatusBadRequest {
		t.Fatalf("test email without SMTP: %d", code)
	}
}

func TestSystemSettingsWithoutSecretKey(t *testing.T) {
	pool := testdb.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DevMode: true, DefaultRole: "member", BootstrapAdminEmail: "root@example.com"}
	sys := sysconfig.New(cfg, func(k string) string {
		if k == "OPENAI_API_KEY" {
			return "sk-env"
		}
		return ""
	}, pool, log)
	svc := auth.NewService(cfg, pool, log)
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: svc, Frontend: http.NotFoundHandler(), Version: "test", BaseURL: cfg.BaseURL, System: sys})
	root := devLogin(t, h, "root@example.com")
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"anthropicApiKey":"sk-1"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("secret without key: %d", code)
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"openaiApiKey":""}`, nil); code != http.StatusBadRequest {
		t.Fatalf("locked key: %d", code)
	}
	var view struct {
		SecretsEnabled bool
		Locked         map[string]string
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"smtp":{"host":"mail.example.com","from":"wiki@example.com"}}`, &view); code != 200 ||
		view.SecretsEnabled || view.Locked["openaiApiKey"] != "PROWIKI_OPENAI_API_KEY" {
		t.Fatalf("smtp without password: %d %+v", code, view)
	}
}
