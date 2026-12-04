package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/testdb"
)

func TestAdminUsersAPI(t *testing.T) {
	pool := testdb.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DevMode: true, LocalAccounts: true,
		DefaultRole: "member", BootstrapAdminEmail: "admin@example.com"}
	mailer := &fakeMailer{}
	svc := auth.NewService(cfg, pool, log)
	svc.SetMailer(mailer, true)
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: svc, Frontend: http.NotFoundHandler(), Version: "test",
		BaseURL: cfg.BaseURL, EmailEnabled: true, LocalAccounts: true, Mailer: mailer})

	admin := devLogin(t, h, "admin@example.com")
	member := devLogin(t, h, "bob@example.com")
	if code := member.do("GET", "/api/v1/admin/users", "", nil); code != http.StatusForbidden {
		t.Fatalf("member lists users: %d", code)
	}

	var created struct {
		User   struct{ ID, Email, GlobalRole string }
		Invite struct {
			Link, Purpose string
			EmailSent     bool
		}
	}
	if code := admin.do("POST", "/api/v1/admin/users", `{"email":"carol@example.com","displayName":"Carol","globalRole":"guest"}`, &created); code != 201 {
		t.Fatalf("create: %d", code)
	}
	if created.User.GlobalRole != "guest" || created.Invite.Purpose != "invite" || !created.Invite.EmailSent ||
		!strings.HasPrefix(created.Invite.Link, "http://prowiki.test/set-password?token=") {
		t.Fatalf("created: %+v", created)
	}
	if len(mailer.sent) != 1 || !strings.HasPrefix(mailer.sent[0], "carol@example.com|You are invited") {
		t.Fatalf("mail: %v", mailer.sent)
	}
	if code := admin.do("POST", "/api/v1/admin/users", `{"email":"CAROL@example.com"}`, nil); code != http.StatusConflict {
		t.Fatalf("duplicate: %d", code)
	}
	if code := admin.do("POST", "/api/v1/admin/users", `{"email":"not an email"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bad email: %d", code)
	}

	// Carol uses the invite and can sign in with a password.
	u, _ := url.Parse(created.Invite.Link)
	r := httptest.NewRequest("POST", "/auth/password/set", strings.NewReader(`{"token":"`+u.Query().Get("token")+`","password":"carol's long password"}`))
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != 204 {
		t.Fatalf("set password: %d %s", rec.Code, rec.Body)
	}
	var carol *apiClient
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookie {
			carol = &apiClient{t: t, h: h, cookie: c}
		}
	}
	var me struct {
		HasPassword, LocalAccounts bool
	}
	if code := carol.do("GET", "/api/v1/me", "", &me); code != 200 || !me.HasPassword || !me.LocalAccounts {
		t.Fatalf("me: %d %+v", code, me)
	}

	var list struct {
		Users []struct {
			ID, Email   string
			HasPassword bool
			Providers   []string
		}
	}
	admin.do("GET", "/api/v1/admin/users?q=carol", "", &list)
	if len(list.Users) != 1 || !list.Users[0].HasPassword || len(list.Users[0].Providers) != 0 {
		t.Fatalf("list: %+v", list)
	}

	// Reset link for a user with a password.
	var link struct{ Link, Purpose string }
	if code := admin.do("POST", "/api/v1/admin/users/"+created.User.ID+"/password-link", `{"sendEmail":false}`, &link); code != 200 || link.Purpose != "reset" {
		t.Fatalf("reset link: %d %+v", code, link)
	}
	if len(mailer.sent) != 1 {
		t.Fatal("sendEmail false still sent email")
	}

	// Promote, then disable Carol: her session ends.
	var upd struct {
		User struct{ GlobalRole, Status string }
	}
	if code := admin.do("PATCH", "/api/v1/admin/users/"+created.User.ID, `{"globalRole":"member"}`, &upd); code != 200 || upd.User.GlobalRole != "member" {
		t.Fatalf("promote: %d %+v", code, upd)
	}
	if code := admin.do("PATCH", "/api/v1/admin/users/"+created.User.ID, `{"status":"disabled"}`, &upd); code != 200 || upd.User.Status != "disabled" {
		t.Fatalf("disable: %d %+v", code, upd)
	}
	if code := carol.do("GET", "/api/v1/me", "", nil); code != http.StatusUnauthorized {
		t.Fatalf("disabled user still signed in: %d", code)
	}

	// Admins cannot lock themselves out.
	var adminMe struct{ User struct{ ID string } }
	admin.do("GET", "/api/v1/me", "", &adminMe)
	if code := admin.do("PATCH", "/api/v1/admin/users/"+adminMe.User.ID, `{"globalRole":"member"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("self demote: %d", code)
	}
}

func TestAdminUsersLocalAccountsOff(t *testing.T) {
	h := newAPI(t)
	admin := devLogin(t, h, "admin@example.com")
	if code := admin.do("POST", "/api/v1/admin/users", `{"email":"x@example.com"}`, nil); code != http.StatusNotFound {
		t.Fatalf("create with local accounts off: %d", code)
	}
	if code := admin.do("GET", "/api/v1/admin/users", "", nil); code != 200 {
		t.Fatalf("list: %d", code)
	}
	r := httptest.NewRequest("POST", "/auth/password/login", strings.NewReader(`{}`))
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code == http.StatusNoContent || rec.Code == http.StatusUnauthorized {
		t.Fatalf("password login should not exist: %d", rec.Code)
	}
}
