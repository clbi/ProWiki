// Package spaces manages spaces and their members (spec 4.2).
//
// Access (As) opens a space on someone's behalf and owns the rules for
// viewing, changing, archiving and deleting it. The other functions here do
// not check permissions; callers open the space through Access first.
package spaces

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
)

// Space is a container for pages and items.
type Space struct {
	ID          string     `json:"id"`
	Key         string     `json:"key"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Type        string     `json:"type"`
	CreatedBy   *string    `json:"createdBy,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	ArchivedAt  *time.Time `json:"archivedAt,omitempty"`
	// AIEnabled is false for spaces whose content AI must not see, through
	// the in-app assistant or MCP.
	AIEnabled bool `json:"aiEnabled"`
}

// Member is a role grant to a user or group, with a display name.
type Member struct {
	PrincipalType string     `json:"principalType"`
	PrincipalID   string     `json:"principalId"`
	Name          string     `json:"name"`
	Email         string     `json:"email,omitempty"`
	Role          authz.Role `json:"role"`
}

var keyPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)

const columns = `id, key, name, description, type, created_by, created_at, updated_at, archived_at, ai_enabled`

func scan(row pgx.Row) (Space, error) {
	var s Space
	err := row.Scan(&s.ID, &s.Key, &s.Name, &s.Description, &s.Type, &s.CreatedBy, &s.CreatedAt, &s.UpdatedAt, &s.ArchivedAt, &s.AIEnabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, identity.ErrNotFound
	}
	return s, err
}

// New holds the fields for Create.
type New struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Type        string `json:"type"`
}

func (n *New) validate() error {
	n.Key = strings.ToUpper(strings.TrimSpace(n.Key))
	n.Name = strings.TrimSpace(n.Name)
	if !keyPattern.MatchString(n.Key) {
		return fmt.Errorf("%w: key must be 2 to 10 letters or digits and start with a letter", identity.ErrInvalid)
	}
	if n.Name == "" || len(n.Name) > 200 {
		return fmt.Errorf("%w: name must be 1 to 200 characters", identity.ErrInvalid)
	}
	if n.Type == "" {
		n.Type = "general"
	}
	return nil
}

// Create creates an empty space and makes creatorID its admin. Use
// spacetypes.Create for a space with the content its type starts with.
func Create(ctx context.Context, db identity.DB, creatorID string, n New) (Space, error) {
	if err := n.validate(); err != nil {
		return Space{}, err
	}
	s, err := scan(db.QueryRow(ctx, `
		INSERT INTO spaces (key, name, description, type, created_by) VALUES ($1, $2, $3, $4, $5)
		RETURNING `+columns, n.Key, n.Name, n.Description, n.Type, creatorID))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return Space{}, identity.ErrConflict
	}
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "spaces_type_check" {
		return Space{}, fmt.Errorf("%w: unknown space type %q", identity.ErrInvalid, n.Type)
	}
	if err != nil {
		return Space{}, fmt.Errorf("create space: %w", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO space_members (space_id, principal_type, principal_id, role) VALUES ($1, 'user', $2, 'admin')`,
		s.ID, creatorID); err != nil {
		return Space{}, fmt.Errorf("add creator as admin: %w", err)
	}
	return s, audit.Record(ctx, db, audit.Entry{Action: "space.create", ObjectType: "space", ObjectID: s.ID, SpaceID: &s.ID, After: s})
}

// GetByKey returns a space by key.
func GetByKey(ctx context.Context, db identity.DB, key string) (Space, error) {
	return scan(db.QueryRow(ctx, `SELECT `+columns+` FROM spaces WHERE key = $1`, strings.ToUpper(key)))
}

// List returns spaces matching the SQL filter from authz.SpaceFilter, by name.
func List(ctx context.Context, db identity.DB, filter string, args []any) ([]Space, error) {
	rows, err := db.Query(ctx, `SELECT `+prefixed(columns)+` FROM spaces s
		WHERE s.archived_at IS NULL AND `+filter+` ORDER BY lower(s.name)`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Space, error) { return scan(r) })
}

// Update holds the editable fields; nil means unchanged.
type Update struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	AIEnabled   *bool   `json:"aiEnabled"`
}

// Apply updates a space.
func Apply(ctx context.Context, db identity.DB, before Space, u Update) (Space, error) {
	name, desc, aiOn := before.Name, before.Description, before.AIEnabled
	if u.Name != nil {
		name = strings.TrimSpace(*u.Name)
		if name == "" || len(name) > 200 {
			return Space{}, fmt.Errorf("%w: name must be 1 to 200 characters", identity.ErrInvalid)
		}
	}
	if u.Description != nil {
		desc = *u.Description
	}
	if u.AIEnabled != nil {
		aiOn = *u.AIEnabled
	}
	after, err := scan(db.QueryRow(ctx, `UPDATE spaces SET name = $2, description = $3, ai_enabled = $4, updated_at = now()
		WHERE id = $1 RETURNING `+columns, before.ID, name, desc, aiOn))
	if err != nil {
		return Space{}, err
	}
	return after, audit.Record(ctx, db, audit.Entry{Action: "space.update", ObjectType: "space", ObjectID: after.ID,
		SpaceID: &after.ID, Before: before, After: after})
}

// Members lists the grants in a space, users first, then groups, by name.
func Members(ctx context.Context, db identity.DB, spaceID string) ([]Member, error) {
	rows, err := db.Query(ctx, `
		SELECT m.principal_type, m.principal_id, coalesce(u.display_name, g.name, '(deleted)'), coalesce(u.email, ''), m.role
		FROM space_members m
		LEFT JOIN users u ON m.principal_type = 'user' AND u.id = m.principal_id
		LEFT JOIN groups g ON m.principal_type = 'group' AND g.id = m.principal_id
		WHERE m.space_id = $1
		ORDER BY m.principal_type DESC, lower(coalesce(u.display_name, g.name))`, spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Member, error) {
		var m Member
		var role string
		if err := r.Scan(&m.PrincipalType, &m.PrincipalID, &m.Name, &m.Email, &role); err != nil {
			return m, err
		}
		m.Role, _ = authz.ParseRole(role)
		return m, nil
	})
}

// SetMember grants or changes a role for a user or group.
func SetMember(ctx context.Context, db identity.DB, spaceID, principalType, principalID string, role authz.Role) error {
	if err := checkPrincipal(ctx, db, principalType, principalID); err != nil {
		return err
	}
	if role < authz.RoleAdmin {
		if err := ensureAnotherAdmin(ctx, db, spaceID, principalType, principalID); err != nil {
			return err
		}
	}
	var before *string
	err := db.QueryRow(ctx, `
		WITH old AS (SELECT role FROM space_members WHERE space_id = $1 AND principal_type = $2 AND principal_id = $3)
		INSERT INTO space_members (space_id, principal_type, principal_id, role) VALUES ($1, $2, $3, $4)
		ON CONFLICT (space_id, principal_type, principal_id) DO UPDATE SET role = EXCLUDED.role
		RETURNING (SELECT role FROM old)`, spaceID, principalType, principalID, role.String()).Scan(&before)
	if err != nil {
		return fmt.Errorf("set member: %w", err)
	}
	return audit.Record(ctx, db, audit.Entry{Action: "space.member_set", ObjectType: "space", ObjectID: spaceID, SpaceID: &spaceID,
		Before: rolePtr(before), After: map[string]string{"principalType": principalType, "principalId": principalID, "role": role.String()}})
}

// RemoveMember removes a grant. The last admin cannot be removed.
func RemoveMember(ctx context.Context, db identity.DB, spaceID, principalType, principalID string) error {
	if err := ensureAnotherAdmin(ctx, db, spaceID, principalType, principalID); err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `DELETE FROM space_members WHERE space_id = $1 AND principal_type = $2 AND principal_id = $3`,
		spaceID, principalType, principalID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return identity.ErrNotFound
	}
	return audit.Record(ctx, db, audit.Entry{Action: "space.member_remove", ObjectType: "space", ObjectID: spaceID, SpaceID: &spaceID,
		Before: map[string]string{"principalType": principalType, "principalId": principalID}})
}

// ErrLastAdmin is returned when a change would leave a space without an admin.
var ErrLastAdmin = fmt.Errorf("%w: a space must keep at least one admin", identity.ErrInvalid)

// ensureAnotherAdmin fails if the given principal is the only admin grant.
// It locks the space's grants to serialize concurrent changes.
func ensureAnotherAdmin(ctx context.Context, db identity.DB, spaceID, principalType, principalID string) error {
	var others int
	err := db.QueryRow(ctx, `
		SELECT count(*) FROM (
			SELECT 1 FROM space_members WHERE space_id = $1 AND role = 'admin'
			AND NOT (principal_type = $2 AND principal_id = $3) FOR UPDATE) x`,
		spaceID, principalType, principalID).Scan(&others)
	if err != nil {
		return err
	}
	var isAdmin bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM space_members WHERE space_id = $1 AND principal_type = $2
		AND principal_id = $3 AND role = 'admin')`, spaceID, principalType, principalID).Scan(&isAdmin); err != nil {
		return err
	}
	if isAdmin && others == 0 {
		return ErrLastAdmin
	}
	return nil
}

func checkPrincipal(ctx context.Context, db identity.DB, principalType, principalID string) error {
	var table string
	switch principalType {
	case "user":
		table = "users"
	case "group":
		table = "groups"
	default:
		return fmt.Errorf("%w: principalType must be user or group", identity.ErrInvalid)
	}
	var ok bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+table+` WHERE id::text = $1)`, principalID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %s not found", identity.ErrInvalid, principalType)
	}
	return nil
}

func rolePtr(s *string) any {
	if s == nil {
		return nil
	}
	return map[string]string{"role": *s}
}

func prefixed(cols string) string {
	parts := strings.Split(cols, ", ")
	for i := range parts {
		parts[i] = "s." + parts[i]
	}
	return strings.Join(parts, ", ")
}

// ErrAlreadyArchived is returned when archiving a space that is archived.
var ErrAlreadyArchived = fmt.Errorf("%w: the space is already archived", identity.ErrInvalid)

// ErrNotArchived is returned when restoring a space that is not archived.
var ErrNotArchived = fmt.Errorf("%w: the space is not archived", identity.ErrInvalid)

// ListArchived returns archived spaces matching the SQL filter from
// authz.SpaceFilter, most recently archived first.
func ListArchived(ctx context.Context, db identity.DB, filter string, args []any) ([]Space, error) {
	rows, err := db.Query(ctx, `SELECT `+prefixed(columns)+` FROM spaces s
		WHERE s.archived_at IS NOT NULL AND `+filter+` ORDER BY s.archived_at DESC, lower(s.name)`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Space, error) { return scan(r) })
}

// Archive makes a space read-only and hides it from lists and search.
func Archive(ctx context.Context, db identity.DB, before Space) (Space, error) {
	if before.ArchivedAt != nil {
		return Space{}, ErrAlreadyArchived
	}
	after, err := scan(db.QueryRow(ctx, `UPDATE spaces SET archived_at = now(), updated_at = now()
		WHERE id = $1 AND archived_at IS NULL RETURNING `+columns, before.ID))
	if errors.Is(err, identity.ErrNotFound) {
		return Space{}, ErrAlreadyArchived // archived concurrently
	}
	if err != nil {
		return Space{}, err
	}
	return after, audit.Record(ctx, db, audit.Entry{Action: "space.archive", ObjectType: "space", ObjectID: after.ID,
		SpaceID: &after.ID, Before: before, After: after})
}

// Unarchive restores an archived space.
func Unarchive(ctx context.Context, db identity.DB, before Space) (Space, error) {
	if before.ArchivedAt == nil {
		return Space{}, ErrNotArchived
	}
	after, err := scan(db.QueryRow(ctx, `UPDATE spaces SET archived_at = NULL, updated_at = now()
		WHERE id = $1 AND archived_at IS NOT NULL RETURNING `+columns, before.ID))
	if errors.Is(err, identity.ErrNotFound) {
		return Space{}, ErrNotArchived
	}
	if err != nil {
		return Space{}, err
	}
	return after, audit.Record(ctx, db, audit.Entry{Action: "space.unarchive", ObjectType: "space", ObjectID: after.ID,
		SpaceID: &after.ID, Before: before, After: after})
}

// Contents counts what a space holds, shown before it is deleted and kept
// in the audit log afterwards.
type Contents struct {
	Pages       int   `json:"pages"`
	Items       int   `json:"items"`
	Attachments int   `json:"attachments"`
	Bytes       int64 `json:"attachmentBytes"`
}

// Count returns what the space holds, including soft-deleted pages and items.
func Count(ctx context.Context, db identity.DB, spaceID string) (Contents, error) {
	var c Contents
	err := db.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM pages WHERE space_id = $1),
		(SELECT count(*) FROM items WHERE space_id = $1),
		(SELECT count(*) FROM attachments WHERE space_id = $1),
		(SELECT coalesce(sum(size), 0) FROM attachments WHERE space_id = $1)`, spaceID).Scan(&c.Pages, &c.Items, &c.Attachments, &c.Bytes)
	return c, err
}

// ErrConfirm is returned when a delete is not confirmed with the space key.
var ErrConfirm = fmt.Errorf("%w: type the space key to confirm", identity.ErrInvalid)

// Delete removes a space and everything in it: pages, items, attachments,
// workflows, automation, integrations, members and the rest, which the
// database removes through ON DELETE CASCADE. The audit log keeps its
// entries and records the deletion. confirm must equal the space key.
//
// It returns the attachments kept outside Postgres; the caller deletes
// those objects after the transaction commits.
func Delete(ctx context.Context, db identity.DB, s Space, confirm string) ([]attachments.Object, error) {
	if strings.TrimSpace(confirm) != s.Key {
		return nil, ErrConfirm
	}
	// Lock the space so nothing is added while it is removed.
	if _, err := db.Exec(ctx, `SELECT 1 FROM spaces WHERE id = $1 FOR UPDATE`, s.ID); err != nil {
		return nil, err
	}
	contents, err := Count(ctx, db, s.ID)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT id::text, storage FROM attachments WHERE space_id = $1 AND storage <> 'db'`, s.ID)
	if err != nil {
		return nil, err
	}
	stored, err := pgx.CollectRows(rows, pgx.RowToStructByPos[attachments.Object])
	if err != nil {
		return nil, err
	}
	tag, err := db.Exec(ctx, `DELETE FROM spaces WHERE id = $1`, s.ID)
	if err != nil {
		return nil, fmt.Errorf("delete space: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, identity.ErrNotFound
	}
	return stored, audit.Record(ctx, db, audit.Entry{Action: "space.delete", ObjectType: "space", ObjectID: s.ID, SpaceID: &s.ID,
		Before: s, Metadata: map[string]any{"contents": contents}})
}
