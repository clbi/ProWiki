package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/testdb"
)

type apiClient struct {
	t      *testing.T
	h      http.Handler
	cookie *http.Cookie
	bearer string
}

func newAPI(t *testing.T) http.Handler {
	h, _ := newAPIWithPool(t)
	return h
}

func newAPIWithPool(t *testing.T) (http.Handler, *pgxpool.Pool) {
	pool := testdb.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DevMode: true,
		DefaultRole: "member", BootstrapAdminEmail: "admin@example.com"}
	return New(Deps{Log: log, DB: pool, Pool: pool, Auth: auth.NewService(cfg, pool, log),
		Frontend: http.NotFoundHandler(), Version: "test", MembersCanCreateSpaces: true, BaseURL: cfg.BaseURL}), pool
}

func devLogin(t *testing.T, h http.Handler, email string) *apiClient {
	r := httptest.NewRequest("POST", "/auth/dev-login", strings.NewReader(`{"email":"`+email+`"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookie {
			return &apiClient{t: t, h: h, cookie: c}
		}
	}
	t.Fatalf("dev login failed: %d %s", rec.Code, rec.Body)
	return nil
}

func (c *apiClient) do(method, path, body string, out any) int {
	c.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if c.cookie != nil {
		r.AddCookie(c.cookie)
		r.Header.Set(auth.CSRFHeader, "1")
	}
	if c.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, r)
	if out != nil && rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			c.t.Fatalf("%s %s: %v: %s", method, path, err, rec.Body)
		}
	}
	return rec.Code
}

func TestIdentityAPI(t *testing.T) {
	h := newAPI(t)
	anon := &apiClient{t: t, h: h}
	if code := anon.do("GET", "/api/v1/me", "", nil); code != http.StatusUnauthorized {
		t.Fatalf("anonymous /me: %d", code)
	}

	admin := devLogin(t, h, "admin@example.com")
	var me struct {
		User struct{ GlobalRole string } `json:"user"`
	}
	if code := admin.do("GET", "/api/v1/me", "", &me); code != 200 || me.User.GlobalRole != "superadmin" {
		t.Fatalf("admin /me: %d %+v", code, me)
	}

	var g struct{ ID string }
	if code := admin.do("POST", "/api/v1/groups", `{"name":"Security"}`, &g); code != http.StatusCreated {
		t.Fatalf("create group: %d", code)
	}
	if code := admin.do("POST", "/api/v1/groups", `{"name":"security"}`, nil); code != http.StatusConflict {
		t.Fatalf("duplicate group: %d", code)
	}
	if code := admin.do("POST", "/api/v1/groups", `{"name":""}`, nil); code != http.StatusBadRequest {
		t.Fatalf("empty group name: %d", code)
	}
	mapping := `{"provider":"dev","externalGroup":"sec","groupId":"` + g.ID + `"}`
	if code := admin.do("POST", "/api/v1/admin/group-mappings", mapping, nil); code != http.StatusCreated {
		t.Fatalf("create mapping: %d", code)
	}

	member := devLogin(t, h, "dev@example.com")
	if code := member.do("POST", "/api/v1/groups", `{"name":"Mine"}`, nil); code != http.StatusForbidden {
		t.Fatalf("member create group: %d", code)
	}
	if code := member.do("GET", "/api/v1/admin/group-mappings", "", nil); code != http.StatusForbidden {
		t.Fatalf("member list mappings: %d", code)
	}
	var groups struct{ Groups []struct{ Name string } }
	if code := member.do("GET", "/api/v1/groups", "", &groups); code != 200 || len(groups.Groups) != 1 {
		t.Fatalf("member list groups: %d %+v", code, groups)
	}

	// Tokens: create with the session, use as bearer, revoke.
	var created struct {
		Token  struct{ ID string }
		Secret string
	}
	if code := member.do("POST", "/api/v1/me/tokens", `{"name":"laptop"}`, &created); code != http.StatusCreated || created.Secret == "" {
		t.Fatalf("create token: %d", code)
	}
	bot := &apiClient{t: t, h: h, bearer: created.Secret}
	if code := bot.do("GET", "/api/v1/me", "", nil); code != 200 {
		t.Fatalf("token /me: %d", code)
	}
	if code := bot.do("POST", "/api/v1/me/tokens", `{"name":"x"}`, nil); code != http.StatusForbidden {
		t.Fatalf("token creating token: %d", code)
	}
	var list struct{ Tokens []struct{ Name string } }
	if code := member.do("GET", "/api/v1/me/tokens", "", &list); code != 200 || len(list.Tokens) != 1 {
		t.Fatalf("list tokens: %d %+v", code, list)
	}
	if code := member.do("DELETE", "/api/v1/me/tokens/"+created.Token.ID, "", nil); code != http.StatusNoContent {
		t.Fatalf("revoke: %d", code)
	}
	if code := bot.do("GET", "/api/v1/me", "", nil); code != http.StatusUnauthorized {
		t.Fatalf("revoked token: %d", code)
	}
}
