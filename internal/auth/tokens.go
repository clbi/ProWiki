package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

// TokenPrefix starts every API token, so secret scanners can recognise them.
const TokenPrefix = "pwt_"

// APIToken is the stored metadata of a personal API token.
type APIToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	ReadOnly   bool       `json:"readOnly"`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	RevokedAt  *time.Time `json:"revokedAt,omitempty"`
	// OAuth marks an access token issued to an OAuth client. It only works
	// on the MCP server.
	OAuth bool `json:"-" db:"-"`
}

// NewToken holds the parameters for CreateToken.
type NewToken struct {
	Name      string
	ReadOnly  bool
	ExpiresAt *time.Time
}

// CreateToken creates a token for userID and returns its metadata and the
// secret, which is shown once and never stored.
func CreateToken(ctx context.Context, db identity.DB, userID string, n NewToken) (APIToken, string, error) {
	n.Name = strings.TrimSpace(n.Name)
	if n.Name == "" || len(n.Name) > 100 {
		return APIToken{}, "", fmt.Errorf("%w: token name must be 1 to 100 characters", identity.ErrInvalid)
	}
	if n.ExpiresAt != nil && n.ExpiresAt.Before(time.Now()) {
		return APIToken{}, "", fmt.Errorf("%w: expiry must be in the future", identity.ErrInvalid)
	}
	secret := TokenPrefix + randomToken(32)
	prefix := secret[:len(TokenPrefix)+6]

	var t APIToken
	err := db.QueryRow(ctx, `
		INSERT INTO api_tokens (user_id, name, token_hash, prefix, read_only, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, name, prefix, read_only, created_at, expires_at, last_used_at, revoked_at`,
		userID, n.Name, hashToken(secret), prefix, n.ReadOnly, n.ExpiresAt,
	).Scan(&t.ID, &t.Name, &t.Prefix, &t.ReadOnly, &t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt, &t.RevokedAt)
	if err != nil {
		return APIToken{}, "", fmt.Errorf("create token: %w", err)
	}
	if err := audit.Record(ctx, db, audit.Entry{Action: "api_token.create", ObjectType: "api_token", ObjectID: t.ID, After: t}); err != nil {
		return APIToken{}, "", err
	}
	return t, secret, nil
}

// ListTokens returns the user's tokens, newest first.
func ListTokens(ctx context.Context, db identity.DB, userID string) ([]APIToken, error) {
	rows, err := db.Query(ctx, `
		SELECT id, name, prefix, read_only, created_at, expires_at, last_used_at, revoked_at
		FROM api_tokens WHERE user_id = $1 AND oauth_grant_id IS NULL ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[APIToken])
}

// RevokeToken revokes one of the user's tokens.
func RevokeToken(ctx context.Context, db identity.DB, userID, tokenID string) error {
	tag, err := db.Exec(ctx, `UPDATE api_tokens SET revoked_at = now() WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL AND oauth_grant_id IS NULL`,
		tokenID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return identity.ErrNotFound
	}
	return audit.Record(ctx, db, audit.Entry{Action: "api_token.revoke", ObjectType: "api_token", ObjectID: tokenID})
}

// LookupToken returns the user and token for a secret, if it is valid.
func LookupToken(ctx context.Context, db identity.DB, secret string) (identity.User, APIToken, error) {
	if !strings.HasPrefix(secret, TokenPrefix) {
		return identity.User{}, APIToken{}, ErrUnauthenticated
	}
	var t APIToken
	var userID string
	err := db.QueryRow(ctx, `
		UPDATE api_tokens SET last_used_at = CASE WHEN last_used_at IS NULL OR last_used_at < now() - interval '1 minute' THEN now() ELSE last_used_at END
		WHERE token_hash = $1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now())
		RETURNING id, user_id, name, prefix, read_only, created_at, expires_at, last_used_at, revoked_at, oauth_grant_id IS NOT NULL`,
		hashToken(secret)).Scan(&t.ID, &userID, &t.Name, &t.Prefix, &t.ReadOnly, &t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt, &t.RevokedAt, &t.OAuth)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.User{}, APIToken{}, ErrUnauthenticated
	}
	if err != nil {
		return identity.User{}, APIToken{}, err
	}
	u, err := activeUser(ctx, db, userID)
	return u, t, err
}
