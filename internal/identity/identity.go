// Package identity stores users, groups and the IdP group mappings.
package identity

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/clbi/prowiki/internal/audit"
)

// Global roles.
const (
	// RoleSuperadmin is an admin who also changes system settings, such as
	// sign-in, email and AI, and who alone can grant the superadmin role.
	RoleSuperadmin = "superadmin"
	RoleAdmin      = "admin"
	RoleMember     = "member"
	RoleGuest      = "guest"
)

// ValidRole reports whether r is a global role.
func ValidRole(r string) bool {
	return r == RoleSuperadmin || r == RoleAdmin || r == RoleMember || r == RoleGuest
}

// User is a ProWiki user.
type User struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	DisplayName string     `json:"displayName"`
	GlobalRole  string     `json:"globalRole"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"createdAt"`
	LastLoginAt *time.Time `json:"lastLoginAt,omitempty"`
}

// IsAdmin reports whether the user is a global admin or superadmin.
func (u User) IsAdmin() bool { return u.GlobalRole == RoleAdmin || u.GlobalRole == RoleSuperadmin }

// IsSuperadmin reports whether the user may change system settings.
func (u User) IsSuperadmin() bool { return u.GlobalRole == RoleSuperadmin }

// DB is satisfied by pgx.Tx, *pgxpool.Pool and *pgx.Conn.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

var (
	// ErrNotFound is returned when a user or group does not exist.
	ErrNotFound = errors.New("not found")
	// ErrDisabled is returned when a disabled user tries to sign in.
	ErrDisabled = errors.New("user is disabled")
	// ErrEmailUnverified is returned when a first sign-in brings an email
	// address the identity provider has not verified.
	ErrEmailUnverified = errors.New("the identity provider has not verified the email address")
	// ErrAccountLinked is returned when a first sign-in brings the email of
	// a user who already signs in through another identity provider.
	ErrAccountLinked = errors.New("the user already signs in through another identity provider")
	// ErrConflict is returned when a unique value is already taken.
	ErrConflict = errors.New("already exists")
	// ErrInvalid wraps validation errors; the message is safe to show to users.
	ErrInvalid = errors.New("invalid input")
)

const userColumns = `id, email, display_name, global_role, status, created_at, last_login_at`

func scanUser(row pgx.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Email, &u.DisplayName, &u.GlobalRole, &u.Status, &u.CreatedAt, &u.LastLoginAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

// GetUser returns the user with the given id.
func GetUser(ctx context.Context, db DB, id string) (User, error) {
	return scanUser(db.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE id = $1`, id))
}

// Login describes a successful authentication at an identity provider.
type Login struct {
	Provider string
	Subject  string
	Email    string
	// EmailVerified is true when the identity provider vouches for Email.
	// Only a verified email links a first sign-in to an existing user,
	// creates a user, replaces the stored email or matches the bootstrap
	// admin, so a user who can set any address at their provider cannot
	// take over someone else's account.
	EmailVerified bool
	Name          string
	// Groups are the external group identifiers from the IdP token.
	Groups []string
}

// LoginOptions control how users are provisioned.
type LoginOptions struct {
	// BootstrapAdminEmail is always given the admin role.
	BootstrapAdminEmail string
	// DefaultRole is the global role for new users.
	DefaultRole string
}

// UpsertLogin finds or creates the user for a login, refreshes profile data
// and replaces the user's IdP-sourced group memberships. Call it in a
// transaction with an actor in ctx.
func UpsertLogin(ctx context.Context, db DB, l Login, opts LoginOptions) (User, error) {
	if l.Provider == "" || l.Subject == "" {
		return User{}, errors.New("identity: provider and subject are required")
	}
	if l.Email == "" {
		return User{}, errors.New("identity: the identity provider did not return an email address")
	}
	role := opts.DefaultRole
	if !ValidRole(role) {
		role = RoleMember
	}
	isBootstrap := l.EmailVerified && opts.BootstrapAdminEmail != "" && strings.EqualFold(opts.BootstrapAdminEmail, l.Email)
	name := l.Name
	if name == "" {
		name = l.Email
	}

	u, err := scanUser(db.QueryRow(ctx, `
		SELECT `+prefixed("u.", userColumns)+` FROM users u
		JOIN user_identities i ON i.user_id = u.id
		WHERE i.provider = $1 AND i.subject = $2`, l.Provider, l.Subject))
	created := false
	switch {
	case errors.Is(err, ErrNotFound):
		// First login with this identity: link to an existing user with the
		// same email, or create a new one. Both need a verified email.
		if !l.EmailVerified {
			return User{}, ErrEmailUnverified
		}
		u, err = scanUser(db.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE lower(email) = lower($1)`, l.Email))
		if errors.Is(err, ErrNotFound) {
			if isBootstrap {
				role = RoleSuperadmin
			}
			u, err = scanUser(db.QueryRow(ctx, `
				INSERT INTO users (email, display_name, global_role) VALUES ($1, $2, $3)
				RETURNING `+userColumns, l.Email, name, role))
			created = true
		} else if err == nil {
			// A user who already signs in through another provider is never
			// taken over by a new one, even with the same verified email.
			// Users made by SCIM, invites or local accounts have none yet.
			var linked bool
			if err = db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_identities WHERE user_id = $1)`, u.ID).Scan(&linked); err == nil && linked {
				return User{}, ErrAccountLinked
			}
		}
		if err != nil {
			return User{}, fmt.Errorf("identity: find or create user: %w", err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO user_identities (provider, subject, user_id) VALUES ($1, $2, $3)`,
			l.Provider, l.Subject, u.ID); err != nil {
			return User{}, fmt.Errorf("identity: link identity: %w", err)
		}
	case err != nil:
		return User{}, fmt.Errorf("identity: find user: %w", err)
	}

	if u.Status == "disabled" {
		return User{}, ErrDisabled
	}

	newRole := u.GlobalRole
	if isBootstrap {
		newRole = RoleSuperadmin
	}
	email := u.Email
	if l.EmailVerified {
		email = l.Email // keep the stored address when the new one is unverified
	}
	before := u
	u, err = scanUser(db.QueryRow(ctx, `
		UPDATE users SET email = $2, display_name = $3, global_role = $4, last_login_at = now(), updated_at = now()
		WHERE id = $1 RETURNING `+userColumns, u.ID, email, name, newRole))
	if err != nil {
		return User{}, fmt.Errorf("identity: update user: %w", err)
	}

	if err := syncIdPGroups(ctx, db, u.ID, l.Provider, l.Groups); err != nil {
		return User{}, err
	}

	actorCtx := audit.WithActor(ctx, audit.Actor{ID: &u.ID, Type: audit.ActorUser, Source: audit.SourceUI})
	switch {
	case created:
		err = audit.Record(actorCtx, db, audit.Entry{Action: "user.create", ObjectType: "user", ObjectID: u.ID,
			After: u, Metadata: map[string]any{"provider": l.Provider}})
	case before.GlobalRole != u.GlobalRole:
		err = audit.Record(actorCtx, db, audit.Entry{Action: "user.role_change", ObjectType: "user", ObjectID: u.ID,
			Before: map[string]string{"globalRole": before.GlobalRole}, After: map[string]string{"globalRole": u.GlobalRole},
			Metadata: map[string]any{"reason": "bootstrap_admin"}})
	}
	if err != nil {
		return User{}, err
	}
	return u, nil
}

func syncIdPGroups(ctx context.Context, db DB, userID, provider string, external []string) error {
	if _, err := db.Exec(ctx, `DELETE FROM group_members WHERE user_id = $1 AND source = 'idp'`, userID); err != nil {
		return fmt.Errorf("identity: clear idp groups: %w", err)
	}
	if len(external) == 0 {
		return nil
	}
	_, err := db.Exec(ctx, `
		INSERT INTO group_members (group_id, user_id, source)
		SELECT DISTINCT m.group_id, $1::uuid, 'idp' FROM group_mappings m
		WHERE m.provider = $2 AND m.external_group = ANY($3)`, userID, provider, external)
	if err != nil {
		return fmt.Errorf("identity: sync idp groups: %w", err)
	}
	return nil
}

// GroupIDs returns the ids of all groups the user belongs to.
func GroupIDs(ctx context.Context, db DB, userID string) ([]string, error) {
	rows, err := db.Query(ctx, `SELECT DISTINCT group_id FROM group_members WHERE user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func prefixed(p, cols string) string {
	parts := strings.Split(cols, ", ")
	for i := range parts {
		parts[i] = p + parts[i]
	}
	return strings.Join(parts, ", ")
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// SearchUsers returns active users whose name or email contains q, at most limit.
func SearchUsers(ctx context.Context, db DB, q string, limit int) ([]User, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	pattern := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.TrimSpace(q)) + "%"
	rows, err := db.Query(ctx, `SELECT `+userColumns+` FROM users
		WHERE status = 'active' AND (display_name ILIKE $1 OR email ILIKE $1)
		ORDER BY lower(display_name) LIMIT $2`, pattern, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (User, error) { return scanUser(r) })
}
