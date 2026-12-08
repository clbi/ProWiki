package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/security"
	"github.com/clbi/prowiki/internal/securityalert"
	"github.com/clbi/prowiki/internal/sysconfig"
	"github.com/clbi/prowiki/internal/testdb"
)

// from makes a request from the given client address.
func (c *apiClient) from(ip, method, target, body string) int {
	c.t.Helper()
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.RemoteAddr = net.JoinHostPort(ip, "5555")
	r.Header.Set("Content-Type", "application/json")
	if c.cookie != nil {
		r.AddCookie(c.cookie)
		r.Header.Set(auth.CSRFHeader, "1")
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, r)
	return rec.Code
}

func TestSecurityAlertsAndBlocks(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DevMode: true, DefaultRole: "member",
		BootstrapAdminEmail: "root@example.com", SecurityAlertThreshold: 20, SecurityAlertWindowMinutes: 10, SecurityBlockMinutes: 60}
	sys := sysconfig.New(cfg, func(string) string { return "" }, pool, log)
	if err := sys.Load(ctx); err != nil {
		t.Fatal(err)
	}
	svc := auth.NewService(cfg, pool, log)
	svc.SetSystem(sys)
	blocks := &security.Blocklist{DB: pool, Refresh: time.Hour}
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: svc, Frontend: http.NotFoundHandler(), Version: "test", BaseURL: cfg.BaseURL,
		System: sys, Blocklist: blocks})
	root := devLogin(t, h, "root@example.com")
	member := devLogin(t, h, "member@example.com")
	anon := &apiClient{t: t, h: h}

	// Superadmins change the alert settings like other system settings.
	if code := member.do("PUT", "/api/v1/admin/system-settings", `{"securityAlertThreshold":3}`, nil); code != http.StatusForbidden {
		t.Fatalf("member changes alert settings: %d", code)
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"securityAlertWindowMinutes":0}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bad window: %d", code)
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings",
		`{"securityAlertThreshold":3,"securityAlertWindowMinutes":15,"securityAutoBlock":true,"securityBlockMinutes":30}`, nil); code != http.StatusOK {
		t.Fatalf("alert settings: %d", code)
	}
	var ov struct {
		Buckets []struct {
			Start  time.Time
			Counts map[string]int
		}
		TopAddresses []struct {
			IP      string
			Count   int
			Blocked bool
		}
		Blocks []struct {
			IP, Reason string
			Automatic  bool
		}
		Alerts struct {
			Threshold, WindowMinutes, BlockMinutes int
			AutoBlock                              bool
		}
	}
	if code := root.do("GET", "/api/v1/security/overview", "", &ov); code != 200 || ov.Alerts.Threshold != 3 || !ov.Alerts.AutoBlock ||
		ov.Alerts.WindowMinutes != 15 || len(ov.Buckets) != 24 {
		t.Fatalf("overview: %d %+v", code, ov.Alerts)
	}
	if code := member.do("GET", "/api/v1/security/overview", "", nil); code != http.StatusForbidden {
		t.Fatalf("member overview: %d", code)
	}

	// An attacker probes from one address; nothing is raised below the threshold.
	const attacker = "198.51.100.23"
	anon.from(attacker, "GET", "/.env", "")
	anon.from(attacker, "GET", "/api/v1/search?q=%3Cscript%3E1%3C%2Fscript%3E", "")
	alerts, err := securityalert.Check(ctx, pool, sys.Current(), blocks)
	if err != nil || len(alerts) != 0 {
		t.Fatalf("below threshold: %v %+v", err, alerts)
	}
	anon.from(attacker, "POST", "/auth/password/login", `{"email":"root@example.com","password":"guess"}`)
	anon.from("198.51.100.99", "GET", "/.env", "") // another address, below the threshold
	alerts, err = securityalert.Check(ctx, pool, sys.Current(), blocks)
	if err != nil || len(alerts) != 1 || alerts[0].IP != attacker || alerts[0].Count != 3 || !alerts[0].Blocked {
		t.Fatalf("alert: %v %+v", err, alerts)
	}
	// One alert per address and window.
	anon.from(attacker, "GET", "/wp-login.php", "")
	if alerts, _ := securityalert.Check(ctx, pool, sys.Current(), blocks); len(alerts) != 0 {
		t.Fatalf("alerted twice: %+v", alerts)
	}

	// Superadmins get a notification.
	var notes struct {
		Notifications []struct{ Kind, Title, Body, Link string }
	}
	root.do("GET", "/api/v1/notifications", "", &notes)
	if len(notes.Notifications) == 0 || notes.Notifications[0].Kind != "security" || !strings.Contains(notes.Notifications[0].Title, attacker) ||
		!strings.Contains(notes.Notifications[0].Body, "blocked for 30 minutes") {
		t.Fatalf("superadmin notification: %+v", notes)
	}
	member.do("GET", "/api/v1/notifications", "", &notes)
	for _, n := range notes.Notifications {
		if n.Kind == "security" {
			t.Fatalf("member got a security alert: %+v", n)
		}
	}

	// The blocked address is refused; superadmins from it still pass.
	if code := anon.from(attacker, "GET", "/api/v1/meta", ""); code != http.StatusForbidden {
		t.Fatalf("blocked address: %d", code)
	}
	if code := member.from(attacker, "GET", "/api/v1/me", ""); code != http.StatusForbidden {
		t.Fatalf("blocked member: %d", code)
	}
	if code := root.from(attacker, "GET", "/api/v1/me", ""); code != http.StatusOK {
		t.Fatalf("superadmin from blocked address: %d", code)
	}
	if code := anon.from("198.51.100.99", "GET", "/api/v1/meta", ""); code != http.StatusOK {
		t.Fatalf("other address: %d", code)
	}
	// Token guesses from a blocked address are refused before they are
	// checked, so they are not logged.
	var before int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM security_events WHERE ip = $1 AND event = 'auth.invalid_token'`, attacker).Scan(&before); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"Bearer pw_guess", "Basic Zm9vOmJhcg=="} {
		r := httptest.NewRequest("GET", "/api/v1/me", nil)
		r.RemoteAddr = net.JoinHostPort(attacker, "5555")
		r.Header.Set("Authorization", h)
		rec := httptest.NewRecorder()
		root.h.ServeHTTP(rec, r)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "blocked") {
			t.Fatalf("token from blocked address: %d %s", rec.Code, rec.Body)
		}
	}
	var after int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM security_events WHERE ip = $1 AND event = 'auth.invalid_token'`, attacker).Scan(&after); err != nil || after != before {
		t.Fatalf("token guesses from a blocked address were logged: %d -> %d (%v)", before, after, err)
	}

	root.do("GET", "/api/v1/security/overview", "", &ov)
	if len(ov.Blocks) != 1 || ov.Blocks[0].IP != attacker || !ov.Blocks[0].Automatic || len(ov.TopAddresses) == 0 ||
		ov.TopAddresses[0].IP != attacker || !ov.TopAddresses[0].Blocked {
		t.Fatalf("overview after alert: %+v %+v", ov.Blocks, ov.TopAddresses)
	}
	total := 0
	for _, b := range ov.Buckets {
		total += b.Counts["attack"]
	}
	if total == 0 {
		t.Fatalf("timeline has no attacks: %+v", ov.Buckets)
	}
	if code := root.do("GET", "/api/v1/security/overview?range=30d", "", &ov); code != 200 || len(ov.Buckets) != 30 {
		t.Fatalf("30 day timeline: %d %d", code, len(ov.Buckets))
	}
	if code := root.do("GET", "/api/v1/security/overview?range=1y", "", nil); code != http.StatusBadRequest {
		t.Fatalf("bad range: %d", code)
	}

	// Manual blocks and unblocking.
	for _, bad := range []string{`{"ip":"10.0.0.1","minutes":10}`, `{"ip":"127.0.0.1","minutes":10}`, `{"ip":"nonsense","minutes":10}`, `{"ip":"203.0.113.9","minutes":0}`} {
		if code := root.do("POST", "/api/v1/security/blocks", bad, nil); code != http.StatusBadRequest {
			t.Fatalf("block %s: %d", bad, code)
		}
	}
	if code := root.from("203.0.113.9", "POST", "/api/v1/security/blocks", `{"ip":"203.0.113.9","minutes":10}`); code != http.StatusBadRequest {
		t.Fatalf("blocked own address: %d", code)
	}
	if code := member.do("POST", "/api/v1/security/blocks", `{"ip":"203.0.113.9","minutes":10}`, nil); code != http.StatusForbidden {
		t.Fatalf("member blocks: %d", code)
	}
	var b struct{ IP string }
	if code := root.do("POST", "/api/v1/security/blocks", `{"ip":"2001:db8::7","minutes":10,"reason":"scanner"}`, &b); code != http.StatusCreated || b.IP != "2001:db8::7" {
		t.Fatalf("manual block: %d %+v", code, b)
	}
	if code := anon.from("2001:db8::7", "GET", "/api/v1/meta", ""); code != http.StatusForbidden {
		t.Fatalf("manually blocked: %d", code)
	}
	// A made-up session cookie gets past the early check, which lets
	// signed-in superadmins through, but not past the block itself.
	forged := &apiClient{t: t, h: h, cookie: &http.Cookie{Name: auth.SessionCookie, Value: "forged"}}
	for _, target := range []string{"/api/v1/meta", "/api/v1/me", "/api/v1/spaces"} {
		if code := forged.from("2001:db8::7", "GET", target, ""); code != http.StatusForbidden {
			t.Fatalf("blocked with a forged session cookie, %s: %d", target, code)
		}
	}
	if code := root.do("DELETE", "/api/v1/security/blocks/"+attacker, "", nil); code != http.StatusNoContent {
		t.Fatalf("unblock: %d", code)
	}
	if code := root.do("DELETE", "/api/v1/security/blocks/"+attacker, "", nil); code != http.StatusNotFound {
		t.Fatalf("unblock twice: %d", code)
	}
	if code := anon.from(attacker, "GET", "/api/v1/meta", ""); code != http.StatusOK {
		t.Fatalf("after unblock: %d", code)
	}

	// Automatic and manual blocks are in the audit log, and an unblock
	// records the block it lifted.
	var auto, manual, unblocks int
	if err := pool.QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE action = 'ip.block' AND actor_type = 'system' AND object_id = $1),
		count(*) FILTER (WHERE action = 'ip.block' AND actor_type = 'user'),
		count(*) FILTER (WHERE action = 'ip.unblock' AND object_id = $1 AND before->>'ip' = $1 AND (before->>'automatic')::bool)
		FROM audit_log`, attacker).Scan(&auto, &manual, &unblocks); err != nil || auto != 1 || manual != 1 || unblocks != 1 {
		t.Fatalf("audited blocks: automatic %d, manual %d, unblocks %d, %v", auto, manual, unblocks, err)
	}

	// Blocks and alerts are in the security log.
	list := securityEvents(t, root, "q="+attacker+"&limit=200")
	for _, want := range []string{"security.alert", "ip.block", "ip.unblock"} {
		if findEvent(list, want) == nil {
			raw, _ := json.Marshal(list)
			t.Errorf("no %s event: %s", want, raw)
		}
	}
}
