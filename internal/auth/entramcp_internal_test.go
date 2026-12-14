package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/settings"
	"github.com/clbi/prowiki/internal/testdb"
)

const (
	testTenant = "11111111-2222-3333-4444-555555555555"
	testAPIApp = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	testOID    = "99999999-8888-7777-6666-555555555555"
	copilotApp = "cccccccc-0000-0000-0000-000000000001"
)

func TestEntraTokensOnMCP(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	jwks := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/"+testTenant+"/discovery/v2.0/keys" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	}))
	defer jwks.Close()
	old := entraLogin
	entraLogin = jwks.URL
	defer func() { entraLogin = old }()

	pool := testdb.New(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour,
		OIDCProviders: []config.OIDCProvider{{ID: "entra", Type: "entra", Name: "Microsoft", TenantID: testTenant}}}
	s := NewService(cfg, pool, log)
	s.entraKeys.client = jwks.Client()

	var userID string
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, display_name) VALUES ('ann@example.com', 'Ann') RETURNING id`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_identities (provider, subject, user_id) VALUES ('entra', $1, $2)`, testOID, userID); err != nil {
		t.Fatal(err)
	}
	save := func(e settings.MCPEntra) {
		ai := settings.DefaultAI
		ai.MCPEntra = e
		raw, _ := json.Marshal(ai)
		if _, err := pool.Exec(ctx, `INSERT INTO app_settings (key, value) VALUES ('ai', $1) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, raw); err != nil {
			t.Fatal(err)
		}
	}
	on := settings.MCPEntra{Enabled: true, ProviderID: "entra", APIClientID: testAPIApp, ClientApps: []string{}}
	save(on)

	type claims map[string]any
	valid := func() claims {
		return claims{"iss": jwks.URL + "/" + testTenant + "/v2.0", "aud": testAPIApp, "tid": testTenant, "oid": testOID,
			"scp": "MCP.Write", "azp": copilotApp, "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix()}
	}
	sign := func(c claims, k *rsa.PrivateKey) string {
		signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: k}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
		raw, err := jwt.Signed(signer).Claims(map[string]any(c)).Serialize()
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	var got Principal
	h := s.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = PrincipalFrom(r.Context())
	}))
	call := func(path, token string) int {
		got = Principal{}
		r := httptest.NewRequest("POST", path, nil)
		r.RemoteAddr = "192.0.2.10:1234"
		r.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code
	}

	if code := call("/mcp", sign(valid(), key)); code != 200 || !got.Entra || got.ReadOnly || got.User.ID != userID {
		t.Fatalf("valid token: %d %+v", code, got)
	}
	c := valid()
	c["scp"] = "MCP.Read"
	if code := call("/mcp", sign(c, key)); code != 200 || !got.ReadOnly {
		t.Fatalf("read token: %d %+v", code, got)
	}
	c = valid()
	c["iss"], c["aud"] = "https://sts.windows.net/"+testTenant+"/", "api://"+testAPIApp
	if code := call("/mcp", sign(c, key)); code != 200 {
		t.Fatalf("v1 token: %d", code)
	}

	refused := map[string]func(claims){
		"other tenant":   func(c claims) { c["tid"] = "00000000-0000-0000-0000-000000000000" },
		"other issuer":   func(c claims) { c["iss"] = jwks.URL + "/00000000-0000-0000-0000-000000000000/v2.0" },
		"other audience": func(c claims) { c["aud"] = "00000003-0000-0000-c000-000000000000" },
		"expired":        func(c claims) { c["exp"] = time.Now().Add(-time.Minute).Unix() },
		"no scope":       func(c claims) { delete(c, "scp") },
		"app-only":       func(c claims) { delete(c, "scp"); c["roles"] = []string{"MCP.Write"} },
		"unknown user":   func(c claims) { c["oid"] = "00000000-0000-0000-0000-000000000001" },
	}
	for name, change := range refused {
		c := valid()
		change(c)
		if code := call("/mcp", sign(c, key)); code != 401 {
			t.Errorf("%s: %d", name, code)
		}
	}
	if code := call("/mcp", sign(valid(), other)); code != 401 {
		t.Errorf("other key: %d", code)
	}
	// Entra tokens only work on the MCP server.
	if code := call("/api/v1/me", sign(valid(), key)); code != 401 {
		t.Errorf("REST API: %d", code)
	}

	// Allowed client apps.
	on.ClientApps = []string{"cccccccc-0000-0000-0000-000000000002"}
	save(on)
	if code := call("/mcp", sign(valid(), key)); code != 401 {
		t.Errorf("client app not allowed: %d", code)
	}
	on.ClientApps = []string{copilotApp}
	save(on)
	if code := call("/mcp", sign(valid(), key)); code != 200 {
		t.Errorf("client app allowed: %d", code)
	}

	// Off, or a disabled user.
	save(settings.MCPEntra{ClientApps: []string{}})
	if code := call("/mcp", sign(valid(), key)); code != 401 {
		t.Errorf("turned off: %d", code)
	}
	save(on)
	if _, err := pool.Exec(ctx, `UPDATE users SET status = 'disabled' WHERE id = $1`, userID); err != nil {
		t.Fatal(err)
	}
	if code := call("/mcp", sign(valid(), key)); code != 401 {
		t.Errorf("disabled user: %d", code)
	}
}

func TestLooksLikeJWT(t *testing.T) {
	if looksLikeJWT(TokenPrefix+"abc") || !looksLikeJWT("eyJhbGciOi.eyJzdWIi.c2ln") || looksLikeJWT("eyJ.a") {
		t.Error("looksLikeJWT")
	}
}
