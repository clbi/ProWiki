package spaces

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
)

// DeniedGroup is a group that may not access a space, whatever its members
// are granted directly or through other groups. Global admins and
// superadmins are not affected.
type DeniedGroup struct {
	GroupID   string    `json:"groupId"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}

// ErrDenySelf is returned when a space admin tries to deny a group they are
// in, which would lock them out of the space they are managing.
var ErrDenySelf = fmt.Errorf("%w: you cannot deny a group you belong to", identity.ErrInvalid)

// DeniedGroups lists the groups denied the space, by name.
func DeniedGroups(ctx context.Context, db identity.DB, spaceID string) ([]DeniedGroup, error) {
	rows, err := db.Query(ctx, `
		SELECT d.group_id, g.name, d.created_at FROM space_denied_groups d JOIN groups g ON g.id = d.group_id
		WHERE d.space_id = $1 ORDER BY lower(g.name)`, spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (DeniedGroup, error) {
		var d DeniedGroup
		return d, r.Scan(&d.GroupID, &d.Name, &d.CreatedAt)
	})
}

// DenyGroup denies a group access to the space. Only space admins may; the
// deny wins over every grant. A space admin who is not a global admin cannot
// deny a group they are in. Denying a group twice does nothing.
func (o Opened) DenyGroup(ctx context.Context, db identity.DB, groupID string) error {
	if err := o.Require(authz.AdminSpace); err != nil {
		return err
	}
	if err := checkPrincipal(ctx, db, "group", groupID); err != nil {
		return err
	}
	spaceID, actor := o.ID, o.p
	if !actor.User.IsAdmin() && slices.Contains(actor.GroupIDs, groupID) {
		return ErrDenySelf
	}
	tag, err := db.Exec(ctx, `INSERT INTO space_denied_groups (space_id, group_id, created_by) VALUES ($1, $2, $3)
		ON CONFLICT DO NOTHING`, spaceID, groupID, actor.User.ID)
	if err != nil {
		return fmt.Errorf("deny group: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	return audit.Record(ctx, db, audit.Entry{Action: "space.deny_add", ObjectType: "space", ObjectID: spaceID, SpaceID: &spaceID,
		After: map[string]string{"groupId": groupID}})
}

// AllowGroup removes a group's deny, so its members' grants apply again.
// Only space admins may. A group that is not denied is not found.
func (o Opened) AllowGroup(ctx context.Context, db identity.DB, groupID string) error {
	if err := o.Require(authz.AdminSpace); err != nil {
		return err
	}
	if err := checkPrincipal(ctx, db, "group", groupID); err != nil {
		return err
	}
	spaceID := o.ID
	tag, err := db.Exec(ctx, `DELETE FROM space_denied_groups WHERE space_id = $1 AND group_id::text = $2`, spaceID, groupID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return identity.ErrNotFound
	}
	return audit.Record(ctx, db, audit.Entry{Action: "space.deny_remove", ObjectType: "space", ObjectID: spaceID, SpaceID: &spaceID,
		Before: map[string]string{"groupId": groupID}})
}
