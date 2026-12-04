package identity

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
)

// Group is a set of users that can be granted access.
type Group struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Mapping links an IdP group to a ProWiki group.
type Mapping struct {
	Provider      string `json:"provider"`
	ExternalGroup string `json:"externalGroup"`
	GroupID       string `json:"groupId"`
}

// ListGroups returns all groups ordered by name.
func ListGroups(ctx context.Context, db DB) ([]Group, error) {
	rows, err := db.Query(ctx, `SELECT id, name, description, created_at FROM groups ORDER BY lower(name)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Group])
}

// CreateGroup creates a group. Call it in a transaction with an actor in ctx.
func CreateGroup(ctx context.Context, db DB, name, description string) (Group, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 {
		return Group{}, fmt.Errorf("%w: group name must be 1 to 200 characters", ErrInvalid)
	}
	var g Group
	err := db.QueryRow(ctx, `INSERT INTO groups (name, description) VALUES ($1, $2)
		RETURNING id, name, description, created_at`, name, description).Scan(&g.ID, &g.Name, &g.Description, &g.CreatedAt)
	if isUniqueViolation(err) {
		return Group{}, ErrConflict
	}
	if err != nil {
		return Group{}, fmt.Errorf("create group: %w", err)
	}
	return g, audit.Record(ctx, db, audit.Entry{Action: "group.create", ObjectType: "group", ObjectID: g.ID, After: g})
}

// ListMappings returns all IdP group mappings.
func ListMappings(ctx context.Context, db DB) ([]Mapping, error) {
	rows, err := db.Query(ctx, `SELECT provider, external_group, group_id FROM group_mappings ORDER BY provider, external_group`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Mapping])
}

// CreateMapping adds an IdP group mapping. Members get the group at their next login.
func CreateMapping(ctx context.Context, db DB, m Mapping) error {
	if m.Provider == "" || m.ExternalGroup == "" || m.GroupID == "" {
		return fmt.Errorf("%w: provider, externalGroup and groupId are required", ErrInvalid)
	}
	_, err := db.Exec(ctx, `INSERT INTO group_mappings (provider, external_group, group_id) VALUES ($1, $2, $3)`,
		m.Provider, m.ExternalGroup, m.GroupID)
	if isUniqueViolation(err) {
		return ErrConflict
	}
	if err != nil {
		return fmt.Errorf("create mapping: %w", err)
	}
	return audit.Record(ctx, db, audit.Entry{Action: "group_mapping.create", ObjectType: "group", ObjectID: m.GroupID, After: m})
}

// DeleteMapping removes an IdP group mapping.
func DeleteMapping(ctx context.Context, db DB, m Mapping) error {
	tag, err := db.Exec(ctx, `DELETE FROM group_mappings WHERE provider = $1 AND external_group = $2 AND group_id = $3`,
		m.Provider, m.ExternalGroup, m.GroupID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return audit.Record(ctx, db, audit.Entry{Action: "group_mapping.delete", ObjectType: "group", ObjectID: m.GroupID, Before: m})
}

// GroupMember is a user in a group. Source is local (managed in ProWiki) or
// idp (synced from the identity provider at sign-in).
type GroupMember struct {
	UserID      string `json:"userId"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Source      string `json:"source"`
}

// GroupMembers lists a group's members.
func GroupMembers(ctx context.Context, db DB, groupID string) ([]GroupMember, error) {
	rows, err := db.Query(ctx, `SELECT u.id, u.display_name, u.email, string_agg(m.source, ',' ORDER BY m.source)
		FROM group_members m JOIN users u ON u.id = m.user_id WHERE m.group_id = $1
		GROUP BY u.id ORDER BY lower(u.display_name)`, groupID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[GroupMember])
}

// AddGroupMember adds a user to a group as a local member.
func AddGroupMember(ctx context.Context, db DB, groupID, userID string) error {
	tag, err := db.Exec(ctx, `INSERT INTO group_members (group_id, user_id, source)
		SELECT g.id, u.id, 'local' FROM groups g, users u WHERE g.id::text = $1 AND u.id::text = $2
		ON CONFLICT DO NOTHING`, groupID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM group_members WHERE group_id::text = $1 AND user_id::text = $2 AND source = 'local')`,
			groupID, userID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		return nil
	}
	return audit.Record(ctx, db, audit.Entry{Action: "group.member_add", ObjectType: "group", ObjectID: groupID,
		After: map[string]string{"userId": userID}})
}

// RemoveGroupMember removes a user's local membership. Memberships from the
// identity provider come back at the next sign-in.
func RemoveGroupMember(ctx context.Context, db DB, groupID, userID string) error {
	tag, err := db.Exec(ctx, `DELETE FROM group_members WHERE group_id::text = $1 AND user_id::text = $2 AND source = 'local'`, groupID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return audit.Record(ctx, db, audit.Entry{Action: "group.member_remove", ObjectType: "group", ObjectID: groupID,
		Before: map[string]string{"userId": userID}})
}
