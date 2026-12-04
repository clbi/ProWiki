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
