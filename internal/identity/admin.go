package identity

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/clbi/prowiki/internal/audit"
)

// NewUser is the input for CreateUser.
type NewUser struct {
	Email       string
	DisplayName string
	GlobalRole  string
}

// CreateUser adds a user without an identity provider login, for local
// accounts. Call it in a transaction with an actor in ctx.
func CreateUser(ctx context.Context, db DB, n NewUser) (User, error) {
	email := strings.TrimSpace(n.Email)
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || addr.Name != "" {
		return User{}, fmt.Errorf("%w: enter a valid email address", ErrInvalid)
	}
	name := strings.TrimSpace(n.DisplayName)
	if name == "" {
		name = email
	}
	if len(name) > 200 {
		return User{}, fmt.Errorf("%w: the name is too long", ErrInvalid)
	}
	role := n.GlobalRole
	if role == "" {
		role = RoleMember
	}
	if !ValidRole(role) {
		return User{}, fmt.Errorf("%w: unknown role %q", ErrInvalid, role)
	}
	u, err := scanUser(db.QueryRow(ctx, `INSERT INTO users (email, display_name, global_role) VALUES ($1, $2, $3) RETURNING `+userColumns,
		email, name, role))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return User{}, fmt.Errorf("%w: a user with this email already exists", ErrConflict)
	}
	if err != nil {
		return User{}, fmt.Errorf("identity: create user: %w", err)
	}
	if err := audit.Record(ctx, db, audit.Entry{Action: "user.create", ObjectType: "user", ObjectID: u.ID, After: u,
		Metadata: map[string]any{"provider": "local"}}); err != nil {
		return User{}, err
	}
	return u, nil
}

// AdminUser is a user as shown on the admin users page.
type AdminUser struct {
	User
	HasPassword bool     `json:"hasPassword"`
	Providers   []string `json:"providers"`
}

// ListUsers returns all users matching q (name or email), active and
// disabled, for administrators.
func ListUsers(ctx context.Context, db DB, q string, limit int) ([]AdminUser, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	pattern := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.TrimSpace(q)) + "%"
	rows, err := db.Query(ctx, `
		SELECT `+prefixed("u.", userColumns)+`, u.password_hash IS NOT NULL,
			COALESCE((SELECT array_agg(DISTINCT i.provider ORDER BY i.provider) FROM user_identities i WHERE i.user_id = u.id), '{}')
		FROM users u
		WHERE u.display_name ILIKE $1 OR u.email ILIKE $1
		ORDER BY u.status, lower(u.display_name) LIMIT $2`, pattern, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AdminUser, error) {
		var a AdminUser
		err := r.Scan(&a.ID, &a.Email, &a.DisplayName, &a.GlobalRole, &a.Status, &a.CreatedAt, &a.LastLoginAt, &a.HasPassword, &a.Providers)
		return a, err
	})
}

// UserPatch changes a user's profile, role or status. Nil fields are kept.
type UserPatch struct {
	DisplayName *string
	GlobalRole  *string
	Status      *string
}

// UpdateUser applies an admin's change to a user. Disabling a user ends
// their sessions. Call it in a transaction with an actor in ctx.
func UpdateUser(ctx context.Context, db DB, id string, p UserPatch) (User, error) {
	before, err := GetUser(ctx, db, id)
	if err != nil {
		return User{}, err
	}
	after := before
	if p.DisplayName != nil {
		after.DisplayName = strings.TrimSpace(*p.DisplayName)
		if after.DisplayName == "" || len(after.DisplayName) > 200 {
			return User{}, fmt.Errorf("%w: the name must be 1 to 200 characters", ErrInvalid)
		}
	}
	if p.GlobalRole != nil {
		if !ValidRole(*p.GlobalRole) {
			return User{}, fmt.Errorf("%w: unknown role %q", ErrInvalid, *p.GlobalRole)
		}
		after.GlobalRole = *p.GlobalRole
	}
	if p.Status != nil {
		if *p.Status != "active" && *p.Status != "disabled" {
			return User{}, fmt.Errorf("%w: status must be active or disabled", ErrInvalid)
		}
		after.Status = *p.Status
	}
	if after == before {
		return before, nil
	}
	if before.GlobalRole == RoleSuperadmin && before.Status == "active" && (after.GlobalRole != RoleSuperadmin || after.Status != "active") {
		var others int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM users WHERE global_role = 'superadmin' AND status = 'active' AND id <> $1`, id).Scan(&others); err != nil {
			return User{}, err
		}
		if others == 0 {
			return User{}, fmt.Errorf("%w: ProWiki needs at least one active superadmin", ErrInvalid)
		}
	}
	after, err = scanUser(db.QueryRow(ctx, `
		UPDATE users SET display_name = $2, global_role = $3, status = $4, updated_at = now()
		WHERE id = $1 RETURNING `+userColumns, id, after.DisplayName, after.GlobalRole, after.Status))
	if err != nil {
		return User{}, err
	}
	if after.Status == "disabled" && before.Status != "disabled" {
		if _, err := db.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, id); err != nil {
			return User{}, err
		}
	}
	action := "user.update"
	if a := StatusAction(before.Status == "active", after.Status == "active"); a != "" {
		action = a
	} else if before.GlobalRole != after.GlobalRole {
		action = "user.role_change"
	}
	return after, audit.Record(ctx, db, audit.Entry{Action: action, ObjectType: "user", ObjectID: id, Before: before, After: after})
}

// StatusAction names the audit action for a change of a user's active
// state: "user.disable", "user.enable", or "" when it did not change.
// Every path that disables or enables users uses it, so deprovisioning
// reaches the security log under the same name.
func StatusAction(wasActive, isActive bool) string {
	switch {
	case wasActive && !isActive:
		return "user.disable"
	case !wasActive && isActive:
		return "user.enable"
	}
	return ""
}
