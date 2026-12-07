package auth_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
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

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/testdb"
)

// fakeIdP is a minimal OpenID Connect provider for tests.
type fakeIdP struct {
	srv    *httptest.Server
	key    *rsa.PrivateKey
	mu     sync.Mutex
	nonce  string
	claims map[string]any
}

func newFakeIdP(t *testing.T) *fakeIdP {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIdP{key: key}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                f.srv.URL,
			"authorization_endpoint":                f.srv.URL + "/authorize",
			"token_endpoint":                        f.srv.URL + "/token",
			"jwks_uri":                              f.srv.URL + "/jwks",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("code") != "good-code" || r.Form.Get("code_verifier") == "" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		claims := map[string]any{
			"iss": f.srv.URL, "aud": "client", "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(),
			"nonce": f.nonce,
		}
		for k, v := range f.claims {
			claims[k] = v
		}
		f.mu.Unlock()
		signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "k1"))
		idToken, _ := jwt.Signed(signer).Claims(claims).Serialize()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "id_token": idToken})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

type env struct {
	pool *pgxpool.Pool
	idp  *fakeIdP
	h    http.Handler
}

func setup(t *testing.T, mutate func(*config.Config)) *env {
	pool := testdb.New(t)
	idp := newFakeIdP(t)
	cfg := config.Config{
		BaseURL:     "http://prowiki.test",
		SessionTTL:  time.Hour,
		DefaultRole: "member",
		OIDCProviders: []config.OIDCProvider{{
			ID: "kc", Type: "keycloak", Name: "Keycloak", Issuer: idp.srv.URL,
			ClientID: "client", ClientSecret: "secret", GroupsClaim: "groups", Scopes: []string{"openid"},
		}},
	}
	if mutate != nil {
		mutate(&cfg)
	}
	svc := auth.NewService(cfg, pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	mux := http.NewServeMux()
	svc.Routes(mux)
	mux.Handle("/whoami", svc.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := auth.PrincipalFrom(r.Context())
		if !ok {
			http.Error(w, "anonymous", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(p)
	})))
	return &env{pool: pool, idp: idp, h: mux}
}

func (e *env) do(t *testing.T, method, target string, mod func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, target, nil)
	if mod != nil {
		mod(r)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return rec
}

// login runs the full authorization code flow and returns the session cookie.
func (e *env) login(t *testing.T, claims map[string]any, redirect string) (*http.Cookie, string) {
	t.Helper()
	rec := e.do(t, "GET", "/auth/login/kc?redirect="+url.QueryEscape(redirect), nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	authURL, _ := url.Parse(rec.Header().Get("Location"))
	q := authURL.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != "http://prowiki.test/auth/callback/kc" {
		t.Fatalf("bad authorize url: %s", authURL)
	}
	e.idp.mu.Lock()
	e.idp.nonce = q.Get("nonce")
	e.idp.claims = claims
	e.idp.mu.Unlock()

	rec = e.do(t, "GET", "/auth/callback/kc?code=good-code&state="+q.Get("state"), nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("callback: %d %s", rec.Code, rec.Body)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookie && c.Value != "" {
			return c, rec.Header().Get("Location")
		}
	}
	return nil, rec.Header().Get("Location")
}

func TestOIDCLoginFlow(t *testing.T) {
	e := setup(t, nil)
	ctx := audit.WithActor(context.Background(), audit.SystemActor)
	g, err := identity.CreateGroup(ctx, e.pool, "Security", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := identity.CreateMapping(ctx, e.pool, identity.Mapping{Provider: "kc", ExternalGroup: "/security", GroupID: g.ID}); err != nil {
		t.Fatal(err)
	}

	cookie, loc := e.login(t, map[string]any{"sub": "u1", "email": "ada@example.com", "email_verified": true, "name": "Ada", "groups": []string{"/security"}}, "/spaces/PAY")
	if cookie == nil {
		t.Fatalf("no session cookie, redirected to %s", loc)
	}
	if loc != "/spaces/PAY" {
		t.Fatalf("redirect = %q", loc)
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie flags: %+v", cookie)
	}

	rec := e.do(t, "GET", "/whoami", func(r *http.Request) { r.AddCookie(cookie) })
	var p auth.Principal
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if p.User.Email != "ada@example.com" || len(p.GroupIDs) != 1 || p.GroupIDs[0] != g.ID {
		t.Fatalf("principal: %+v", p)
	}

	// Logout ends the session.
	e.do(t, "POST", "/auth/logout", func(r *http.Request) { r.AddCookie(cookie) })
	if rec := e.do(t, "GET", "/whoami", func(r *http.Request) { r.AddCookie(cookie) }); rec.Code != http.StatusUnauthorized {
		t.Fatalf("after logout: %d", rec.Code)
	}
}

func TestOIDCRejectsReplayAndBadNonce(t *testing.T) {
	e := setup(t, nil)
	rec := e.do(t, "GET", "/auth/login/kc", nil)
	authURL, _ := url.Parse(rec.Header().Get("Location"))
	state := authURL.Query().Get("state")

	e.idp.mu.Lock()
	e.idp.nonce = "wrong"
	e.idp.claims = map[string]any{"sub": "u1", "email": "a@example.com", "email_verified": true}
	e.idp.mu.Unlock()
	rec = e.do(t, "GET", "/auth/callback/kc?code=good-code&state="+state, nil)
	if loc := rec.Header().Get("Location"); loc != "/login?error=invalid_token" {
		t.Fatalf("bad nonce: %s", loc)
	}
	// The state is single-use.
	rec = e.do(t, "GET", "/auth/callback/kc?code=good-code&state="+state, nil)
	if loc := rec.Header().Get("Location"); loc != "/login?error=expired" {
		t.Fatalf("replay: %s", loc)
	}
}

func TestOpenRedirectIsBlocked(t *testing.T) {
	e := setup(t, nil)
	_, loc := e.login(t, map[string]any{"sub": "u1", "email": "a@example.com", "email_verified": true}, "https://evil.example.com")
	if loc != "/" {
		t.Fatalf("redirect = %q", loc)
	}
	for in, want := range map[string]string{"//evil.com": "/", "/\\evil.com": "/", "/ok?x=1": "/ok?x=1", "": "/", "relative": "/"} {
		if got := auth.SafeRedirect(in); got != want {
			t.Errorf("SafeRedirect(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCSRFAndTokens(t *testing.T) {
	e := setup(t, nil)
	cookie, _ := e.login(t, map[string]any{"sub": "u1", "email": "a@example.com", "email_verified": true}, "/")

	if rec := e.do(t, "POST", "/whoami", func(r *http.Request) { r.AddCookie(cookie) }); rec.Code != http.StatusForbidden {
		t.Fatalf("cookie POST without CSRF header: %d", rec.Code)
	}
	if rec := e.do(t, "POST", "/whoami", func(r *http.Request) {
		r.AddCookie(cookie)
		r.Header.Set(auth.CSRFHeader, "1")
	}); rec.Code != http.StatusOK {
		t.Fatalf("cookie POST with CSRF header: %d", rec.Code)
	}

	var userID string
	if err := e.pool.QueryRow(context.Background(), `SELECT id FROM users`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	ctx := audit.WithActor(context.Background(), audit.SystemActor)
	ro, roSecret, err := auth.CreateToken(ctx, e.pool, userID, auth.NewToken{Name: "ci", ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(roSecret, auth.TokenPrefix) || !strings.HasPrefix(roSecret, ro.Prefix) {
		t.Fatalf("token %q prefix %q", roSecret, ro.Prefix)
	}
	bearer := func(s string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+s) }
	}
	if rec := e.do(t, "GET", "/whoami", bearer(roSecret)); rec.Code != http.StatusOK {
		t.Fatalf("token GET: %d", rec.Code)
	}
	if rec := e.do(t, "POST", "/whoami", bearer(roSecret)); rec.Code != http.StatusForbidden {
		t.Fatalf("read-only token POST: %d", rec.Code)
	}
	if rec := e.do(t, "GET", "/whoami", bearer("pwt_nope")); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad token: %d", rec.Code)
	}
	if err := auth.RevokeToken(ctx, e.pool, userID, ro.ID); err != nil {
		t.Fatal(err)
	}
	if rec := e.do(t, "GET", "/whoami", bearer(roSecret)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token: %d", rec.Code)
	}
}

func TestDevLoginOnlyInDevMode(t *testing.T) {
	e := setup(t, nil)
	if rec := e.do(t, "POST", "/auth/dev-login", nil); rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("dev login should not exist: %d", rec.Code)
	}
	e = setup(t, func(c *config.Config) { c.DevMode = true })
	rec := e.do(t, "POST", "/auth/dev-login", func(r *http.Request) {
		r.Body = io.NopCloser(strings.NewReader(`{"email":"dev@example.com"}`))
	})
	if rec.Code != http.StatusFound || len(rec.Result().Cookies()) == 0 {
		t.Fatalf("dev login: %d", rec.Code)
	}
}

func TestEntraClaims(t *testing.T) {
	e := setup(t, func(c *config.Config) { c.OIDCProviders[0].Type, c.OIDCProviders[0].TrustEmail = "entra", true })
	cookie, _ := e.login(t, map[string]any{"sub": "pairwise", "oid": "object-id", "preferred_username": "Ada@Contoso.com"}, "/")
	if cookie == nil {
		t.Fatal("login failed")
	}
	var subject, email string
	err := e.pool.QueryRow(context.Background(),
		`SELECT i.subject, u.email FROM user_identities i JOIN users u ON u.id = i.user_id`).Scan(&subject, &email)
	if err != nil {
		t.Fatal(err)
	}
	if subject != "object-id" || email != "Ada@Contoso.com" {
		t.Fatalf("subject %q email %q", subject, email)
	}
}

func TestUnverifiedEmailCannotSignIn(t *testing.T) {
	e := setup(t, nil)
	for _, claims := range []map[string]any{
		{"sub": "u1", "email": "a@example.com"},
		{"sub": "u1", "email": "a@example.com", "email_verified": false},
		{"sub": "u1", "preferred_username": "a@example.com"},
	} {
		cookie, loc := e.login(t, claims, "/")
		if cookie != nil || loc != "/login?error=email_unverified" {
			t.Fatalf("%v: cookie %v, redirect %q", claims, cookie, loc)
		}
	}
	// A provider trusted to issue verified addresses may leave the claim out.
	e = setup(t, func(c *config.Config) { c.OIDCProviders[0].TrustEmail = true })
	if cookie, loc := e.login(t, map[string]any{"sub": "u1", "email": "a@example.com"}, "/"); cookie == nil {
		t.Fatalf("trusted provider: redirect %q", loc)
	}
	if cookie, loc := e.login(t, map[string]any{"sub": "u2", "email": "b@example.com", "email_verified": false}, "/"); cookie != nil {
		t.Fatalf("email_verified false must win over trust: redirect %q", loc)
	}
}
