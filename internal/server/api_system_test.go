package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/sysconfig"
	"github.com/clbi/prowiki/internal/testdb"
)

func TestSystemSettingsAPI(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: 8 * time.Hour, DevMode: true, DefaultRole: "member",
		BootstrapAdminEmail: "root@example.com",
		SMTPPort:            587, SMTPTLS: "starttls", SecretKey: "test secret key"}
	env := map[string]string{"PROWIKI_DIGEST_HOUR": "7"}
	sys := newSystem(t, cfg, func(k string) string { return env[k] }, pool, log)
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
	other := newSystem(t, cfg, func(k string) string { return env[k] }, pool, log)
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
	sys := newSystem(t, cfg, func(k string) string {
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

func TestSystemSettingsSignIn(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	// A minimal OpenID provider for discovery.
	var issuer string
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/openid-configuration" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"issuer":"` + issuer + `","authorization_endpoint":"` + issuer + `/auth","token_endpoint":"` + issuer + `/token","jwks_uri":"` + issuer + `/jwks","id_token_signing_alg_values_supported":["RS256"]}`))
	}))
	defer idp.Close()
	issuer = idp.URL

	envProv := config.OIDCProvider{ID: "entra", Type: "entra", Name: "Microsoft", Issuer: "https://login.microsoftonline.com/t1/v2.0", TenantID: "t1",
		ClientID: "app", ClientSecret: "env-secret", GroupsClaim: "groups", Scopes: []string{"openid"}}
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DevMode: true, DefaultRole: "member", BootstrapAdminEmail: "root@example.com",
		SecretKey: "k", OIDCProviders: []config.OIDCProvider{envProv}, LocalAccounts: true}
	env := map[string]string{"PROWIKI_OIDC_PROVIDERS": "entra"}
	sys := newSystem(t, cfg, func(k string) string { return env[k] }, pool, log)
	svc := auth.NewService(cfg, pool, log)
	svc.SetSystem(sys)
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: svc, Frontend: http.NotFoundHandler(), Version: "test", BaseURL: cfg.BaseURL, System: sys})
	root := devLogin(t, h, "root@example.com")
	anon := &apiClient{t: t, h: h}

	type provider struct {
		ID, Type, Name, Issuer, ClientID, CallbackURL string
		FromEnv, TrustEmail                           bool
	}
	var view struct {
		LocalAccounts bool
		Providers     []provider
		Locked        map[string]string
	}
	root.do("GET", "/api/v1/admin/system-settings", "", &view)
	if len(view.Providers) != 1 || !view.Providers[0].FromEnv || !view.LocalAccounts {
		t.Fatalf("start: %+v", view)
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings/providers/entra", `{"type":"keycloak","issuer":"https://x","clientId":"a","clientSecret":"b"}`, nil); code != 400 {
		t.Fatalf("change env provider: %d", code)
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings/providers/kc", `{"type":"keycloak","issuer":"`+issuer+`","clientId":"prowiki"}`, nil); code != 400 {
		t.Fatalf("no secret: %d", code)
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings/providers/kc",
		`{"type":"keycloak","name":"Company login","issuer":"`+issuer+`/","clientId":"prowiki","clientSecret":"kc-secret-789","groupsClaim":"realm_access.roles"}`, &view); code != 200 {
		t.Fatalf("add: %d", code)
	}
	if len(view.Providers) != 2 || view.Providers[1].Issuer != issuer || view.Providers[1].CallbackURL != "http://prowiki.test/auth/callback/kc" || !view.LocalAccounts {
		t.Fatalf("added: %+v", view)
	}
	if view.Providers[1].TrustEmail {
		t.Fatalf("keycloak should not trust emails by default: %+v", view.Providers[1])
	}
	var stored string
	if err := pool.QueryRow(ctx, `SELECT value::text FROM app_settings WHERE key = 'system'`).Scan(&stored); err != nil || strings.Contains(stored, "kc-secret-789") {
		t.Fatalf("stored: %v %s", err, stored)
	}

	// The new provider shows on the login page and starts a sign-in at once.
	var providers struct {
		Providers  []struct{ ID, Name string }
		LocalLogin bool
	}
	anon.do("GET", "/auth/providers", "", &providers)
	if len(providers.Providers) != 2 || providers.Providers[1].Name != "Company login" || !providers.LocalLogin {
		t.Fatalf("login page: %+v", providers)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/auth/login/kc", nil))
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), issuer+"/auth?") {
		t.Fatalf("login: %d %s", rec.Code, rec.Header().Get("Location"))
	}

	// Renaming keeps the secret.
	if code := root.do("PUT", "/api/v1/admin/system-settings/providers/kc", `{"type":"keycloak","name":"SSO","issuer":"`+issuer+`","clientId":"prowiki"}`, nil); code != 200 {
		t.Fatalf("rename: %d", code)
	}
	other := newSystem(t, cfg, func(k string) string { return env[k] }, pool, log)
	if err := other.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if p, ok := other.Current().Provider("kc"); !ok || p.ClientSecret != "kc-secret-789" || p.Name != "SSO" {
		t.Fatalf("reloaded: %+v", p)
	}

	// Trusting the provider's emails is a choice that survives a reload.
	if code := root.do("PUT", "/api/v1/admin/system-settings/providers/kc", `{"type":"keycloak","name":"SSO","issuer":"`+issuer+`","clientId":"prowiki","trustEmail":true}`, &view); code != 200 || !view.Providers[1].TrustEmail {
		t.Fatalf("trust email: %d %+v", code, view.Providers)
	}
	if err := other.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if p, _ := other.Current().Provider("kc"); !p.TrustEmail {
		t.Fatalf("reloaded trust email: %+v", p)
	}

	// Password sign-in can be turned off now that providers exist; its
	// endpoints then answer 404.
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"localAccounts":false}`, &view); code != 200 || view.LocalAccounts {
		t.Fatalf("local off: %d", code)
	}
	r := httptest.NewRequest("POST", "/auth/password/login", strings.NewReader(`{"email":"root@example.com","password":"x"}`))
	r.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("password login while off: %d", rec.Code)
	}
	var check struct {
		OK    bool
		Error string
	}
	if code := root.do("POST", "/api/v1/admin/system-settings/providers/check", `{"issuer":"`+issuer+`"}`, &check); code != 200 || !check.OK {
		t.Fatalf("check: %d %+v", code, check)
	}
	if code := root.do("DELETE", "/api/v1/admin/system-settings/providers/kc", "", nil); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	if code := root.do("DELETE", "/api/v1/admin/system-settings/providers/kc", "", nil); code != 404 {
		t.Fatalf("delete again: %d", code)
	}
}

func TestSystemSettingsLockout(t *testing.T) {
	pool := testdb.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DevMode: true, DefaultRole: "member", BootstrapAdminEmail: "root@example.com",
		SecretKey: "k", LocalAccounts: true}
	sys := newSystem(t, cfg, func(string) string { return "" }, pool, log)
	svc := auth.NewService(cfg, pool, log)
	svc.SetSystem(sys)
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: svc, Frontend: http.NotFoundHandler(), Version: "test", BaseURL: cfg.BaseURL, System: sys})
	root := devLogin(t, h, "root@example.com")
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"localAccounts":false}`, nil); code != 400 {
		t.Fatalf("turn off the only way to sign in: %d", code)
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings/providers/kc", `{"type":"keycloak","issuer":"https://kc.example.com/realms/x","clientId":"a","clientSecret":"b"}`, nil); code != 200 {
		t.Fatalf("add: %d", code)
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"localAccounts":false}`, nil); code != 200 {
		t.Fatalf("off: %d", code)
	}
	if code := root.do("DELETE", "/api/v1/admin/system-settings/providers/kc", "", nil); code != 400 {
		t.Fatalf("delete the last provider: %d", code)
	}
}

func TestSystemSettingsS3(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	// An in-memory, path-style S3 that only checks that requests are signed.
	var mu sync.Mutex
	objects := map[string][]byte{}
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AKIA1/") {
			http.Error(w, "unsigned", http.StatusForbidden)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "PUT":
			b, _ := io.ReadAll(r.Body)
			objects[r.URL.Path] = b
		case "GET":
			b, ok := objects[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(b)
		case "DELETE":
			delete(objects, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer s3.Close()

	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DevMode: true, DefaultRole: "member", BootstrapAdminEmail: "root@example.com",
		SecretKey: "k"}
	sys := newSystem(t, cfg, func(string) string { return "" }, pool, log)
	svc := auth.NewService(cfg, pool, log)
	svc.SetSystem(sys)
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: svc, Frontend: http.NotFoundHandler(), Version: "test", BaseURL: cfg.BaseURL, System: sys})
	root := devLogin(t, h, "root@example.com")

	settings := `"bucket":"files","endpoint":"` + s3.URL + `","region":"eu-north-1","accessKeyId":"AKIA1","pathStyle":true,"prefix":"prowiki/"`
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"s3":{`+settings+`}}`, nil); code != 400 {
		t.Fatalf("no secret: %d", code)
	}
	var check struct {
		OK    bool
		Error string
	}
	if code := root.do("POST", "/api/v1/admin/system-settings/s3/check", `{`+settings+`,"secretAccessKey":"s3-secret-321"}`, &check); code != 200 || !check.OK || len(objects) != 0 {
		t.Fatalf("check: %d %+v %v", code, check, objects)
	}
	var view struct {
		S3 struct {
			Bucket      string
			SecretSet   bool
			StoredFiles int
		}
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"s3":{`+settings+`,"secretAccessKey":"s3-secret-321"}}`, &view); code != 200 ||
		view.S3.Bucket != "files" || !view.S3.SecretSet {
		t.Fatalf("save: %d %+v", code, view)
	}

	// New attachments go to the bucket and download from it.
	root.do("POST", "/api/v1/spaces", `{"key":"DOC","name":"Docs"}`, nil)
	var pg struct{ ID string }
	root.do("POST", "/api/v1/spaces/DOC/pages", `{"title":"Notes"}`, &pg)
	code, list := root.uploadFiles("/api/v1/pages/"+pg.ID+"/attachments", map[string]string{"notes.txt": "hello s3"})
	if code != http.StatusCreated || len(list) != 1 {
		t.Fatalf("upload: %d", code)
	}
	if b := objects["/files/prowiki/attachments/"+list[0].ID]; string(b) != "hello s3" {
		t.Fatalf("objects: %v", objects)
	}
	if rec := root.download(list[0].URL); rec.Code != 200 || rec.Body.String() != "hello s3" {
		t.Fatalf("download: %d %s", rec.Code, rec.Body)
	}
	root.do("GET", "/api/v1/admin/system-settings", "", &view)
	if view.S3.StoredFiles != 1 {
		t.Fatalf("stored files: %+v", view.S3)
	}
	// With files in the bucket, S3 cannot be turned off.
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"s3":{"bucket":""}}`, nil); code != 400 {
		t.Fatalf("turn off: %d", code)
	}
	var stored string
	if err := pool.QueryRow(ctx, `SELECT value::text FROM app_settings WHERE key = 'system'`).Scan(&stored); err != nil || strings.Contains(stored, "s3-secret-321") {
		t.Fatalf("stored: %v %s", err, stored)
	}
	if code := root.do("POST", "/api/v1/admin/system-settings/s3/check", `{"bucket":"files","endpoint":"`+s3.URL+`","accessKeyId":"WRONG","pathStyle":true}`, &check); code != 200 || check.OK {
		t.Fatalf("bad check: %+v", check)
	}
}

// newSystem is sysconfig.New for tests.
func newSystem(t testing.TB, cfg config.Config, getenv func(string) string, db identity.DB, log *slog.Logger) *sysconfig.Store {
	t.Helper()
	s, err := sysconfig.New(cfg, getenv, db, log)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
