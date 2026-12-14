package auth

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/settings"
)

// Access tokens from Microsoft Entra ID on /mcp, for apps such as
// Microsoft 365 Copilot that sign users in with Entra rather than with
// ProWiki's own OAuth server. See settings.MCPEntra and docs/guide/m365-copilot.md.

// entraLogin is where Entra publishes its signing keys. Tests change it.
var entraLogin = "https://login.microsoftonline.com"

// entraKeys caches one key set per tenant; go-oidc refreshes it when Entra
// rotates keys.
type entraKeys struct {
	mu     sync.Mutex
	sets   map[string]*oidc.RemoteKeySet
	client *http.Client
}

func (k *entraKeys) get(tenant string) *oidc.RemoteKeySet {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.sets == nil {
		k.sets = map[string]*oidc.RemoteKeySet{}
	}
	if ks, ok := k.sets[tenant]; ok {
		return ks
	}
	ctx := context.Background()
	if k.client != nil {
		ctx = oidc.ClientContext(ctx, k.client)
	}
	ks := oidc.NewRemoteKeySet(ctx, entraLogin+"/"+tenant+"/discovery/v2.0/keys")
	k.sets[tenant] = ks
	return ks
}

// looksLikeJWT reports whether a bearer token is a JWT rather than a ProWiki
// token.
func looksLikeJWT(s string) bool {
	return strings.HasPrefix(s, "eyJ") && strings.Count(s, ".") == 2
}

// entraClaims are the access token claims ProWiki reads.
type entraClaims struct {
	TenantID string `json:"tid"`
	ObjectID string `json:"oid"`
	Scope    string `json:"scp"`
	AZP      string `json:"azp"`   // v2 tokens
	AppID    string `json:"appid"` // v1 tokens
}

// errEntraRefused is returned for a valid-looking token that the settings
// do not allow; it is logged with its reason and answered like any bad token.
type errEntraRefused struct{ reason string }

func (e errEntraRefused) Error() string { return "entra token refused: " + e.reason }

// verifyEntraToken checks an Entra access token for the MCP server and
// returns the ProWiki user it belongs to and whether it may change data.
func (s *Service) verifyEntraToken(ctx context.Context, raw string) (identity.User, bool, error) {
	ai, err := settings.GetAI(ctx, s.pool)
	if err != nil {
		return identity.User{}, false, err
	}
	cfg := ai.MCPEntra
	if !cfg.Enabled {
		return identity.User{}, false, ErrUnauthenticated
	}
	prov, ok := s.entraProvider(cfg.ProviderID)
	if !ok {
		return identity.User{}, false, errEntraRefused{"the Entra identity provider in the MCP settings is missing or has no tenant id"}
	}
	tenant := strings.ToLower(prov.TenantID)
	verifier := oidc.NewVerifier("", s.entraKeys.get(tenant), &oidc.Config{SkipClientIDCheck: true, SkipIssuerCheck: true})
	tok, err := verifier.Verify(ctx, raw)
	if err != nil {
		return identity.User{}, false, errEntraRefused{"signature or expiry: " + err.Error()}
	}
	// v2 and v1 tokens have different issuers; both are signed with the
	// tenant's keys.
	if tok.Issuer != entraLogin+"/"+tenant+"/v2.0" && tok.Issuer != "https://sts.windows.net/"+tenant+"/" {
		return identity.User{}, false, errEntraRefused{"issuer " + tok.Issuer + " is not the configured tenant"}
	}
	if !slices.ContainsFunc(tok.Audience, func(a string) bool {
		a = strings.ToLower(a)
		return a == cfg.APIClientID || a == "api://"+cfg.APIClientID
	}) {
		return identity.User{}, false, errEntraRefused{"the token is for another application"}
	}
	var c entraClaims
	if err := tok.Claims(&c); err != nil {
		return identity.User{}, false, errEntraRefused{"unreadable claims"}
	}
	if !strings.EqualFold(c.TenantID, tenant) {
		return identity.User{}, false, errEntraRefused{"tenant " + c.TenantID + " is not the configured tenant"}
	}
	// Only delegated tokens, which act for a signed-in user, are accepted.
	scopes := strings.Fields(c.Scope)
	write := slices.Contains(scopes, settings.EntraScopeWrite)
	if c.ObjectID == "" || (!write && !slices.Contains(scopes, settings.EntraScopeRead)) {
		return identity.User{}, false, errEntraRefused{"the token has no user or lacks the MCP.Read or MCP.Write scope"}
	}
	app := strings.ToLower(c.AZP)
	if app == "" {
		app = strings.ToLower(c.AppID)
	}
	if len(cfg.ClientApps) > 0 && !slices.Contains(cfg.ClientApps, app) {
		return identity.User{}, false, errEntraRefused{"client app " + app + " is not allowed"}
	}
	var userID string
	err = s.pool.QueryRow(ctx, `SELECT user_id FROM user_identities WHERE provider = $1 AND subject = $2`, prov.ID, c.ObjectID).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.User{}, false, errEntraRefused{"the user has never signed in to ProWiki with " + prov.Name}
	}
	if err != nil {
		return identity.User{}, false, err
	}
	u, err := activeUser(ctx, s.pool, userID)
	return u, write, err
}

// entraProvider returns the Entra identity provider with id, if it has a
// tenant id (not common or organizations).
func (s *Service) entraProvider(id string) (config.OIDCProvider, bool) {
	for _, p := range s.providerList() {
		if p.ID == id && p.Type == "entra" && settings.IsGUID(p.TenantID) {
			return p, true
		}
	}
	return config.OIDCProvider{}, false
}

// EntraProviderOK reports whether id names an Entra identity provider with
// a tenant id, which the MCP Entra settings need.
func (s *Service) EntraProviderOK(id string) bool {
	_, ok := s.entraProvider(id)
	return ok
}
