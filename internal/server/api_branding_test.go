package server

import (
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/sysconfig"
	"github.com/clbi/prowiki/internal/testdb"
)

func TestBranding(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: 8 * time.Hour, DevMode: true, DefaultRole: "member",
		BootstrapAdminEmail: "root@example.com", AttachmentMaxBytes: 25 << 20, DigestHour: 7, SMTPPort: 587, SMTPTLS: "starttls"}
	sys := sysconfig.New(cfg, func(string) string { return "" }, pool, log)
	if err := sys.Load(ctx); err != nil {
		t.Fatal(err)
	}
	svc := auth.NewService(cfg, pool, log)
	svc.SetSystem(sys)
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: svc, Frontend: http.NotFoundHandler(), Version: "test", BaseURL: cfg.BaseURL, System: sys})
	root := devLogin(t, h, "root@example.com")
	bob := devLogin(t, h, "bob@example.com")
	anon := &apiClient{t: t, h: h}

	var b struct{ Name, LogoURL, AccentColor string }
	if code := anon.do("GET", "/api/v1/branding", "", &b); code != 200 || b.Name != "ProWiki" || b.LogoURL != "" || b.AccentColor != "" {
		t.Fatalf("default: %d %+v", code, b)
	}
	def := httptest.NewRecorder()
	h.ServeHTTP(def, httptest.NewRequest("GET", "/api/v1/branding/logo", nil))
	if def.Code != 200 || def.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("default logo: %d %v", def.Code, def.Header())
	}

	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10"/></svg>`
	logo := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg))
	body := `{"appName":"Acme Handbook","accentColor":"#7A1F5C","logo":"` + logo + `"}`
	if code := bob.do("PUT", "/api/v1/admin/system-settings", body, nil); code != http.StatusForbidden {
		t.Fatalf("member sets branding: %d", code)
	}
	for _, bad := range []string{
		`{"appName":""}`, `{"appName":" Acme"}`, `{"appName":"` + strings.Repeat("x", 41) + `"}`,
		`{"accentColor":"red"}`, `{"accentColor":"#12345"}`, `{"accentColor":"#12345g"}`, `{"accentColor":""}`,
		`{"logo":"data:text/html;base64,PGI+"}`, `{"logo":"https://example.com/logo.png"}`, `{"logo":"data:image/png;base64,***"}`,
	} {
		if code := root.do("PUT", "/api/v1/admin/system-settings", bad, nil); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", bad, code)
		}
	}
	var view struct{ AppName, LogoURL, AccentColor string }
	if code := root.do("PUT", "/api/v1/admin/system-settings", body, &view); code != 200 || view.AppName != "Acme Handbook" || view.AccentColor != "#7a1f5c" ||
		!strings.HasPrefix(view.LogoURL, "/api/v1/branding/logo?v=") {
		t.Fatalf("save: %d %+v", code, view)
	}
	if code := anon.do("GET", "/api/v1/branding", "", &b); code != 200 || b.Name != "Acme Handbook" || b.LogoURL != view.LogoURL || b.AccentColor != "#7a1f5c" {
		t.Fatalf("custom: %d %+v", code, b)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", b.LogoURL, nil))
	if rec.Code != 200 || rec.Body.String() != svg || rec.Header().Get("Content-Type") != "image/svg+xml" ||
		!strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("logo: %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	r := httptest.NewRequest("GET", b.LogoURL, nil)
	r.Header.Set("If-None-Match", rec.Header().Get("ETag"))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != http.StatusNotModified {
		t.Fatalf("etag: %d", rec.Code)
	}

	// The audit log keeps a hash of the logo, not the image.
	var audits string
	if err := pool.QueryRow(ctx, `SELECT coalesce(string_agg(after::text, ''), '') FROM audit_log WHERE object_id = 'system'`).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(audits, "base64") || !strings.Contains(audits, "sha256:") {
		t.Fatalf("audit: %s", audits)
	}

	// Removing the logo and resetting the name bring the defaults back.
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"logo":"","reset":["appName","accentColor"]}`, &view); code != 200 || view.AppName != "" || view.LogoURL != "" || view.AccentColor != "" {
		t.Fatalf("reset: %d %+v", code, view)
	}
	if anon.do("GET", "/api/v1/branding", "", &b); b.Name != "ProWiki" || b.LogoURL != "" || b.AccentColor != "" {
		t.Fatalf("after reset: %+v", b)
	}
}

// PROWIKI_APP_NAME and PROWIKI_LOGO_FILE lock the settings.
func TestBrandingFromEnvironment(t *testing.T) {
	cfg := config.Config{AppName: "Ops Wiki", AccentColor: "#2e7d32", Logo: []byte("\x89PNG"), LogoType: "image/png"}
	env := map[string]string{"PROWIKI_APP_NAME": "Ops Wiki", "PROWIKI_ACCENT_COLOR": "#2e7d32", "PROWIKI_LOGO_FILE": "/etc/logo.png"}
	sys := sysconfig.New(cfg, func(k string) string { return env[k] }, nil, nil)
	v := sys.Current()
	if ct, data, ok := v.LogoImage(); v.Name() != "Ops Wiki" || !ok || ct != "image/png" || string(data) != "\x89PNG" {
		t.Fatalf("values: %q %q %q %v", v.Name(), ct, data, ok)
	}
	if v.Accent() != "#2e7d32" {
		t.Fatalf("accent: %q", v.Accent())
	}
	if !sys.Locked(sysconfig.AppName) || !sys.Locked(sysconfig.Logo) || !sys.Locked(sysconfig.AccentColor) {
		t.Fatal("not locked")
	}
}
