package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/identity"
)

// ErrUnauthenticated is returned when a session or token is missing, expired or revoked.
var ErrUnauthenticated = errors.New("unauthenticated")

// CreateSession starts a browser session and returns the secret cookie value.
func CreateSession(ctx context.Context, db identity.DB, userID string, ttl time.Duration, userAgent, ip string) (string, error) {
	token := randomToken(32)
	_, err := db.Exec(ctx, `
		INSERT INTO sessions (token_hash, user_id, expires_at, user_agent, ip)
		VALUES ($1, $2, now() + $3::interval, $4, $5)`,
		hashToken(token), userID, ttl.String(), truncate(userAgent, 300), truncate(ip, 64))
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	return token, nil
}

// LookupSession returns the active user for a session token and extends the
// session (sliding expiry) at most once every minute.
func LookupSession(ctx context.Context, db identity.DB, token string, ttl time.Duration) (identity.User, error) {
	if token == "" {
		return identity.User{}, ErrUnauthenticated
	}
	var userID string
	err := db.QueryRow(ctx, `
		UPDATE sessions SET
			last_seen_at = CASE WHEN last_seen_at < now() - interval '1 minute' THEN now() ELSE last_seen_at END,
			expires_at   = CASE WHEN last_seen_at < now() - interval '1 minute' THEN now() + $2::interval ELSE expires_at END
		WHERE token_hash = $1 AND expires_at > now()
		RETURNING user_id`, hashToken(token), ttl.String()).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.User{}, ErrUnauthenticated
	}
	if err != nil {
		return identity.User{}, err
	}
	return activeUser(ctx, db, userID)
}

// DeleteSession ends a session. Unknown tokens are ignored.
func DeleteSession(ctx context.Context, db identity.DB, token string) error {
	_, err := db.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, hashToken(token))
	return err
}

// DeleteExpired removes expired sessions and login states.
func DeleteExpired(ctx context.Context, db identity.DB) error {
	if _, err := db.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= now()`); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `DELETE FROM oidc_states WHERE expires_at <= now()`); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `DELETE FROM password_tokens WHERE expires_at <= now() - interval '30 days'`); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `DELETE FROM login_failures WHERE at <= now() - interval '1 day'`)
	return err
}

func activeUser(ctx context.Context, db identity.DB, userID string) (identity.User, error) {
	u, err := identity.GetUser(ctx, db, userID)
	if errors.Is(err, identity.ErrNotFound) || (err == nil && u.Status != "active") {
		return identity.User{}, ErrUnauthenticated
	}
	return u, err
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
