package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

// OAuth 2.1 authorization server for MCP clients. ProWiki issues short-lived
// access tokens that only work on /mcp, and rotating refresh tokens.

// Scopes.
const (
	ScopeRead  = "mcp:read"
	ScopeWrite = "mcp:write"
)

// Lifetimes.
const (
	OAuthCodeTTL    = time.Minute
	OAuthAccessTTL  = time.Hour
	OAuthRefreshTTL = 30 * 24 * time.Hour
	// metadataTTL is how long a fetched client ID metadata document is used.
	metadataTTL = time.Hour
)

// Client kinds.
const (
	ClientDynamic  = "dynamic"
	ClientMetadata = "metadata"
)

// OAuthError is an error with an OAuth error code, such as invalid_grant.
type OAuthError struct {
	Code        string
	Description string
}

func (e *OAuthError) Error() string { return e.Code + ": " + e.Description }

func oauthErr(code, format string, args ...any) error {
	return &OAuthError{Code: code, Description: fmt.Sprintf(format, args...)}
}

// OAuthClient is a client that may ask users for access.
type OAuthClient struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	Name         string    `json:"name"`
	ClientURI    string    `json:"clientUri"`
	RedirectURIs []string  `json:"redirectUris"`
	CreatedAt    time.Time `json:"-"`
	FetchedAt    time.Time `json:"-"`
}

// NormalizeScope keeps the known scopes in a requested scope string. Write
// includes read. Unknown scopes, such as offline_access, are dropped; when
// nothing known is left, both scopes are granted, and the server settings and
// the user's permissions still limit what the client can do.
func NormalizeScope(scope string) string {
	var read, write bool
	for _, s := range strings.Fields(scope) {
		switch s {
		case ScopeRead:
			read = true
		case ScopeWrite:
			read, write = true, true
		}
	}
	switch {
	case write || !read:
		return ScopeRead + " " + ScopeWrite
	default:
		return ScopeRead
	}
}

// ScopeAllowsWrite reports whether scope includes mcp:write.
func ScopeAllowsWrite(scope string) bool { return slices.Contains(strings.Fields(scope), ScopeWrite) }

// ValidRedirectURI reports whether u may be registered as a redirect URI:
// https, http on a loopback address (RFC 8252), or a private-use scheme for
// native apps such as vscode://. Fragments are not allowed.
func ValidRedirectURI(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Fragment != "" || u.User != nil || len(raw) > 2000 {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return u.Host != ""
	case "http":
		return isLoopback(u.Hostname())
	case "", "javascript", "data", "file", "vbscript", "blob", "about", "ftp", "ws", "wss":
		return false
	}
	// Private-use schemes contain a period or are well known app schemes.
	return u.Scheme != ""
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// RedirectAllowed reports whether uri matches one of the client's redirect
// URIs exactly, or, for loopback http URIs, apart from the port (RFC 8252
// section 7.3).
func (c OAuthClient) RedirectAllowed(uri string) bool {
	if slices.Contains(c.RedirectURIs, uri) {
		return true
	}
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "http" || !isLoopback(u.Hostname()) {
		return false
	}
	for _, r := range c.RedirectURIs {
		ru, err := url.Parse(r)
		if err != nil || ru.Scheme != "http" || ru.Hostname() != u.Hostname() {
			continue
		}
		if ru.Path == u.Path && ru.RawQuery == u.RawQuery {
			return true
		}
	}
	return false
}

// ClientPolicy says which MCP client apps may ask users for access. A
// superadmin keeps the list in the AI settings.
type ClientPolicy interface {
	// AllowsClientID reports whether id is the client ID metadata document
	// URL of an allowed app.
	AllowsClientID(id string) bool
	// AllowsRedirect reports whether uri is a redirect URI of an allowed app.
	AllowsRedirect(uri string) bool
}

// notAllowedHint tells the user what to do about an app that is not allowed.
const notAllowedHint = "a superadmin can allow it under Settings, AI, MCP client apps"

// RegisterClient adds a dynamically registered client (RFC 7591). Every
// redirect URI must belong to an allowed app, so a look-alike app cannot
// receive authorization codes at an address of its own.
func RegisterClient(ctx context.Context, db identity.DB, policy ClientPolicy, name, clientURI string, redirectURIs []string) (OAuthClient, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "MCP client"
	}
	if len(name) > 100 {
		name = name[:100]
	}
	if len(redirectURIs) == 0 || len(redirectURIs) > 10 {
		return OAuthClient{}, oauthErr("invalid_redirect_uri", "send 1 to 10 redirect URIs")
	}
	for _, r := range redirectURIs {
		if !ValidRedirectURI(r) {
			return OAuthClient{}, oauthErr("invalid_redirect_uri", "%q is not an allowed redirect URI", r)
		}
		if !policy.AllowsRedirect(r) {
			return OAuthClient{}, oauthErr("invalid_redirect_uri", "%q does not belong to an allowed MCP client app; %s", r, notAllowedHint)
		}
	}
	if clientURI != "" && !strings.HasPrefix(clientURI, "https://") {
		clientURI = ""
	}
	c := OAuthClient{ID: "pwc_" + randomToken(16), Kind: ClientDynamic, Name: name, ClientURI: clientURI, RedirectURIs: redirectURIs}
	err := db.QueryRow(ctx, `INSERT INTO oauth_clients (id, kind, name, client_uri, redirect_uris) VALUES ($1, $2, $3, $4, $5)
		RETURNING created_at, fetched_at`, c.ID, c.Kind, c.Name, c.ClientURI, c.RedirectURIs).Scan(&c.CreatedAt, &c.FetchedAt)
	return c, err
}

// IsMetadataClientID reports whether id is a client ID metadata document URL:
// https with a path.
func IsMetadataClientID(id string) bool {
	u, err := url.Parse(id)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.Path != "" && u.Path != "/" && u.Fragment == "" && u.User == nil
}

// ResolveClient returns the client for id. A metadata document URL must
// belong to an allowed app; it is fetched with httpClient and cached for an
// hour.
func ResolveClient(ctx context.Context, db identity.DB, httpClient *http.Client, policy ClientPolicy, id string) (OAuthClient, error) {
	if IsMetadataClientID(id) && !policy.AllowsClientID(id) {
		return OAuthClient{}, oauthErr("invalid_client", "this app is not on the list of allowed MCP client apps; %s", notAllowedHint)
	}
	var c OAuthClient
	err := db.QueryRow(ctx, `SELECT id, kind, name, client_uri, redirect_uris, created_at, fetched_at FROM oauth_clients WHERE id = $1`, id).
		Scan(&c.ID, &c.Kind, &c.Name, &c.ClientURI, &c.RedirectURIs, &c.CreatedAt, &c.FetchedAt)
	found := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return c, err
	}
	if !IsMetadataClientID(id) {
		if !found {
			return c, oauthErr("invalid_client", "unknown client")
		}
		return c, nil
	}
	if found && time.Since(c.FetchedAt) < metadataTTL {
		return c, nil
	}
	fetched, err := fetchClientMetadata(ctx, httpClient, id)
	if err != nil {
		return c, err
	}
	err = db.QueryRow(ctx, `
		INSERT INTO oauth_clients (id, kind, name, client_uri, redirect_uris) VALUES ($1, 'metadata', $2, $3, $4)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, client_uri = EXCLUDED.client_uri,
			redirect_uris = EXCLUDED.redirect_uris, fetched_at = now()
		RETURNING kind, created_at, fetched_at`, id, fetched.Name, fetched.ClientURI, fetched.RedirectURIs).
		Scan(&fetched.Kind, &fetched.CreatedAt, &fetched.FetchedAt)
	return fetched, err
}

func fetchClientMetadata(ctx context.Context, httpClient *http.Client, id string) (OAuthClient, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, id, nil)
	if err != nil {
		return OAuthClient{}, oauthErr("invalid_client", "bad client id")
	}
	req.Header.Set("Accept", "application/json")
	res, err := httpClient.Do(req)
	if err != nil {
		return OAuthClient{}, oauthErr("invalid_client", "could not fetch the client metadata document: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return OAuthClient{}, oauthErr("invalid_client", "the client metadata document answered %s", res.Status)
	}
	var doc struct {
		ClientID     string   `json:"client_id"`
		ClientName   string   `json:"client_name"`
		ClientURI    string   `json:"client_uri"`
		RedirectURIs []string `json:"redirect_uris"`
		AuthMethod   string   `json:"token_endpoint_auth_method"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&doc); err != nil {
		return OAuthClient{}, oauthErr("invalid_client", "the client metadata document is not valid JSON")
	}
	if doc.ClientID != id {
		return OAuthClient{}, oauthErr("invalid_client", "the client metadata document has a different client_id")
	}
	if doc.AuthMethod != "" && doc.AuthMethod != "none" {
		return OAuthClient{}, oauthErr("invalid_client", "only public clients (token_endpoint_auth_method none) are supported")
	}
	if len(doc.RedirectURIs) == 0 {
		return OAuthClient{}, oauthErr("invalid_client", "the client metadata document has no redirect_uris")
	}
	for _, r := range doc.RedirectURIs {
		if !ValidRedirectURI(r) {
			return OAuthClient{}, oauthErr("invalid_client", "%q is not an allowed redirect URI", r)
		}
	}
	name := strings.TrimSpace(doc.ClientName)
	if name == "" {
		u, _ := url.Parse(id)
		name = u.Host
	}
	if len(name) > 100 {
		name = name[:100]
	}
	if !strings.HasPrefix(doc.ClientURI, "https://") {
		doc.ClientURI = ""
	}
	return OAuthClient{ID: id, Kind: ClientMetadata, Name: name, ClientURI: doc.ClientURI, RedirectURIs: doc.RedirectURIs}, nil
}

// CreateCode stores an authorization code for the user's consent and
// returns it.
func CreateCode(ctx context.Context, db identity.DB, c OAuthClient, userID, redirectURI, codeChallenge, scope string) (string, error) {
	code := "pwo_" + randomToken(32)
	_, err := db.Exec(ctx, `DELETE FROM oauth_codes WHERE expires_at < now()`)
	if err != nil {
		return "", err
	}
	_, err = db.Exec(ctx, `INSERT INTO oauth_codes (code_hash, client_id, user_id, redirect_uri, code_challenge, scope, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, hashToken(code), c.ID, userID, redirectURI, codeChallenge, scope, time.Now().Add(OAuthCodeTTL))
	if err != nil {
		return "", err
	}
	return code, audit.Record(ctx, db, audit.Entry{Action: "oauth.authorize", ObjectType: "oauth_client", ObjectID: c.ID,
		After: map[string]any{"client": c.Name, "scope": scope}})
}

// TokenSet is the token endpoint's answer.
type TokenSet struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// PKCEChallenge is the S256 code challenge of verifier.
func PKCEChallenge(verifier string) string {
	h := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

func validVerifier(v string) bool {
	if len(v) < 43 || len(v) > 128 {
		return false
	}
	for _, r := range v {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("-._~", r)) {
			return false
		}
	}
	return true
}

// codeDB deletes codes and starts transactions, such as a pgxpool.Pool.
type codeDB interface {
	identity.DB
	beginner
}

// ExchangeCode turns an authorization code into tokens. The code is used up
// by the first attempt, even a failed one.
func ExchangeCode(ctx context.Context, db codeDB, code, clientID, redirectURI, verifier string) (TokenSet, error) {
	var userID, storedClient, storedRedirect, challenge, scope string
	var expires time.Time
	err := db.QueryRow(ctx, `DELETE FROM oauth_codes WHERE code_hash = $1
		RETURNING user_id, client_id, redirect_uri, code_challenge, scope, expires_at`, hashToken(code)).
		Scan(&userID, &storedClient, &storedRedirect, &challenge, &scope, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return TokenSet{}, oauthErr("invalid_grant", "unknown or used authorization code")
	}
	if err != nil {
		return TokenSet{}, err
	}
	switch {
	case time.Now().After(expires):
		return TokenSet{}, oauthErr("invalid_grant", "the authorization code has expired")
	case storedClient != clientID:
		return TokenSet{}, oauthErr("invalid_grant", "the code was issued to another client")
	case storedRedirect != redirectURI:
		return TokenSet{}, oauthErr("invalid_grant", "redirect_uri does not match the authorization request")
	case !validVerifier(verifier) || subtle.ConstantTimeCompare([]byte(PKCEChallenge(verifier)), []byte(challenge)) != 1:
		return TokenSet{}, oauthErr("invalid_grant", "code_verifier does not match")
	}
	var ts TokenSet
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := activeUser(ctx, tx, userID); err != nil {
			return oauthErr("invalid_grant", "the user can no longer sign in")
		}
		refresh := "pwr_" + randomToken(32)
		var grantID string
		err := tx.QueryRow(ctx, `INSERT INTO oauth_grants (client_id, user_id, scope, refresh_hash, refresh_expires_at)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, clientID, userID, scope, hashToken(refresh), time.Now().Add(OAuthRefreshTTL)).Scan(&grantID)
		if err != nil {
			return err
		}
		access, err := issueAccessToken(ctx, tx, grantID, userID, clientID, scope)
		if err != nil {
			return err
		}
		ts = TokenSet{AccessToken: access, TokenType: "Bearer", ExpiresIn: int(OAuthAccessTTL.Seconds()), RefreshToken: refresh, Scope: scope}
		return nil
	})
	return ts, err
}

func issueAccessToken(ctx context.Context, tx pgx.Tx, grantID, userID, clientID, scope string) (string, error) {
	var name string
	if err := tx.QueryRow(ctx, `SELECT name FROM oauth_clients WHERE id = $1`, clientID).Scan(&name); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM api_tokens WHERE oauth_grant_id = $1 AND expires_at < now()`, grantID); err != nil {
		return "", err
	}
	secret := TokenPrefix + randomToken(32)
	_, err := tx.Exec(ctx, `INSERT INTO api_tokens (user_id, name, token_hash, prefix, read_only, expires_at, oauth_grant_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, userID, "OAuth: "+name, hashToken(secret), secret[:len(TokenPrefix)+6],
		!ScopeAllowsWrite(scope), time.Now().Add(OAuthAccessTTL), grantID)
	return secret, err
}

// RefreshTokens rotates a refresh token and issues a new access token. A
// narrower scope may be asked for.
func RefreshTokens(ctx context.Context, db beginner, refresh, clientID, scope string) (TokenSet, error) {
	var ts TokenSet
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var grantID, userID, storedClient, granted string
		var expires time.Time
		var revoked *time.Time
		err := tx.QueryRow(ctx, `SELECT id, user_id, client_id, scope, refresh_expires_at, revoked_at FROM oauth_grants
			WHERE refresh_hash = $1 FOR UPDATE`, hashToken(refresh)).Scan(&grantID, &userID, &storedClient, &granted, &expires, &revoked)
		if errors.Is(err, pgx.ErrNoRows) {
			return oauthErr("invalid_grant", "unknown refresh token")
		}
		if err != nil {
			return err
		}
		if revoked != nil || time.Now().After(expires) {
			return oauthErr("invalid_grant", "the refresh token has expired or was revoked")
		}
		if storedClient != clientID {
			return oauthErr("invalid_grant", "the refresh token was issued to another client")
		}
		if _, err := activeUser(ctx, tx, userID); err != nil {
			return oauthErr("invalid_grant", "the user can no longer sign in")
		}
		if scope != "" {
			if s := NormalizeScope(scope); ScopeAllowsWrite(s) && !ScopeAllowsWrite(granted) {
				return oauthErr("invalid_scope", "the scope is wider than the user granted")
			} else {
				granted = s
			}
		}
		next := "pwr_" + randomToken(32)
		if _, err := tx.Exec(ctx, `UPDATE oauth_grants SET refresh_hash = $2, refresh_expires_at = $3, scope = $4, last_used_at = now()
			WHERE id = $1`, grantID, hashToken(next), time.Now().Add(OAuthRefreshTTL), granted); err != nil {
			return err
		}
		access, err := issueAccessToken(ctx, tx, grantID, userID, clientID, granted)
		if err != nil {
			return err
		}
		ts = TokenSet{AccessToken: access, TokenType: "Bearer", ExpiresIn: int(OAuthAccessTTL.Seconds()), RefreshToken: next, Scope: granted}
		return nil
	})
	return ts, err
}

// RevokeOAuthToken revokes the grant behind a refresh or access token
// (RFC 7009). Unknown tokens are ignored.
func RevokeOAuthToken(ctx context.Context, db identity.DB, token, clientID string) error {
	h := hashToken(token)
	var grantID, userID string
	err := db.QueryRow(ctx, `SELECT g.id, g.user_id FROM oauth_grants g WHERE g.client_id = $2 AND g.revoked_at IS NULL AND (g.refresh_hash = $1
		OR g.id = (SELECT oauth_grant_id FROM api_tokens WHERE token_hash = $1))`, h, clientID).Scan(&grantID, &userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// The client acts for the user who granted access.
	ctx = audit.WithActor(ctx, audit.Actor{ID: &userID, Type: audit.ActorMCP, Source: audit.SourceMCP})
	return revokeGrant(ctx, db, grantID)
}

func revokeGrant(ctx context.Context, db identity.DB, grantID string) error {
	if _, err := db.Exec(ctx, `UPDATE oauth_grants SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`, grantID); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE api_tokens SET revoked_at = now() WHERE oauth_grant_id = $1 AND revoked_at IS NULL`, grantID); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "oauth.revoke", ObjectType: "oauth_grant", ObjectID: grantID})
}

// OAuthGrant is an app a user has connected.
type OAuthGrant struct {
	ID         string    `json:"id"`
	ClientID   string    `json:"clientId"`
	ClientName string    `json:"clientName"`
	ClientKind string    `json:"clientKind"`
	Scope      string    `json:"scope"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt"`
}

// ListGrants returns the user's active app connections, newest first.
func ListGrants(ctx context.Context, db identity.DB, userID string) ([]OAuthGrant, error) {
	rows, err := db.Query(ctx, `
		SELECT g.id, g.client_id, c.name, c.kind, g.scope, g.created_at,
			GREATEST(g.last_used_at, COALESCE((SELECT max(t.last_used_at) FROM api_tokens t WHERE t.oauth_grant_id = g.id), g.last_used_at))
		FROM oauth_grants g JOIN oauth_clients c ON c.id = g.client_id
		WHERE g.user_id = $1 AND g.revoked_at IS NULL AND g.refresh_expires_at > now()
		ORDER BY g.created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[OAuthGrant])
}

// RevokeGrant disconnects one of the user's apps.
func RevokeGrant(ctx context.Context, db identity.DB, userID, grantID string) error {
	var id string
	err := db.QueryRow(ctx, `SELECT id FROM oauth_grants WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL`, grantID, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.ErrNotFound
	}
	if err != nil {
		return err
	}
	return revokeGrant(ctx, db, id)
}

// beginner starts transactions, such as a pgxpool.Pool.
type beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// MCPResourceMetadataURL is where the MCP server's protected resource
// metadata (RFC 9728) is served.
func MCPResourceMetadataURL(baseURL string) string {
	return strings.TrimSuffix(baseURL, "/") + "/.well-known/oauth-protected-resource/mcp"
}

// MCPChallenge is the WWW-Authenticate value for a 401 from /mcp, pointing
// clients at the resource metadata so they can sign in with OAuth. extra is
// added as is, such as error="invalid_token".
func MCPChallenge(baseURL, extra string) string {
	v := `Bearer resource_metadata="` + MCPResourceMetadataURL(baseURL) + `", scope="` + ScopeRead + " " + ScopeWrite + `"`
	if extra != "" {
		v += ", " + extra
	}
	return v
}

// DeleteUnusedClients removes dynamically registered clients that never got
// a grant within a week. It runs with the hourly housekeeping.
func DeleteUnusedClients(ctx context.Context, db identity.DB) error {
	_, err := db.Exec(ctx, `DELETE FROM oauth_clients c WHERE c.kind = 'dynamic' AND c.created_at < now() - interval '7 days'
		AND NOT EXISTS (SELECT 1 FROM oauth_grants g WHERE g.client_id = c.id)`)
	return err
}
