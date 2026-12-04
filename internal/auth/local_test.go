package auth_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/testdb"
)

func TestHashAndVerifyPassword(t *testing.T) {
	h := auth.HashPassword("correct horse battery")
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("hash format: %s", h)
	}
	if !auth.VerifyPassword(h, "correct horse battery") {
		t.Fatal("password does not verify")
	}
	if auth.VerifyPassword(h, "correct horse battery!") || auth.VerifyPassword("bogus", "x") {
		t.Fatal("wrong password verifies")
	}
	if auth.HashPassword("same") == auth.HashPassword("same") {
		t.Fatal("hashes are not salted")
	}
	if err := auth.ValidatePassword("short", "a@b.c"); err == nil {
		t.Fatal("short password accepted")
	}
	if err := auth.ValidatePassword("ada@example.com", "ada@example.com"); err == nil {
		t.Fatal("email as password accepted")
	}
}

type fakeMailer struct {
	mu   sync.Mutex
	sent []string // "to|subject|body"
}

func (m *fakeMailer) Send(_ context.Context, to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, to+"|"+subject+"|"+body)
	return nil
}

func (m *fakeMailer) last() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.sent) == 0 {
		return ""
	}
	return m.sent[len(m.sent)-1]
}

type localEnv struct {
	pool   *pgxpool.Pool
	svc    *auth.Service
	h      http.Handler
	mailer *fakeMailer
}

func setupLocal(t *testing.T) (*localEnv, context.Context, *identity.User) {
	pool := testdb.New(t)
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DefaultRole: "member", LocalAccounts: true,
		BootstrapAdminEmail: "root@example.com"}
	svc := auth.NewService(cfg, pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	m := &fakeMailer{}
	svc.SetMailer(m, true)
	mux := http.NewServeMux()
	svc.Routes(mux)
	mux.HandleFunc("/whoami", func(w http.ResponseWriter, r *http.Request) {
		p, ok := auth.PrincipalFrom(r.Context())
		if !ok {
			http.Error(w, "anonymous", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(p)
	})
	ctx := audit.WithActor(context.Background(), audit.SystemActor)
	u, err := identity.CreateUser(ctx, pool, identity.NewUser{Email: "ada@example.com", DisplayName: "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	return &localEnv{pool: pool, svc: svc, h: svc.Middleware(mux), mailer: m}, ctx, &u
}

func (e *localEnv) post(t *testing.T, path string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", path, strings.NewReader(string(b)))
	r.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		r.AddCookie(cookie)
		r.Header.Set(auth.CSRFHeader, "1")
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return rec
}

func (e *localEnv) get(path string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return rec
}

func sessionCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookie && c.Value != "" {
			return c
		}
	}
	return nil
}

func tokenFrom(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil || u.Query().Get("token") == "" {
		t.Fatalf("bad link %q", link)
	}
	return u.Query().Get("token")
}

func TestLocalInviteLoginChangeAndReset(t *testing.T) {
	e, ctx, ada := setupLocal(t)
	// Providers advertise local login and reset.
	var prov struct{ LocalLogin, PasswordReset bool }
	_ = json.Unmarshal(e.get("/auth/providers", nil).Body.Bytes(), &prov)
	if !prov.LocalLogin || !prov.PasswordReset {
		t.Fatalf("providers: %+v", prov)
	}

	// No password yet: login fails like a wrong password.
	if rec := e.post(t, "/auth/password/login", map[string]string{"email": "ada@example.com", "password": "whatever-whatever"}, nil); rec.Code != 401 {
		t.Fatalf("login without password: %d %s", rec.Code, rec.Body)
	}

	// An invite link sets the password and signs in.
	token, err := auth.CreatePasswordToken(ctx, e.pool, ada.ID, auth.PurposeInvite, nil)
	if err != nil {
		t.Fatal(err)
	}
	rec := e.get("/auth/password/token?token="+token, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"purpose":"invite"`) {
		t.Fatalf("token info: %d %s", rec.Code, rec.Body)
	}
	if rec := e.post(t, "/auth/password/set", map[string]string{"token": token, "password": "short"}, nil); rec.Code != 400 {
		t.Fatalf("short password: %d %s", rec.Code, rec.Body)
	}
	rec = e.post(t, "/auth/password/set", map[string]string{"token": token, "password": "a long enough password"}, nil)
	if rec.Code != 204 || sessionCookie(rec) == nil {
		t.Fatalf("set password: %d %s", rec.Code, rec.Body)
	}
	if rec := e.post(t, "/auth/password/set", map[string]string{"token": token, "password": "another long password"}, nil); rec.Code != 410 {
		t.Fatalf("reused token: %d %s", rec.Code, rec.Body)
	}

	// Password login, case-insensitive email.
	rec = e.post(t, "/auth/password/login", map[string]string{"email": "ADA@example.com", "password": "a long enough password"}, nil)
	cookie := sessionCookie(rec)
	if rec.Code != 204 || cookie == nil {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	if rec := e.get("/whoami", cookie); rec.Code != 200 {
		t.Fatalf("whoami: %d", rec.Code)
	}

	// Form posts are refused.
	r := httptest.NewRequest("POST", "/auth/password/login", strings.NewReader("email=a&password=b"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, r)
	if rr.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("form post: %d", rr.Code)
	}

	// Change password needs the current one and keeps this session only.
	other := sessionCookie(e.post(t, "/auth/password/login", map[string]string{"email": "ada@example.com", "password": "a long enough password"}, nil))
	if rec := e.post(t, "/auth/password/change", map[string]string{"current": "wrong", "password": "brand new password"}, cookie); rec.Code != 400 {
		t.Fatalf("change with wrong current: %d %s", rec.Code, rec.Body)
	}
	if rec := e.post(t, "/auth/password/change", map[string]string{"current": "a long enough password", "password": "brand new password"}, cookie); rec.Code != 204 {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	if e.get("/whoami", cookie).Code != 200 || e.get("/whoami", other).Code != 401 {
		t.Fatal("change password should end other sessions only")
	}

	// Forgot password emails a reset link; unknown emails look the same.
	if rec := e.post(t, "/auth/password/forgot", map[string]string{"email": "nobody@example.com"}, nil); rec.Code != 204 || e.mailer.last() != "" {
		t.Fatalf("forgot unknown: %d %q", rec.Code, e.mailer.last())
	}
	if rec := e.post(t, "/auth/password/forgot", map[string]string{"email": "ada@example.com"}, nil); rec.Code != 204 {
		t.Fatalf("forgot: %d %s", rec.Code, rec.Body)
	}
	mail := e.mailer.last()
	if !strings.HasPrefix(mail, "ada@example.com|Reset your ProWiki password|") {
		t.Fatalf("mail: %q", mail)
	}
	i := strings.Index(mail, "http://prowiki.test/set-password?token=")
	link := strings.Fields(mail[i:])[0]
	if rec := e.post(t, "/auth/password/set", map[string]string{"token": tokenFrom(t, link), "password": "reset password here"}, nil); rec.Code != 204 {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	if e.get("/whoami", cookie).Code != 401 {
		t.Fatal("reset should end all sessions")
	}
	if rec := e.post(t, "/auth/password/login", map[string]string{"email": "ada@example.com", "password": "reset password here"}, nil); rec.Code != 204 {
		t.Fatalf("login after reset: %d", rec.Code)
	}
}

func TestLocalLoginRateLimitAndDisabled(t *testing.T) {
	e, ctx, ada := setupLocal(t)
	pool := e.pool
	token, _ := auth.CreatePasswordToken(ctx, pool, ada.ID, auth.PurposeInvite, nil)
	if rec := e.post(t, "/auth/password/set", map[string]string{"token": token, "password": "a long enough password"}, nil); rec.Code != 204 {
		t.Fatalf("set: %d", rec.Code)
	}
	for i := range 10 {
		if rec := e.post(t, "/auth/password/login", map[string]string{"email": "ada@example.com", "password": "wrong password!"}, nil); rec.Code != 401 {
			t.Fatalf("attempt %d: %d", i, rec.Code)
		}
	}
	if rec := e.post(t, "/auth/password/login", map[string]string{"email": "ada@example.com", "password": "a long enough password"}, nil); rec.Code != 429 {
		t.Fatalf("after 10 failures: %d", rec.Code)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM login_failures`); err != nil {
		t.Fatal(err)
	}
	disabled := "disabled"
	if _, err := identity.UpdateUser(ctx, pool, ada.ID, identity.UserPatch{Status: &disabled}); err != nil {
		t.Fatal(err)
	}
	if rec := e.post(t, "/auth/password/login", map[string]string{"email": "ada@example.com", "password": "a long enough password"}, nil); rec.Code != 403 {
		t.Fatalf("disabled: %d", rec.Code)
	}
}

func TestBootstrapAdmin(t *testing.T) {
	e, _, _ := setupLocal(t)
	link, err := e.svc.BootstrapAdmin(context.Background())
	if err != nil || link == "" {
		t.Fatalf("bootstrap: %q %v", link, err)
	}
	rec := e.post(t, "/auth/password/set", map[string]string{"token": tokenFrom(t, link), "password": "root password 123"}, nil)
	if rec.Code != 204 {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
	var p auth.Principal
	_ = json.Unmarshal(e.get("/whoami", sessionCookie(rec)).Body.Bytes(), &p)
	if !p.User.IsAdmin() {
		t.Fatalf("bootstrap user is not admin: %+v", p.User)
	}
	if link, err := e.svc.BootstrapAdmin(context.Background()); err != nil || link != "" {
		t.Fatalf("second bootstrap: %q %v", link, err)
	}
}
