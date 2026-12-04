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

// SCIMTokenPrefix starts every SCIM provisioning token.
const SCIMTokenPrefix = "pws_"

// SCIMToken is the stored metadata of a SCIM provisioning token.
type SCIMToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	RevokedAt  *time.Time `json:"revokedAt,omitempty"`
}

// CreateSCIMToken creates a provisioning token and returns the secret, which
// is shown once.
func CreateSCIMToken(ctx context.Context, db identity.DB, name, creatorID string) (SCIMToken, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return SCIMToken{}, "", fmt.Errorf("%w: token name must be 1 to 100 characters", identity.ErrInvalid)
	}
	secret := SCIMTokenPrefix + randomToken(32)
	var t SCIMToken
	err := db.QueryRow(ctx, `INSERT INTO scim_tokens (name, token_hash, prefix, created_by) VALUES ($1, $2, $3, $4)
		RETURNING id, name, prefix, created_at, last_used_at, revoked_at`, name, hashToken(secret), secret[:len(SCIMTokenPrefix)+6], creatorID).
		Scan(&t.ID, &t.Name, &t.Prefix, &t.CreatedAt, &t.LastUsedAt, &t.RevokedAt)
	if err != nil {
		return t, "", err
	}
	return t, secret, audit.Record(ctx, db, audit.Entry{Action: "scim_token.create", ObjectType: "scim_token", ObjectID: t.ID, After: t})
}

// ListSCIMTokens returns all provisioning tokens, newest first.
func ListSCIMTokens(ctx context.Context, db identity.DB) ([]SCIMToken, error) {
	rows, err := db.Query(ctx, `SELECT id, name, prefix, created_at, last_used_at, revoked_at FROM scim_tokens ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[SCIMToken])
}

// RevokeSCIMToken revokes a provisioning token.
func RevokeSCIMToken(ctx context.Context, db identity.DB, id string) error {
	tag, err := db.Exec(ctx, `UPDATE scim_tokens SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return identity.ErrNotFound
	}
	return audit.Record(ctx, db, audit.Entry{Action: "scim_token.revoke", ObjectType: "scim_token", ObjectID: id})
}

// LookupSCIMToken returns the token for a secret, if it is valid.
func LookupSCIMToken(ctx context.Context, db identity.DB, secret string) (SCIMToken, error) {
	var t SCIMToken
	if !strings.HasPrefix(secret, SCIMTokenPrefix) {
		return t, ErrUnauthenticated
	}
	err := db.QueryRow(ctx, `
		UPDATE scim_tokens SET last_used_at = CASE WHEN last_used_at IS NULL OR last_used_at < now() - interval '1 minute' THEN now() ELSE last_used_at END
		WHERE token_hash = $1 AND revoked_at IS NULL RETURNING id, name, prefix, created_at, last_used_at, revoked_at`, hashToken(secret)).
		Scan(&t.ID, &t.Name, &t.Prefix, &t.CreatedAt, &t.LastUsedAt, &t.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrUnauthenticated
	}
	return t, err
}
