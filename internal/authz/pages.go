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
	// Archived is true when the page's space is archived and so read-only.
	Archived bool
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
	member, archived, err := MemberRole(ctx, db, p, a.SpaceID)
	if err != nil {
		return a, err
	}
	a.SpaceRole, a.Archived = member, archived
	if archived && member > RoleViewer {
		a.SpaceRole = RoleViewer // archived spaces are read-only
	}
	bypass := member == RoleAdmin
	a.CanView = a.SpaceRole.Allows(ViewSpace) && (bypass || !viewBlocked)
	a.CanEdit = a.CanView && a.SpaceRole.Allows(EditContent) && (bypass || !editBlocked)
	return a, nil
}

// VisiblePages returns which of the given pages the principal may view:
// pages in spaces they are a member of, not hidden by a view restriction on
// the page or an ancestor (space and global admins bypass restrictions).
// Used to filter lists such as search results.
func VisiblePages(ctx context.Context, db identity.DB, p auth.Principal, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.Query(ctx, `
		WITH RECURSIVE chain AS (
			SELECT id AS hit, id, parent_id FROM pages WHERE id = ANY($1::uuid[]) AND deleted_at IS NULL
			UNION ALL
			SELECT c.hit, p.id, p.parent_id FROM pages p JOIN chain c ON p.id = c.parent_id
		)
		SELECT h.id FROM pages h
		WHERE h.id = ANY($1::uuid[]) AND h.deleted_at IS NULL
		AND (NOT $5 OR EXISTS (SELECT 1 FROM spaces s WHERE s.id = h.space_id AND s.ai_enabled))
		AND ($4 OR EXISTS (SELECT 1 FROM space_members m WHERE m.space_id = h.space_id AND (
			(m.principal_type = 'user' AND m.principal_id = $2) OR (m.principal_type = 'group' AND m.principal_id = ANY($3::uuid[])))))
		AND ($4 OR NOT `+DeniedSQL("h.space_id", "$3")+`)
		AND ($4 OR NOT EXISTS (SELECT 1 FROM chain c WHERE c.hit = h.id AND `+BlockedSQL("c.id", "view", "$2", "$3")+`)
			OR EXISTS (SELECT 1 FROM space_members m WHERE m.space_id = h.space_id AND m.role = 'admin' AND (
				(m.principal_type = 'user' AND m.principal_id = $2) OR (m.principal_type = 'group' AND m.principal_id = ANY($3::uuid[])))))`,
		ids, p.User.ID, groupIDs(p), p.User.IsAdmin(), p.AI)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// PageViewers returns which of the given users may view the page, in order.
// Disabled users are left out. Used to notify only people who can read it.
func PageViewers(ctx context.Context, db identity.DB, pageID string, userIDs []string) ([]string, error) {
	var out []string
	for _, id := range userIDs {
		u, err := identity.GetUser(ctx, db, id)
		if errors.Is(err, identity.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if u.Status != "active" {
			continue
		}
		groups, err := identity.GroupIDs(ctx, db, id)
		if err != nil {
			return nil, err
		}
		acc, err := PageAccessFor(ctx, db, auth.Principal{User: u, GroupIDs: groups}, pageID)
		if err != nil {
			return nil, err
		}
		if acc.CanView {
			out = append(out, id)
		}
	}
	return out, nil
}
