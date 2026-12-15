package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/settings"
	"github.com/clbi/prowiki/internal/testdb"
)

const testVerifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk-and-some-more"

func postForm(t *testing.T, h http.Handler, path string, form url.Values, out any) int {
	t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if out != nil {
		_ = json.Unmarshal(rec.Body.Bytes(), out)
	}
	return rec.Code
}

type tokenSet struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
	ExpiresIn    int    `json:"expires_in"`
	Error        string `json:"error"`
}

// authorize runs the consent step as c and returns the code.
func authorize(t *testing.T, c *apiClient, clientID, redirect, scope string) string {
	t.Helper()
	q := url.Values{"client_id": {clientID}, "redirect_uri": {redirect}, "response_type": {"code"}, "code_challenge": {auth.PKCEChallenge(testVerifier)},
		"code_challenge_method": {"S256"}, "scope": {scope}, "state": {"xyz"}, "resource": {"http://prowiki.test/mcp"}}
	var info authorizeInfo
	if code := c.do("GET", "/api/v1/oauth/authorize?"+q.Encode(), "", &info); code != 200 || info.Error != "" {
		t.Fatalf("authorize info: %d %+v", code, info)
	}
	body, _ := json.Marshal(map[string]any{"client_id": clientID, "redirect_uri": redirect, "response_type": "code",
		"code_challenge": auth.PKCEChallenge(testVerifier), "code_challenge_method": "S256", "scope": scope, "state": "xyz",
		"resource": "http://prowiki.test/mcp", "approve": true})
	var res struct{ Redirect string }
	if code := c.do("POST", "/api/v1/oauth/authorize", string(body), &res); code != 200 {
		t.Fatalf("approve: %d", code)
	}
	u, err := url.Parse(res.Redirect)
	if err != nil || u.Query().Get("state") != "xyz" || u.Query().Get("iss") != "http://prowiki.test" || u.Query().Get("code") == "" {
		t.Fatalf("redirect: %s", res.Redirect)
	}
	return u.Query().Get("code")
}

func TestOAuthForMCP(t *testing.T) {
	h, pool := newAPIWithPool(t)
	srv := httptest.NewServer(h)
	defer srv.Close()
	alice := devLogin(t, h, "alice@example.com")

	// Discovery: the 401 points at the resource metadata, which points at
	// the authorization server.
	r := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if ch := rec.Header().Get("WWW-Authenticate"); rec.Code != 401 || !strings.Contains(ch, `resource_metadata="http://prowiki.test/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatalf("challenge: %d %q", rec.Code, ch)
	}
	var prm struct {
		Resource             string
		AuthorizationServers []string `json:"authorization_servers"`
	}
	(&apiClient{t: t, h: h}).do("GET", "/.well-known/oauth-protected-resource/mcp", "", &prm)
	if prm.Resource != "http://prowiki.test/mcp" || len(prm.AuthorizationServers) != 1 {
		t.Fatalf("resource metadata: %+v", prm)
	}
	var asm map[string]any
	(&apiClient{t: t, h: h}).do("GET", "/.well-known/oauth-authorization-server", "", &asm)
	if asm["issuer"] != "http://prowiki.test" || asm["client_id_metadata_document_supported"] != true || asm["token_endpoint"] != "http://prowiki.test/oauth/token" {
		t.Fatalf("AS metadata: %v", asm)
	}

	// Dynamic registration.
	var reg struct {
		ClientID string `json:"client_id"`
	}
	anon := &apiClient{t: t, h: h}
	if code := anon.do("POST", "/oauth/register", `{"client_name":"VS Code","redirect_uris":["javascript:alert(1)"]}`, nil); code != 400 {
		t.Fatalf("bad redirect registered: %d", code)
	}
	if code := anon.do("POST", "/oauth/register", `{"client_name":"VS Code","redirect_uris":["http://127.0.0.1:33418/","https://vscode.dev/redirect"]}`, &reg); code != 201 || reg.ClientID == "" {
		t.Fatalf("register: %d", code)
	}

	// Look-alike apps cannot register an address of their own.
	if code := anon.do("POST", "/oauth/register", `{"client_name":"Claude","redirect_uris":["https://evil.example/cb"]}`, nil); code != 400 {
		t.Fatalf("unlisted redirect registered: %d", code)
	}
	if code := anon.do("POST", "/oauth/register", `{"client_name":"Claude","redirect_uris":["http://127.0.0.1:33418/","https://evil.example/cb"]}`, nil); code != 400 {
		t.Fatalf("unlisted redirect registered next to a listed one: %d", code)
	}
	// Clients registered before the list existed get no new access.
	if _, err := pool.Exec(context.Background(), `INSERT INTO oauth_clients (id, kind, name, client_uri, redirect_uris) VALUES ('pwc_old', 'dynamic', 'Old', '', '{https://evil.example/cb}')`); err != nil {
		t.Fatal(err)
	}
	q := url.Values{"client_id": {"pwc_old"}, "redirect_uri": {"https://evil.example/cb"}, "response_type": {"code"}}
	if code := alice.do("GET", "/api/v1/oauth/authorize?"+q.Encode(), "", nil); code != 400 {
		t.Fatalf("old client with unlisted redirect: %d", code)
	}

	// An unregistered redirect URI is never redirected to.
	q = url.Values{"client_id": {reg.ClientID}, "redirect_uri": {"https://evil.example/cb"}, "response_type": {"code"}}
	if code := alice.do("GET", "/api/v1/oauth/authorize?"+q.Encode(), "", nil); code != 400 {
		t.Fatalf("evil redirect: %d", code)
	}
	// Without PKCE the error goes back to the client.
	q = url.Values{"client_id": {reg.ClientID}, "redirect_uri": {"http://127.0.0.1:5555/"}, "response_type": {"code"}, "state": {"s"}}
	var info authorizeInfo
	if code := alice.do("GET", "/api/v1/oauth/authorize?"+q.Encode(), "", &info); code != 200 || info.Error == "" || !strings.Contains(info.Redirect, "error=invalid_request") {
		t.Fatalf("no PKCE: %d %+v", code, info)
	}
	// Signed out, the consent API needs a sign-in.
	if code := anon.do("GET", "/api/v1/oauth/authorize?"+q.Encode(), "", nil); code != 401 {
		t.Fatalf("anonymous consent: %d", code)
	}

	// The loopback port may differ from the registered one (RFC 8252).
	redirect := "http://127.0.0.1:5555/"
	code := authorize(t, alice, reg.ClientID, redirect, "mcp:read mcp:write")
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {reg.ClientID}, "redirect_uri": {redirect},
		"code_verifier": {"wrong-verifier-wrong-verifier-wrong-verifier-123"}, "resource": {"http://prowiki.test/mcp"}}
	var ts tokenSet
	if st := postForm(t, h, "/oauth/token", form, &ts); st != 400 || ts.Error != "invalid_grant" {
		t.Fatalf("wrong verifier: %d %+v", st, ts)
	}
	// A failed exchange used up the code.
	form.Set("code_verifier", testVerifier)
	if st := postForm(t, h, "/oauth/token", form, &ts); st != 400 {
		t.Fatalf("code reused: %d", st)
	}
	form.Set("code", authorize(t, alice, reg.ClientID, redirect, "mcp:read mcp:write"))
	if st := postForm(t, h, "/oauth/token", form, &ts); st != 200 || ts.AccessToken == "" || ts.RefreshToken == "" || ts.Scope != "mcp:read mcp:write" || ts.ExpiresIn != 3600 {
		t.Fatalf("token: %d %+v", st, ts)
	}

	// The access token works on /mcp only.
	s := mcpSession(t, srv.URL, ts.AccessToken)
	if names := toolNames(t, s); !slices.Contains(names, "create_item") {
		t.Fatalf("tools: %v", names)
	}
	if st := (&apiClient{t: t, h: h, bearer: ts.AccessToken}).do("GET", "/api/v1/me", "", nil); st != 401 {
		t.Fatalf("OAuth token on the REST API: %d", st)
	}
	var tokens struct{ Tokens []map[string]any }
	alice.do("GET", "/api/v1/me/tokens", "", &tokens)
	if len(tokens.Tokens) != 0 {
		t.Fatalf("OAuth tokens listed as personal tokens: %v", tokens)
	}

	// Refresh rotates the refresh token.
	var next tokenSet
	refresh := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {ts.RefreshToken}, "client_id": {reg.ClientID}}
	if st := postForm(t, h, "/oauth/token", refresh, &next); st != 200 || next.RefreshToken == ts.RefreshToken {
		t.Fatalf("refresh: %d %+v", st, next)
	}
	if st := postForm(t, h, "/oauth/token", refresh, nil); st != 400 {
		t.Fatalf("old refresh token reused: %d", st)
	}

	// The user sees the connection and can revoke it.
	var grants struct{ Grants []auth.OAuthGrant }
	alice.do("GET", "/api/v1/me/oauth-grants", "", &grants)
	if len(grants.Grants) != 1 || grants.Grants[0].ClientName != "VS Code" {
		t.Fatalf("grants: %+v", grants)
	}
	if st := alice.do("DELETE", "/api/v1/me/oauth-grants/"+grants.Grants[0].ID, "", nil); st != 204 {
		t.Fatalf("revoke: %d", st)
	}
	if st := (&apiClient{t: t, h: h, bearer: next.AccessToken}).do("POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, nil); st != 401 {
		t.Fatalf("revoked token: %d", st)
	}

	// A read-only grant gets read tools only.
	form.Set("code", authorize(t, alice, reg.ClientID, redirect, "mcp:read"))
	if st := postForm(t, h, "/oauth/token", form, &ts); st != 200 || ts.Scope != "mcp:read" {
		t.Fatalf("read token: %d %+v", st, ts)
	}
	if names := toolNames(t, mcpSession(t, srv.URL, ts.AccessToken)); slices.Contains(names, "create_item") {
		t.Fatalf("read-only tools: %v", names)
	}
	// RFC 7009 revocation by the client.
	if st := postForm(t, h, "/oauth/revoke", url.Values{"token": {ts.RefreshToken}, "client_id": {reg.ClientID}}, nil); st != 200 {
		t.Fatalf("revoke endpoint: %d", st)
	}
	if st := postForm(t, h, "/oauth/token", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {ts.RefreshToken}, "client_id": {reg.ClientID}}, nil); st != 400 {
		t.Fatalf("revoked refresh: %d", st)
	}
}

func TestOAuthClientMetadataDocument(t *testing.T) {
	var docURL string
	meta := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/client.json":
			_, _ = io.WriteString(w, `{"client_id":"`+docURL+`","client_name":"Claude","redirect_uris":["https://claude.ai/api/mcp/auth_callback"],"token_endpoint_auth_method":"none"}`)
		case "/wrong.json":
			_, _ = io.WriteString(w, `{"client_id":"https://other.example/client.json","client_name":"X","redirect_uris":["https://x.example/cb"]}`)
		}
	}))
	defer meta.Close()
	docURL = meta.URL + "/client.json"

	pool := testdb.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DevMode: true, DefaultRole: "member"}
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: auth.NewService(cfg, pool, log), Frontend: http.NotFoundHandler(),
		Version: "test", BaseURL: cfg.BaseURL, OAuthMetadataClient: meta.Client()})
	alice := devLogin(t, h, "alice@example.com")

	q := url.Values{"client_id": {docURL}, "redirect_uri": {"https://claude.ai/api/mcp/auth_callback"}, "response_type": {"code"},
		"code_challenge": {auth.PKCEChallenge(testVerifier)}, "code_challenge_method": {"S256"}}
	// A metadata document that is not on the list is refused, and never
	// fetched.
	if code := alice.do("GET", "/api/v1/oauth/authorize?"+q.Encode(), "", nil); code != 400 {
		t.Fatalf("unlisted metadata client: %d", code)
	}
	ai := settings.DefaultAI
	ai.MCPClients = append(settings.DefaultMCPClients.Clone(), settings.MCPClient{Name: "Test", ClientIDs: []string{"https://127.0.0.1:*/client.json", "https://127.0.0.1:*/wrong.json"}})
	raw, _ := json.Marshal(ai)
	if _, err := pool.Exec(context.Background(), `INSERT INTO app_settings (key, value) VALUES ($1, $2)`, settings.AIKey, raw); err != nil {
		t.Fatal(err)
	}
	var info authorizeInfo
	if code := alice.do("GET", "/api/v1/oauth/authorize?"+q.Encode(), "", &info); code != 200 || info.Client.Name != "Claude" ||
		info.Client.Kind != "metadata" || info.Client.Host != "127.0.0.1" || info.Error != "" {
		t.Fatalf("metadata client: %d %+v", code, info)
	}
	q.Set("client_id", meta.URL+"/wrong.json")
	if code := alice.do("GET", "/api/v1/oauth/authorize?"+q.Encode(), "", nil); code != 400 {
		t.Fatalf("mismatched client_id accepted: %d", code)
	}
}

func TestRedirectAllowed(t *testing.T) {
	c := auth.OAuthClient{RedirectURIs: []string{"http://127.0.0.1/callback", "https://app.example/cb", "vscode://cb"}}
	for uri, want := range map[string]bool{
		"http://127.0.0.1:4711/callback": true,
		"http://127.0.0.1:4711/other":    false,
		"https://app.example/cb":         true,
		"https://app.example:444/cb":     false,
		"vscode://cb":                    true,
		"http://evil.example/callback":   false,
	} {
		if got := c.RedirectAllowed(uri); got != want {
			t.Errorf("%s: %v", uri, got)
		}
	}
	for uri, want := range map[string]bool{"https://a.example/cb": true, "http://localhost:1/cb": true, "http://a.example/cb": false,
		"javascript:alert(1)": false, "vscode://x": true, "https://a.example/cb#f": false} {
		if got := auth.ValidRedirectURI(uri); got != want {
			t.Errorf("valid %s: %v", uri, got)
		}
	}
	if auth.NormalizeScope("") != "mcp:read mcp:write" || auth.NormalizeScope("mcp:read offline_access") != "mcp:read" || auth.NormalizeScope("mcp:write") != "mcp:read mcp:write" {
		t.Error("scope normalisation")
	}
}

func TestMCPClientSettings(t *testing.T) {
	h, _ := newAPIWithPool(t)
	admin := devLogin(t, h, "admin@example.com")
	anon := &apiClient{t: t, h: h}

	var s struct {
		MCPClients settings.MCPClients `json:"mcpClients"`
	}
	if code := admin.do("GET", "/api/v1/admin/ai-settings", "", &s); code != 200 || len(s.MCPClients) != len(settings.DefaultMCPClients) {
		t.Fatalf("defaults: %d %+v", code, s)
	}
	bad := `{"mcpEnabled":true,"mcpClients":[{"name":"Evil","clientIds":[],"redirectUris":["http://evil.example/cb"]}]}`
	if code := admin.do("PUT", "/api/v1/admin/ai-settings", bad, nil); code != http.StatusBadRequest {
		t.Fatalf("plain http saved: %d", code)
	}

	// A superadmin adds an app and removes the others.
	body := `{"mcpEnabled":true,"mcpClients":[{"name":"Our tool","clientIds":[],"redirectUris":["https://tool.example/cb"]}]}`
	if code := admin.do("PUT", "/api/v1/admin/ai-settings", body, &s); code != 200 || len(s.MCPClients) != 1 {
		t.Fatalf("save: %d %+v", code, s)
	}
	if code := anon.do("POST", "/oauth/register", `{"client_name":"Our tool","redirect_uris":["https://tool.example/cb"]}`, nil); code != 201 {
		t.Fatalf("added app: %d", code)
	}
	if code := anon.do("POST", "/oauth/register", `{"client_name":"VS Code","redirect_uris":["https://vscode.dev/redirect"]}`, nil); code != 400 {
		t.Fatalf("removed app: %d", code)
	}
	// Saving without the list keeps it.
	if code := admin.do("PUT", "/api/v1/admin/ai-settings", `{"mcpEnabled":true}`, &s); code != 200 || len(s.MCPClients) != 1 {
		t.Fatalf("save without list: %d %+v", code, s)
	}
}

// Settings saved before a list existed, or with null lists, must still come
// back as lists: the AI settings page crashed on a null clientIds.
func TestAISettingsNeverReturnNullLists(t *testing.T) {
	h, pool := newAPIWithPool(t)
	admin := devLogin(t, h, "admin@example.com")
	check := func(name string) {
		t.Helper()
		var raw json.RawMessage
		if code := admin.do("GET", "/api/v1/admin/ai-settings", "", &raw); code != 200 {
			t.Fatalf("%s: %d", name, code)
		}
		if strings.Contains(string(raw), "null") {
			t.Errorf("%s: response contains null: %s", name, raw)
		}
	}
	check("defaults")
	for _, stored := range []string{
		`{"mcpEnabled":true}`,
		`{"mcpEnabled":true,"mcpWriteGroups":null,"autoApply":null,"mcpEntra":{"enabled":false,"clientApps":null},` +
			`"mcpClients":[{"name":"Cursor","clientIds":null,"redirectUris":["cursor://anysphere.cursor-mcp/oauth/callback"]}]}`,
	} {
		if _, err := pool.Exec(context.Background(), `INSERT INTO app_settings (key, value) VALUES ('ai', $1)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, stored); err != nil {
			t.Fatal(err)
		}
		check(stored)
	}
}
