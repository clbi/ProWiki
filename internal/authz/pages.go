package authz

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/identity"
)

// PageAccess is what a principal may do with one page.
//
// Rules (ADR 0004): the space role sets the ceiling (viewer to read, editor
// to write). View and edit restrictions on the page or any ancestor narrow
// it further: where a page in the chain has restrictions of a kind, the
// principal must be listed (directly or through a group) on that page.
// Global admins and space admins are not limited by restrictions, so
// content can never become unreachable.
type PageAccess struct {
	SpaceID   string
	SpaceRole Role
	CanView   bool
	CanEdit   bool
	// Restricted is true when the page or an ancestor has any restriction.
	Restricted bool
}

// BlockedSQL returns a SQL condition that is true when the page given by
// pageCol has restrictions of kind ('view' or 'edit') that do not include
// the principal whose user id and group ids are the SQL parameters userArg
// and groupsArg (e.g. "$2", "$3").
func BlockedSQL(pageCol, kind, userArg, groupsArg string) string {
	return fmt.Sprintf(`(EXISTS (SELECT 1 FROM page_restrictions r WHERE r.page_id = %[1]s AND r.kind = '%[2]s')
		AND NOT EXISTS (SELECT 1 FROM page_restrictions r WHERE r.page_id = %[1]s AND r.kind = '%[2]s' AND (
			(r.principal_type = 'user' AND r.principal_id = %[3]s::uuid) OR
			(r.principal_type = 'group' AND r.principal_id = ANY(%[4]s::uuid[])))))`, pageCol, kind, userArg, groupsArg)
}

// PageAccessFor computes the principal's access to a page. It returns
// identity.ErrNotFound if the page does not exist or is deleted.
func PageAccessFor(ctx context.Context, db identity.DB, p auth.Principal, pageID string) (PageAccess, error) {
	var a PageAccess
	var viewBlocked, editBlocked bool
	err := db.QueryRow(ctx, `
		WITH RECURSIVE chain AS (
			SELECT id, parent_id, space_id FROM pages WHERE id = $1 AND deleted_at IS NULL
			UNION ALL
			SELECT p.id, p.parent_id, p.space_id FROM pages p JOIN chain c ON p.id = c.parent_id
		)
		SELECT (SELECT space_id FROM chain WHERE id = $1),
			EXISTS (SELECT 1 FROM chain c WHERE `+BlockedSQL("c.id", "view", "$2", "$3")+`),
			EXISTS (SELECT 1 FROM chain c WHERE `+BlockedSQL("c.id", "edit", "$2", "$3")+`),
			EXISTS (SELECT 1 FROM page_restrictions r JOIN chain c ON r.page_id = c.id)
		WHERE EXISTS (SELECT 1 FROM chain WHERE id = $1)`,
		pageID, p.User.ID, groupIDs(p)).Scan(&a.SpaceID, &viewBlocked, &editBlocked, &a.Restricted)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, identity.ErrNotFound
	}
	if err != nil {
		return a, err
	}
	if a.SpaceRole, err = SpaceRole(ctx, db, p, a.SpaceID); err != nil {
		return a, err
	}
	bypass := a.SpaceRole == RoleAdmin
	a.CanView = a.SpaceRole.Allows(ViewSpace) && (bypass || !viewBlocked)
	a.CanEdit = a.CanView && a.SpaceRole.Allows(EditContent) && (bypass || !editBlocked)
	return a, nil
}
