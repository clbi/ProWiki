package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/settings"
)

// OAuth 2.1 for MCP clients, following the MCP authorization specification:
// protected resource metadata (RFC 9728), authorization server metadata
// (RFC 8414), client ID metadata documents and dynamic client registration
// (RFC 7591), authorization code with PKCE, resource indicators (RFC 8707),
// issuer in the authorization response (RFC 9207) and revocation (RFC 7009).
// The consent page is part of the web app; it uses /api/v1/oauth/authorize.

// oauthPublic serves the endpoints that MCP clients call without a session,
// outside the authentication middleware.
func (a *api) oauthPublic() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", a.handleResourceMetadata)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", a.handleResourceMetadata)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", a.handleASMetadata)
	mux.HandleFunc("POST /oauth/register", a.handleOAuthRegister)
	mux.HandleFunc("POST /oauth/token", a.handleOAuthToken)
	mux.HandleFunc("POST /oauth/revoke", a.handleOAuthRevoke)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Browser-based MCP clients call these from other origins. No
		// cookies are involved, so any origin may.
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, MCP-Protocol-Version")
			w.Header().Set("Access-Control-Max-Age", "86400")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// isOAuthPublicPath reports whether the path is served by oauthPublic.
func isOAuthPublicPath(p string) bool {
	switch p {
	case "/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp",
		"/.well-known/oauth-authorization-server", "/oauth/register", "/oauth/token", "/oauth/revoke":
		return true
	}
	return false
}

func (a *api) oauthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/oauth/authorize", a.handleAuthorizeInfo)
	mux.HandleFunc("POST /api/v1/oauth/authorize", a.handleAuthorizeDecision)
	mux.HandleFunc("GET /api/v1/me/oauth-grants", a.handleListGrants)
	mux.HandleFunc("DELETE /api/v1/me/oauth-grants/{id}", a.handleRevokeGrant)
}

func (a *api) mcpResource() string { return a.baseURL + "/mcp" }

func (a *api) handleResourceMetadata(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"resource":                 a.mcpResource(),
		"authorization_servers":    []string{a.baseURL},
		"scopes_supported":         []string{auth.ScopeRead, auth.ScopeWrite},
		"bearer_methods_supported": []string{"header"},
		"resource_name":            "ProWiki",
		"resource_documentation":   a.baseURL + "/settings/tokens",
	})
}

func (a *api) handleASMetadata(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"issuer":                                         a.baseURL,
		"authorization_endpoint":                         a.baseURL + "/oauth/authorize",
		"token_endpoint":                                 a.baseURL + "/oauth/token",
		"registration_endpoint":                          a.baseURL + "/oauth/register",
		"revocation_endpoint":                            a.baseURL + "/oauth/revoke",
		"scopes_supported":                               []string{auth.ScopeRead, auth.ScopeWrite},
		"response_types_supported":                       []string{"code"},
		"response_modes_supported":                       []string{"query"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"revocation_endpoint_auth_methods_supported":     []string{"none"},
		"client_id_metadata_document_supported":          true,
		"authorization_response_iss_parameter_supported": true,
	})
}

// oauthError writes an OAuth error response (RFC 6749 section 5.2).
func oauthError(w http.ResponseWriter, status int, code, desc string) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, status, map[string]string{"error": code, "error_description": desc})
}

func (a *api) oauthFail(w http.ResponseWriter, r *http.Request, err error) {
	var oe *auth.OAuthError
	if errors.As(err, &oe) {
		status := http.StatusBadRequest
		if oe.Code == "invalid_client" {
			status = http.StatusUnauthorized
		}
		oauthError(w, status, oe.Code, oe.Description)
		return
	}
	a.log.ErrorContext(r.Context(), "oauth", "error", err)
	oauthError(w, http.StatusInternalServerError, "server_error", "internal server error")
}

func (a *api) mcpOn(w http.ResponseWriter, r *http.Request) bool {
	s, err := settings.GetAI(r.Context(), a.pool)
	if err != nil {
		a.oauthFail(w, r, err)
		return false
	}
	if !s.MCPEnabled {
		oauthError(w, http.StatusForbidden, "access_denied", "an administrator has turned the MCP server off")
		return false
	}
	return true
}

func (a *api) handleOAuthRegister(w http.ResponseWriter, r *http.Request) {
	if !a.mcpOn(w, r) {
		return
	}
	var req struct {
		RedirectURIs []string `json:"redirect_uris"`
		ClientName   string   `json:"client_name"`
		ClientURI    string   `json:"client_uri"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "the body must be a JSON client metadata object")
		return
	}
	s, err := settings.GetAI(r.Context(), a.pool)
	if err != nil {
		a.oauthFail(w, r, err)
		return
	}
	c, err := auth.RegisterClient(r.Context(), a.pool, s.MCPClients, req.ClientName, req.ClientURI, req.RedirectURIs)
	if err != nil {
		a.oauthFail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  c.ID,
		"client_id_issued_at":        c.CreatedAt.Unix(),
		"client_name":                c.Name,
		"client_uri":                 c.ClientURI,
		"redirect_uris":              c.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
}

// formClientID reads client_id from the form, or from HTTP Basic auth for
// clients that send it there.
func formClientID(r *http.Request) string {
	if id := r.PostForm.Get("client_id"); id != "" {
		return id
	}
	if h, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Basic "); ok {
		if b, err := base64.StdEncoding.DecodeString(h); err == nil {
			id, _, _ := strings.Cut(string(b), ":")
			if u, err := url.QueryUnescape(id); err == nil {
				return u
			}
		}
	}
	return ""
}

// resourceOK reports whether an RFC 8707 resource names the MCP server.
func (a *api) resourceOK(res string) bool {
	if res == "" {
		return true // clients from before resource indicators
	}
	got, err := url.Parse(strings.TrimSuffix(res, "/"))
	if err != nil {
		return false
	}
	for _, want := range []string{a.mcpResource(), a.baseURL} {
		w, _ := url.Parse(want)
		if strings.EqualFold(got.Scheme, w.Scheme) && strings.EqualFold(got.Host, w.Host) && got.Path == w.Path && got.RawQuery == "" {
			return true
		}
	}
	return false
}

func (a *api) handleOAuthToken(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "send the parameters as application/x-www-form-urlencoded")
		return
	}
	if !a.mcpOn(w, r) {
		return
	}
	clientID := formClientID(r)
	if clientID == "" {
		oauthError(w, http.StatusUnauthorized, "invalid_client", "client_id is required")
		return
	}
	if !a.resourceOK(r.PostForm.Get("resource")) {
		oauthError(w, http.StatusBadRequest, "invalid_target", "resource must be "+a.mcpResource())
		return
	}
	var ts auth.TokenSet
	var err error
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		ts, err = auth.ExchangeCode(r.Context(), a.pool, r.PostForm.Get("code"), clientID, r.PostForm.Get("redirect_uri"), r.PostForm.Get("code_verifier"))
	case "refresh_token":
		ts, err = auth.RefreshTokens(r.Context(), a.pool, r.PostForm.Get("refresh_token"), clientID, r.PostForm.Get("scope"))
	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "use authorization_code or refresh_token")
		return
	}
	if err != nil {
		a.oauthFail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	httpx.WriteJSON(w, http.StatusOK, ts)
}

func (a *api) handleOAuthRevoke(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "send the parameters as application/x-www-form-urlencoded")
		return
	}
	if err := auth.RevokeOAuthToken(r.Context(), a.pool, r.PostForm.Get("token"), formClientID(r)); err != nil {
		a.oauthFail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

type authorizeRequest struct {
	ClientID            string `json:"client_id"`
	RedirectURI         string `json:"redirect_uri"`
	ResponseType        string `json:"response_type"`
	CodeChallenge       string `json:"code_challenge"`
	CodeChallengeMethod string `json:"code_challenge_method"`
	Scope               string `json:"scope"`
	State               string `json:"state"`
	Resource            string `json:"resource"`
}

type authorizeClient struct {
	auth.OAuthClient
	// Host is the domain that vouches for a metadata document client.
	Host string `json:"host"`
}

type authorizeInfo struct {
	Client       authorizeClient `json:"client"`
	RedirectURI  string          `json:"redirectUri"`
	RedirectHost string          `json:"redirectHost"`
	Scope        string          `json:"scope"`
	Write        bool            `json:"write"`
	// Error is set when the request is invalid but the client and redirect
	// URI are known, so the error can be sent back to the client.
	Error    string `json:"error,omitempty"`
	Redirect string `json:"redirect,omitempty"`
}

// redirectWith adds parameters to the client's redirect URI.
func redirectWith(uri string, params url.Values) string {
	u, _ := url.Parse(uri)
	q := u.Query()
	for k, v := range params {
		q[k] = v
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func (a *api) errorRedirect(req authorizeRequest, code, desc string) string {
	v := url.Values{"error": {code}, "error_description": {desc}, "iss": {a.baseURL}}
	if req.State != "" {
		v.Set("state", req.State)
	}
	return redirectWith(req.RedirectURI, v)
}

// checkAuthorize validates an authorization request. A nil client means the
// error must be shown to the user and never redirected (RFC 6749 4.1.2.1).
func (a *api) checkAuthorize(w http.ResponseWriter, r *http.Request, req authorizeRequest) (authorizeInfo, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return authorizeInfo{}, false
	}
	if p.TokenID != "" {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "sign in with a browser to connect apps")
		return authorizeInfo{}, false
	}
	s, err := settings.GetAI(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return authorizeInfo{}, false
	}
	if !s.MCPEnabled {
		httpx.WriteError(w, http.StatusForbidden, "mcp_disabled", "an administrator has turned the MCP server off")
		return authorizeInfo{}, false
	}
	if req.ClientID == "" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "the app did not send a client_id")
		return authorizeInfo{}, false
	}
	c, err := auth.ResolveClient(r.Context(), a.pool, a.metadataClient, s.MCPClients, req.ClientID)
	var oe *auth.OAuthError
	if errors.As(err, &oe) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_client", oe.Description)
		return authorizeInfo{}, false
	}
	if err != nil {
		a.fail(w, r, err)
		return authorizeInfo{}, false
	}
	if req.RedirectURI == "" && len(c.RedirectURIs) == 1 {
		req.RedirectURI = c.RedirectURIs[0]
	}
	if !c.RedirectAllowed(req.RedirectURI) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_redirect_uri", "the app sent a redirect URI it has not registered")
		return authorizeInfo{}, false
	}
	// Checked again here, so apps registered before the list existed, or
	// removed from it since, cannot get new access.
	if !s.MCPClients.AllowsRedirect(req.RedirectURI) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_redirect_uri", "this app's redirect URI is not on the list of allowed MCP client apps; a superadmin can allow it under Settings, AI, MCP client apps")
		return authorizeInfo{}, false
	}
	info := authorizeInfo{Client: authorizeClient{OAuthClient: c}, RedirectURI: req.RedirectURI}
	if c.Kind == auth.ClientMetadata {
		u, _ := url.Parse(c.ID)
		info.Client.Host = u.Hostname()
	}
	if u, err := url.Parse(req.RedirectURI); err == nil {
		info.RedirectHost = u.Host
		if u.Host == "" {
			info.RedirectHost = u.Scheme + ":"
		}
	}
	info.Scope = auth.NormalizeScope(req.Scope)
	info.Write = s.MCPWriteAllowed(p.GroupIDs) && auth.ScopeAllowsWrite(info.Scope)
	switch {
	case req.ResponseType != "code":
		info.Error, info.Redirect = "The app asked for an unsupported response type.", a.errorRedirect(req, "unsupported_response_type", "use response_type=code")
	case req.CodeChallenge == "" || req.CodeChallengeMethod != "S256":
		info.Error, info.Redirect = "The app did not use PKCE with S256.", a.errorRedirect(req, "invalid_request", "PKCE with code_challenge_method=S256 is required")
	case len(req.CodeChallenge) < 43 || len(req.CodeChallenge) > 128:
		info.Error, info.Redirect = "The app sent an invalid code challenge.", a.errorRedirect(req, "invalid_request", "invalid code_challenge")
	case !a.resourceOK(req.Resource):
		info.Error, info.Redirect = "The app asked for access to another server.", a.errorRedirect(req, "invalid_target", "resource must be "+a.mcpResource())
	}
	return info, true
}

func (a *api) handleAuthorizeInfo(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	req := authorizeRequest{ClientID: q.Get("client_id"), RedirectURI: q.Get("redirect_uri"), ResponseType: q.Get("response_type"),
		CodeChallenge: q.Get("code_challenge"), CodeChallengeMethod: q.Get("code_challenge_method"), Scope: q.Get("scope"),
		State: q.Get("state"), Resource: q.Get("resource")}
	info, ok := a.checkAuthorize(w, r, req)
	if !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, info)
}

func (a *api) handleAuthorizeDecision(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireUser(w, r); !ok {
		return
	}
	var body struct {
		authorizeRequest
		Approve bool `json:"approve"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	req := body.authorizeRequest
	info, ok := a.checkAuthorize(w, r, req)
	if !ok {
		return
	}
	if req.RedirectURI == "" {
		req.RedirectURI = info.RedirectURI
	}
	if info.Error != "" {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"redirect": info.Redirect})
		return
	}
	if !body.Approve {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"redirect": a.errorRedirect(req, "access_denied", "the user declined")})
		return
	}
	p, _ := auth.PrincipalFrom(r.Context())
	code, err := auth.CreateCode(r.Context(), a.pool, info.Client.OAuthClient, p.User.ID, req.RedirectURI, req.CodeChallenge, info.Scope)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	v := url.Values{"code": {code}, "iss": {a.baseURL}}
	if req.State != "" {
		v.Set("state", req.State)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"redirect": redirectWith(req.RedirectURI, v)})
}

func (a *api) handleListGrants(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	grants, err := auth.ListGrants(r.Context(), a.pool, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if grants == nil {
		grants = []auth.OAuthGrant{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"grants": grants})
}

func (a *api) handleRevokeGrant(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	if err := auth.RevokeGrant(r.Context(), a.pool, p.User.ID, r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// defaultMetadataClient fetches client ID metadata documents from public
// addresses only.
func defaultMetadataClient(allowPrivate bool) *http.Client {
	return httpx.NewOutboundClient(5*time.Second, allowPrivate)
}
