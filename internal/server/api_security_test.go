package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/testdb"
)

type secEvent struct {
	ID       int64
	Category string
	Event    string
	Severity string
	Message  string
	IP       string
	Path     string
	Actor    *struct{ ID, Email string }
	Details  map[string]any
}

// send makes a request from a fixed client address, so the security log's
// per-address throttle is not shared with other tests.
func (c *apiClient) send(method, target, contentType, body string) int {
	c.t.Helper()
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.RemoteAddr = "203.0.113.77:4242"
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	if c.cookie != nil {
		r.AddCookie(c.cookie)
		r.Header.Set(auth.CSRFHeader, "1")
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, r)
	return rec.Code
}

func securityEvents(t *testing.T, c *apiClient, query string) []secEvent {
	t.Helper()
	var out struct {
		Events  []secEvent
		Last24h map[string]map[string]int
	}
	if code := c.do("GET", "/api/v1/security/events?"+query, "", &out); code != http.StatusOK {
		t.Fatalf("security events: %d", code)
	}
	return out.Events
}

func findEvent(list []secEvent, event string) *secEvent {
	for i := range list {
		if list[i].Event == event {
			return &list[i]
		}
	}
	return nil
}

func TestSecurityLog(t *testing.T) {
	pool := testdb.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DevMode: true, LocalAccounts: true,
		DefaultRole: "member", BootstrapAdminEmail: "admin@example.com"}
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: auth.NewService(cfg, pool, log), Frontend: http.NotFoundHandler(),
		Version: "test", MembersCanCreateSpaces: true, BaseURL: cfg.BaseURL, LocalAccounts: true})
	root := devLogin(t, h, "admin@example.com") // bootstrap superadmin
	member := devLogin(t, h, "member@example.com")
	anon := &apiClient{t: t, h: h}
	var me struct{ User struct{ ID string } }
	member.do("GET", "/api/v1/me", "", &me)

	// Only superadmins read the log.
	if code := member.do("GET", "/api/v1/security/events", "", nil); code != http.StatusForbidden {
		t.Fatalf("member reads security log: %d", code)
	}
	if code := root.do("GET", "/api/v1/security/events?severity=urgent", "", nil); code != http.StatusBadRequest {
		t.Fatalf("bad severity: %d", code)
	}

	// Attacks in the URL and in JSON bodies are logged, with who sent them.
	anon.send("GET", "/../../etc/passwd", "", "")
	anon.send("GET", "/.env", "", "")
	member.send("GET", "/api/v1/search?q=%3Cscript%3Ealert(1)%3C%2Fscript%3E", "", "")
	member.send("POST", "/api/v1/spaces", "application/json", `{"key":"XSS","name":"<img src=x onerror=alert(document.cookie)>"}`)
	member.send("POST", "/api/v1/spaces", "application/json", `{"key":`)

	// Failed sign-ins are logged; the password never is.
	anon.send("POST", "/auth/password/login", "application/json", `{"email":"admin@example.com' OR '1'='1","password":"hunter2-secret"}`)
	anon.send("POST", "/auth/password/login", "application/json", `{"email":"nobody@example.com","password":"hunter2-secret"}`)

	// Suspicious uploads are logged but still stored.
	root.do("POST", "/api/v1/spaces", `{"key":"DOC","name":"Docs"}`, nil)
	var pg struct{ ID string }
	root.do("POST", "/api/v1/spaces/DOC/pages", `{"title":"Architecture"}`, &pg)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "invoice.pdf.exe")
	_, _ = fw.Write([]byte("MZ\x90\x00 not really a program"))
	_ = mw.Close()
	if code := root.send("POST", "/api/v1/pages/"+pg.ID+"/attachments", mw.FormDataContentType(), buf.String()); code != http.StatusCreated {
		t.Fatalf("upload: %d", code)
	}

	// Denied API requests are logged.
	member.send("DELETE", "/api/v1/spaces/DOC", "", "")

	// Admin changes to users and permissions are logged.
	if code := root.do("PATCH", "/api/v1/admin/users/"+me.User.ID, `{"globalRole":"admin"}`, nil); code != http.StatusOK {
		t.Fatalf("role change: %d", code)
	}
	root.do("PUT", "/api/v1/spaces/DOC/members", `{"principalType":"user","principalId":"`+me.User.ID+`","role":"viewer"}`, nil)
	root.do("PUT", "/api/v1/crm/access/"+me.User.ID, `{"role":"viewer"}`, nil)
	root.do("POST", "/api/v1/me/tokens", `{"name":"ci"}`, nil)

	list := securityEvents(t, root, "limit=200")
	for _, want := range []struct{ event, category string }{
		{"request.path_traversal", "attack"},
		{"request.probe", "attack"},
		{"input.xss", "attack"},
		{"request.malformed", "attack"},
		{"input.sqli", "attack"},
		{"auth.login_failed", "auth"},
		{"upload.executable", "upload"},
		{"access.denied", "access"},
		{"user.role_change", "admin"},
		{"space.member_set", "admin"},
		{"crm.access.grant", "admin"},
		{"api_token.create", "admin"},
	} {
		e := findEvent(list, want.event)
		if e == nil {
			t.Errorf("no %s event in %+v", want.event, list)
			continue
		}
		if e.Category != want.category {
			t.Errorf("%s: category %s", want.event, e.Category)
		}
	}
	if e := findEvent(list, "user.role_change"); e != nil && (e.Severity != "high" || e.Actor == nil || e.Actor.Email != "admin@example.com") {
		t.Errorf("role change to admin: %+v", e)
	}
	if e := findEvent(list, "input.xss"); e != nil && (e.Actor == nil || e.Actor.ID != me.User.ID || e.IP != "203.0.113.77") {
		t.Errorf("xss event without actor or address: %+v", e)
	}
	if e := findEvent(list, "auth.login_failed"); e != nil && (e.Details["email"] != "nobody@example.com" || e.IP != "203.0.113.77") {
		t.Errorf("login failure: %+v", e)
	}
	if e := findEvent(list, "request.path_traversal"); e != nil && e.Severity != "high" {
		t.Errorf("path traversal severity: %+v", e)
	}

	// Secrets never reach the log.
	var dump string
	if err := pool.QueryRow(t.Context(), `SELECT coalesce(string_agg(message || path || details::text, ' '), '') FROM security_events`).Scan(&dump); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(dump, "hunter2-secret") {
		t.Fatal("password written to the security log")
	}
	var token struct{ Secret string }
	root.do("POST", "/api/v1/me/tokens", `{"name":"other"}`, &token)
	raw, _ := json.Marshal(securityEvents(t, root, "category=admin"))
	if token.Secret == "" || strings.Contains(string(raw), token.Secret) {
		t.Fatal("token secret written to the security log")
	}

	// Filters.
	for _, e := range securityEvents(t, root, "category=auth") {
		if e.Category != "auth" {
			t.Fatalf("category filter: %+v", e)
		}
	}
	for _, e := range securityEvents(t, root, "severity=high") {
		if e.Severity != "high" {
			t.Fatalf("severity filter: %+v", e)
		}
	}
	if got := securityEvents(t, root, "q=invoice.pdf.exe"); len(got) != 1 || got[0].Event != "upload.executable" {
		t.Fatalf("text search: %+v", got)
	}
	page := securityEvents(t, root, "limit=2")
	if len(page) != 2 {
		t.Fatalf("limit: %d", len(page))
	}
	next := securityEvents(t, root, "limit=2&before="+jsonNumber(page[1].ID))
	if len(next) == 0 || next[0].ID >= page[1].ID {
		t.Fatalf("paging: %+v", next)
	}
}

func jsonNumber(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
