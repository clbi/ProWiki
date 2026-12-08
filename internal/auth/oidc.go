package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/identity"
)

// provider wraps one configured OIDC identity provider. Discovery is done
// lazily and retried, so ProWiki starts even if an IdP is briefly down.
type provider struct {
	cfg         config.OIDCProvider
	redirectURL string

	mu       sync.Mutex
	oauth    *oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func (p *provider) init(ctx context.Context) (*oauth2.Config, *oidc.IDTokenVerifier, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.oauth != nil {
		return p.oauth, p.verifier, nil
	}
	op, err := oidc.NewProvider(ctx, p.cfg.Issuer)
	if err != nil {
		return nil, nil, fmt.Errorf("oidc discovery for %s: %w", p.cfg.ID, err)
	}
	p.oauth = &oauth2.Config{
		ClientID:     p.cfg.ClientID,
		ClientSecret: p.cfg.ClientSecret,
		Endpoint:     op.Endpoint(),
		RedirectURL:  p.redirectURL,
		Scopes:       p.cfg.Scopes,
	}
	p.verifier = op.Verifier(&oidc.Config{ClientID: p.cfg.ClientID})
	return p.oauth, p.verifier, nil
}

// CheckIssuer fetches the issuer's OpenID configuration and reports what is
// wrong with it.
func CheckIssuer(ctx context.Context, issuer string) error {
	_, err := oidc.NewProvider(ctx, issuer)
	return err
}

// claims extracts a Login from verified ID token claims.
func (p *provider) claims(tok *oidc.IDToken) (l identity.Login, groupOverage bool, err error) {
	var raw map[string]any
	if err := tok.Claims(&raw); err != nil {
		return l, false, err
	}
	str := func(k string) string { s, _ := raw[k].(string); return s }

	email := str("email")
	if email == "" {
		// Entra often omits email; preferred_username or upn is the sign-in address.
		for _, k := range []string{"preferred_username", "upn"} {
			if v := str(k); strings.Contains(v, "@") {
				email = v
				break
			}
		}
	}
	l = identity.Login{
		Provider:      p.cfg.ID,
		Subject:       tok.Subject,
		Email:         email,
		EmailVerified: emailVerified(raw["email_verified"], p.cfg.TrustEmail),
		Name:          str("name"),
	}
	if p.cfg.Type == "entra" && raw["email_verified"] == nil {
		l.EmailVerified = entraEmailVerified(raw, p.cfg.TrustEmail)
	}
	// Entra uses the stable object id (oid) rather than the pairwise sub.
	if p.cfg.Type == "entra" && str("oid") != "" {
		l.Subject = str("oid")
	}

	groups, err := stringsAt(raw, p.cfg.GroupsClaim)
	if errors.Is(err, errGroupOverage) {
		return l, true, nil
	}
	if err != nil {
		return l, false, err
	}
	l.Groups = groups
	return l, false, nil
}

// emailVerified reads the email_verified claim. Some providers send it as
// the string "true". Without the claim, the email counts as verified only
// when the provider is trusted to issue only addresses it manages.
func emailVerified(claim any, trust bool) bool {
	switch v := claim.(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true")
	case nil:
		return trust
	}
	return false
}

// entraEmailVerified decides whether an Entra token's email can be trusted;
// Entra sends no email_verified. The optional xms_edov claim (email domain
// owner verified) decides when present. Without it, guest accounts
// (an idp claim, acct 1 or #EXT# in the user principal name) are not trusted: their email comes
// from their home organization or a personal account, and linking it to an
// existing ProWiki user by address could hand that account to someone else.
// Members of the tenant are trusted as configured (TrustEmail).
func entraEmailVerified(raw map[string]any, trust bool) bool {
	switch v := raw["xms_edov"].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true") || v == "1"
	case float64:
		return v == 1
	}
	if guest, _ := raw["acct"].(float64); guest == 1 {
		return false
	}
	// Entra adds idp only when another identity provider (the guest's home
	// tenant or a Microsoft account) signed the user in.
	if idp, _ := raw["idp"].(string); idp != "" && idp != raw["iss"] {
		return false
	}
	for _, k := range []string{"upn", "preferred_username"} {
		if s, _ := raw[k].(string); strings.Contains(strings.ToUpper(s), "#EXT#") {
			return false
		}
	}
	return trust
}

// errGroupOverage means Entra left out the groups claim because the user is
// in too many groups.
var errGroupOverage = errors.New("the identity provider sent too many groups to fit in the token; " +
	"assign groups to the application in Entra or emit only groups assigned to the application")

// stringsAt reads a list of strings at a dotted claim path such as
// "groups" or "realm_access.roles".
func stringsAt(raw map[string]any, path string) ([]string, error) {
	if names, ok := raw["_claim_names"].(map[string]any); ok {
		if _, overage := names[path]; overage {
			return nil, errGroupOverage
		}
	}
	var cur any = raw
	for _, part := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, nil
		}
		cur = m[part]
	}
	switch v := cur.(type) {
	case nil:
		return nil, nil
	case string:
		return []string{v}, nil
	case []any:
		out := make([]string, 0, len(v))
		for _, x := range v {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out, nil
	default:
		b, _ := json.Marshal(v)
		return nil, fmt.Errorf("claim %q has unexpected type: %s", path, b)
	}
}
