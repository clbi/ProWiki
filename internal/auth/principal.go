// Package auth handles sign-in (OIDC), browser sessions, API tokens and
// request authentication.
package auth

import (
	"context"

	"github.com/clbi/prowiki/internal/identity"
)

// Principal is the authenticated caller of a request.
type Principal struct {
	User     identity.User
	GroupIDs []string
	// TokenID is set when the request used an API token instead of a session.
	TokenID string
	// Entra is set when the request used a Microsoft Entra access token on
	// the MCP server (settings.MCPEntra).
	Entra bool
	// ReadOnly is set for read-only API tokens.
	ReadOnly bool
	// AI is set when an AI client (the in-app assistant or MCP) acts for the
	// user. Spaces that opted out of AI are then invisible.
	AI bool
}

type principalKey struct{}

// WithPrincipal returns a context carrying p.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom returns the principal in ctx, or false for anonymous requests.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}
