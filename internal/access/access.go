// Package access explains who has access to what, for the administrators'
// access overview: every space's members, denied groups and restrictions,
// and one user's effective access with the grants it comes from.
//
// It only reads. The rules themselves stay in package authz; the effective
// roles and page, item and field access shown here are computed by authz,
// so the overview can never disagree with what people actually get.
package access

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
)

// Principal is a user or group named in a grant, a denial or a restriction.
type Principal struct {
	Type string `json:"type"` // user or group
	ID   string `json:"id"`
	Name string `json:"name"`
	// Email is set for users.
	Email string `json:"email,omitempty"`
	// Members is the number of users in a group.
	Members int `json:"members,omitempty"`
	// Missing is true when the user or group no longer exists. Restrictions
	// keep such rows on purpose, so a list never empties by itself.
	Missing bool `json:"missing,omitempty"`
}

// Grant is a space role given to a user or group.
type Grant struct {
	Principal
	Role string `json:"role"`
}

// Space is one space in the overview.
type Space struct {
	ID        string      `json:"id"`
	Key       string      `json:"key"`
	Name      string      `json:"name"`
	Type      string      `json:"type"`
	Archived  bool        `json:"archived"`
	AIEnabled bool        `json:"aiEnabled"`
	Grants    []Grant     `json:"grants"`
	Denied    []Principal `json:"denied"`
	// Counts of restrictions that narrow access inside the space.
	RestrictedPages  int `json:"restrictedPages"`
	RestrictedItems  int `json:"restrictedItems"`
	RestrictedTypes  int `json:"restrictedTypes"`
	RestrictedFields int `json:"restrictedFields"`
}

// principalCols selects type, id, name, email, member count and missing for
// the principal in columns ptype and pid of the row aliased x.
const principalCols = `x.principal_type, x.principal_id::text,
	COALESCE(CASE x.principal_type WHEN 'user' THEN (SELECT display_name FROM users WHERE id = x.principal_id)
		ELSE (SELECT name FROM groups WHERE id = x.principal_id) END, ''),
	CASE x.principal_type WHEN 'user' THEN COALESCE((SELECT email FROM users WHERE id = x.principal_id), '') ELSE '' END,
	CASE x.principal_type WHEN 'group' THEN (SELECT count(DISTINCT user_id) FROM group_members WHERE group_id = x.principal_id) ELSE 0 END,
	NOT CASE x.principal_type WHEN 'user' THEN EXISTS (SELECT 1 FROM users WHERE id = x.principal_id)
		ELSE EXISTS (SELECT 1 FROM groups WHERE id = x.principal_id) END`

func scanPrincipal(p *Principal, extra ...any) []any {
	return append([]any{&p.Type, &p.ID, &p.Name, &p.Email, &p.Members, &p.Missing}, extra...)
}

// Spaces lists every space, archived ones included, with who is granted
// which role, which groups are denied and how many restrictions it holds.
func Spaces(ctx context.Context, db identity.DB) ([]Space, error) {
	rows, err := db.Query(ctx, `
		SELECT s.id, s.key, s.name, s.type, s.archived_at IS NOT NULL, s.ai_enabled,
			(SELECT count(DISTINCT r.page_id) FROM page_restrictions r JOIN pages p ON p.id = r.page_id
				WHERE p.space_id = s.id AND p.deleted_at IS NULL),
			(SELECT count(DISTINCT r.item_id) FROM item_restrictions r JOIN items i ON i.id = r.item_id
				WHERE i.space_id = s.id AND i.deleted_at IS NULL),
			(SELECT count(DISTINCT r.type_id) FROM item_restrictions r JOIN item_types t ON t.id = r.type_id WHERE t.space_id = s.id),
			(SELECT count(*) FROM field_definitions f JOIN item_types t ON t.id = f.item_type_id
				WHERE t.space_id = s.id AND cardinality(f.restricted_groups) > 0)
		FROM spaces s ORDER BY s.archived_at IS NOT NULL, lower(s.name)`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Space, error) {
		var s Space
		err := r.Scan(&s.ID, &s.Key, &s.Name, &s.Type, &s.Archived, &s.AIEnabled,
			&s.RestrictedPages, &s.RestrictedItems, &s.RestrictedTypes, &s.RestrictedFields)
		s.Grants, s.Denied = []Grant{}, []Principal{}
		return s, err
	})
	if err != nil {
		return nil, err
	}
	byID := map[string]*Space{}
	for i := range out {
		byID[out[i].ID] = &out[i]
	}
	grants, err := db.Query(ctx, `SELECT x.space_id::text, x.role, `+principalCols+` FROM space_members x
		ORDER BY CASE x.role WHEN 'admin' THEN 0 WHEN 'editor' THEN 1 ELSE 2 END, x.principal_type DESC, 5`)
	if err != nil {
		return nil, err
	}
	defer grants.Close()
	for grants.Next() {
		var spaceID string
		var g Grant
		if err := grants.Scan(append([]any{&spaceID, &g.Role}, scanPrincipal(&g.Principal)...)...); err != nil {
			return nil, err
		}
		if s := byID[spaceID]; s != nil {
			s.Grants = append(s.Grants, g)
		}
	}
	if err := grants.Err(); err != nil {
		return nil, err
	}
	denied, err := db.Query(ctx, `SELECT d.space_id::text, 'group', g.id::text, g.name, '',
			(SELECT count(DISTINCT user_id) FROM group_members WHERE group_id = g.id), false
		FROM space_denied_groups d JOIN groups g ON g.id = d.group_id ORDER BY lower(g.name)`)
	if err != nil {
		return nil, err
	}
	defer denied.Close()
	for denied.Next() {
		var spaceID string
		var p Principal
		if err := denied.Scan(append([]any{&spaceID}, scanPrincipal(&p)...)...); err != nil {
			return nil, err
		}
		if s := byID[spaceID]; s != nil {
			s.Denied = append(s.Denied, p)
		}
	}
	return out, denied.Err()
}

// PageRestriction is a page with view or edit restrictions of its own.
// Restrictions also apply to the page's subpages.
type PageRestriction struct {
	PageID string      `json:"pageId"`
	Title  string      `json:"title"`
	View   []Principal `json:"view"`
	Edit   []Principal `json:"edit"`
}

// ItemRestriction is an item, or every item of a type, that only the listed
// users and groups see (besides space admins).
type ItemRestriction struct {
	ID    string `json:"id"`
	Key   string `json:"key"`
	Title string `json:"title"`
	// Items is the number of items of a restricted type.
	Items   int         `json:"items,omitempty"`
	Allowed []Principal `json:"allowed"`
}

// FieldRestriction is a custom field only some groups see.
type FieldRestriction struct {
	Type   string      `json:"type"`
	Field  string      `json:"field"`
	Groups []Principal `json:"groups"`
}

// SpaceRestrictions are the restrictions inside one space.
type SpaceRestrictions struct {
	Pages  []PageRestriction  `json:"pages"`
	Items  []ItemRestriction  `json:"items"`
	Types  []ItemRestriction  `json:"types"`
	Fields []FieldRestriction `json:"fields"`
}

// Restrictions lists the page, item, item type and field restrictions in
// the space.
func Restrictions(ctx context.Context, db identity.DB, spaceID string) (SpaceRestrictions, error) {
	out := SpaceRestrictions{Pages: []PageRestriction{}, Items: []ItemRestriction{}, Types: []ItemRestriction{}, Fields: []FieldRestriction{}}
	rows, err := db.Query(ctx, `SELECT p.id::text, p.title, x.kind, `+principalCols+`
		FROM page_restrictions x JOIN pages p ON p.id = x.page_id
		WHERE p.space_id = $1 AND p.deleted_at IS NULL ORDER BY lower(p.title), p.id, x.principal_type DESC, 6`, spaceID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, title, kind string
		var pr Principal
		if err := rows.Scan(append([]any{&id, &title, &kind}, scanPrincipal(&pr)...)...); err != nil {
			return out, err
		}
		if n := len(out.Pages); n == 0 || out.Pages[n-1].PageID != id {
			out.Pages = append(out.Pages, PageRestriction{PageID: id, Title: title, View: []Principal{}, Edit: []Principal{}})
		}
		last := &out.Pages[len(out.Pages)-1]
		if kind == "view" {
			last.View = append(last.View, pr)
		} else {
			last.Edit = append(last.Edit, pr)
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}

	add := func(list *[]ItemRestriction, sql string) error {
		rows, err := db.Query(ctx, sql, spaceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r ItemRestriction
			var pr Principal
			if err := rows.Scan(append([]any{&r.ID, &r.Key, &r.Title, &r.Items}, scanPrincipal(&pr)...)...); err != nil {
				return err
			}
			if n := len(*list); n == 0 || (*list)[n-1].ID != r.ID {
				r.Allowed = []Principal{}
				*list = append(*list, r)
			}
			last := &(*list)[len(*list)-1]
			last.Allowed = append(last.Allowed, pr)
		}
		return rows.Err()
	}
	if err := add(&out.Items, `SELECT i.id::text, s.key || '-' || i.number, i.title, 0, `+principalCols+`
		FROM item_restrictions x JOIN items i ON i.id = x.item_id JOIN spaces s ON s.id = i.space_id
		WHERE i.space_id = $1 AND i.deleted_at IS NULL ORDER BY i.number, x.principal_type DESC, 7`); err != nil {
		return out, err
	}
	if err := add(&out.Types, `SELECT t.id::text, t.key, t.name,
			(SELECT count(*)::int FROM items i WHERE i.type_id = t.id AND i.deleted_at IS NULL), `+principalCols+`
		FROM item_restrictions x JOIN item_types t ON t.id = x.type_id
		WHERE t.space_id = $1 ORDER BY t.position, t.id, x.principal_type DESC, 7`); err != nil {
		return out, err
	}

	fields, err := db.Query(ctx, `SELECT t.name, f.name, 'group', g.id::text, COALESCE(gr.name, ''), '',
			(SELECT count(DISTINCT user_id) FROM group_members WHERE group_id = g.id), gr.id IS NULL
		FROM field_definitions f JOIN item_types t ON t.id = f.item_type_id
		CROSS JOIN LATERAL unnest(f.restricted_groups) AS g(id) LEFT JOIN groups gr ON gr.id = g.id
		WHERE t.space_id = $1 ORDER BY t.position, f.position, f.id, lower(gr.name)`, spaceID)
	if err != nil {
		return out, err
	}
	defer fields.Close()
	for fields.Next() {
		var typ, field string
		var pr Principal
		if err := fields.Scan(append([]any{&typ, &field}, scanPrincipal(&pr)...)...); err != nil {
			return out, err
		}
		if n := len(out.Fields); n == 0 || out.Fields[n-1].Type != typ || out.Fields[n-1].Field != field {
			out.Fields = append(out.Fields, FieldRestriction{Type: typ, Field: field, Groups: []Principal{}})
		}
		last := &out.Fields[len(out.Fields)-1]
		last.Groups = append(last.Groups, pr)
	}
	return out, fields.Err()
}

// UserAccess is one user's effective access to every space they can reach
// or are named in.
type UserAccess struct {
	User   identity.User `json:"user"`
	Groups []Principal   `json:"groups"`
	// GlobalAdmin is true for admins and superadmins, who are admins in
	// every space and pass every restriction.
	GlobalAdmin bool        `json:"globalAdmin"`
	Spaces      []UserSpace `json:"spaces"`
}

// UserSpace is a user's access to one space.
type UserSpace struct {
	ID       string `json:"id"`
	Key      string `json:"key"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Archived bool   `json:"archived"`
	// Role is the effective role: the highest grant, none when a group of
	// theirs is denied, and at most viewer in an archived space.
	Role string `json:"role"`
	// Grants are the grants that apply to the user: to them directly or to
	// one of their groups.
	Grants []Grant `json:"grants"`
	// DeniedBy are the user's groups that are denied the space.
	DeniedBy []Principal `json:"deniedBy"`
	// BypassesRestrictions is true for space and global admins.
	BypassesRestrictions bool `json:"bypassesRestrictions"`
	// Restricted pages, items and item types in the space and whether the
	// user passes them; hidden fields are the fields they do not see.
	Pages        []UserPage `json:"pages"`
	Items        []UserItem `json:"items"`
	Types        []UserItem `json:"types"`
	HiddenFields []string   `json:"hiddenFields"`
}

// UserPage is a restricted page and what the user may do with it.
type UserPage struct {
	PageID  string `json:"pageId"`
	Title   string `json:"title"`
	CanView bool   `json:"canView"`
	CanEdit bool   `json:"canEdit"`
}

// UserItem is a restricted item or item type and whether the user sees it.
type UserItem struct {
	ID      string `json:"id"`
	Key     string `json:"key"`
	Title   string `json:"title"`
	CanView bool   `json:"canView"`
}

// ForUser explains the user's effective access. Global admins get every
// space; others the spaces they are granted (directly or through a group)
// or denied. Restrictions are worked out by authz as for a signed-in
// session of the user. It returns identity.ErrNotFound for unknown users.
func ForUser(ctx context.Context, db identity.DB, userID string) (UserAccess, error) {
	u, err := identity.GetUser(ctx, db, userID)
	if err != nil {
		return UserAccess{}, err
	}
	groupIDs, err := identity.GroupIDs(ctx, db, userID)
	if err != nil {
		return UserAccess{}, err
	}
	if groupIDs == nil {
		groupIDs = []string{}
	}
	p := auth.Principal{User: u, GroupIDs: groupIDs}
	out := UserAccess{User: u, GlobalAdmin: u.IsAdmin(), Groups: []Principal{}, Spaces: []UserSpace{}}

	rows, err := db.Query(ctx, `SELECT 'group', g.id::text, g.name, '', (SELECT count(DISTINCT user_id) FROM group_members WHERE group_id = g.id), false
		FROM groups g WHERE g.id = ANY($1::uuid[]) ORDER BY lower(g.name)`, groupIDs)
	if err != nil {
		return out, err
	}
	out.Groups, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Principal, error) {
		var pr Principal
		return pr, r.Scan(scanPrincipal(&pr)...)
	})
	if err != nil {
		return out, err
	}

	// Spaces the user is named in, or all of them for global admins.
	rows, err = db.Query(ctx, `SELECT s.id::text, s.key, s.name, s.type, s.archived_at IS NOT NULL FROM spaces s
		WHERE $3 OR EXISTS (SELECT 1 FROM space_members m WHERE m.space_id = s.id AND (
			(m.principal_type = 'user' AND m.principal_id = $1) OR (m.principal_type = 'group' AND m.principal_id = ANY($2::uuid[]))))
		OR `+authz.DeniedSQL("s.id", "$2")+`
		ORDER BY s.archived_at IS NOT NULL, lower(s.name)`, u.ID, groupIDs, u.IsAdmin())
	if err != nil {
		return out, err
	}
	spaces, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (UserSpace, error) {
		var s UserSpace
		return s, r.Scan(&s.ID, &s.Key, &s.Name, &s.Type, &s.Archived)
	})
	if err != nil {
		return out, err
	}

	hidden, err := authz.HiddenFields(ctx, db, p)
	if err != nil {
		return out, err
	}
	for _, s := range spaces {
		if err := explainSpace(ctx, db, p, &s, hidden); err != nil {
			return out, err
		}
		out.Spaces = append(out.Spaces, s)
	}
	return out, nil
}

func explainSpace(ctx context.Context, db identity.DB, p auth.Principal, s *UserSpace, hidden map[string]map[string]bool) error {
	s.Grants, s.DeniedBy, s.Pages, s.Items, s.Types, s.HiddenFields = []Grant{}, []Principal{}, []UserPage{}, []UserItem{}, []UserItem{}, []string{}
	role, err := authz.SpaceRole(ctx, db, p, s.ID)
	if err != nil {
		return err
	}
	member, _, err := authz.MemberRole(ctx, db, p, s.ID)
	if err != nil {
		return err
	}
	s.Role = role.String()
	s.BypassesRestrictions = member == authz.RoleAdmin

	rows, err := db.Query(ctx, `SELECT x.role, `+principalCols+` FROM space_members x
		WHERE x.space_id = $1 AND ((x.principal_type = 'user' AND x.principal_id = $2) OR (x.principal_type = 'group' AND x.principal_id = ANY($3::uuid[])))
		ORDER BY CASE x.role WHEN 'admin' THEN 0 WHEN 'editor' THEN 1 ELSE 2 END, x.principal_type DESC`, s.ID, p.User.ID, p.GroupIDs)
	if err != nil {
		return err
	}
	s.Grants, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Grant, error) {
		var g Grant
		return g, r.Scan(append([]any{&g.Role}, scanPrincipal(&g.Principal)...)...)
	})
	if err != nil {
		return err
	}
	rows, err = db.Query(ctx, `SELECT 'group', g.id::text, g.name, '', (SELECT count(DISTINCT user_id) FROM group_members WHERE group_id = g.id), false
		FROM space_denied_groups d JOIN groups g ON g.id = d.group_id
		WHERE d.space_id = $1 AND d.group_id = ANY($2::uuid[]) ORDER BY lower(g.name)`, s.ID, p.GroupIDs)
	if err != nil {
		return err
	}
	s.DeniedBy, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Principal, error) {
		var pr Principal
		return pr, r.Scan(scanPrincipal(&pr)...)
	})
	if err != nil {
		return err
	}
	if role == authz.RoleNone {
		return nil // nothing inside the space is reachable
	}

	// Restricted pages: those with restrictions of their own. Subpages
	// inherit them, so the list stays short and still explains access.
	rows, err = db.Query(ctx, `SELECT DISTINCT p.id::text, p.title FROM pages p JOIN page_restrictions r ON r.page_id = p.id
		WHERE p.space_id = $1 AND p.deleted_at IS NULL ORDER BY p.title, p.id::text`, s.ID)
	if err != nil {
		return err
	}
	pages, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (UserPage, error) {
		var pg UserPage
		return pg, r.Scan(&pg.PageID, &pg.Title)
	})
	if err != nil {
		return err
	}
	for i := range pages {
		acc, err := authz.PageAccessFor(ctx, db, p, pages[i].PageID)
		if errors.Is(err, identity.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		pages[i].CanView, pages[i].CanEdit = acc.CanView, acc.CanEdit
		s.Pages = append(s.Pages, pages[i])
	}

	rows, err = db.Query(ctx, `SELECT DISTINCT i.id::text, sp.key || '-' || i.number, i.title, i.number FROM items i
		JOIN item_restrictions r ON r.item_id = i.id JOIN spaces sp ON sp.id = i.space_id
		WHERE i.space_id = $1 AND i.deleted_at IS NULL ORDER BY i.number`, s.ID)
	if err != nil {
		return err
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (UserItem, error) {
		var it UserItem
		var n int64
		return it, r.Scan(&it.ID, &it.Key, &it.Title, &n)
	})
	if err != nil {
		return err
	}
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	visible, err := authz.VisibleItems(ctx, db, p, ids)
	if err != nil {
		return err
	}
	for _, it := range items {
		it.CanView = visible[it.ID]
		s.Items = append(s.Items, it)
	}

	rows, err = db.Query(ctx, `SELECT DISTINCT t.id::text, t.key, t.name, t.position FROM item_types t
		JOIN item_restrictions r ON r.type_id = t.id WHERE t.space_id = $1 ORDER BY t.position, t.id::text`, s.ID)
	if err != nil {
		return err
	}
	types, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (UserItem, error) {
		var it UserItem
		var pos int
		return it, r.Scan(&it.ID, &it.Key, &it.Title, &pos)
	})
	if err != nil {
		return err
	}
	for _, t := range types {
		t.CanView, err = authz.CanUseType(ctx, db, p, member, t.ID)
		if err != nil {
			return err
		}
		s.Types = append(s.Types, t)
	}

	if len(hidden) > 0 {
		rows, err = db.Query(ctx, `SELECT t.id::text, t.name, f.key, f.name FROM field_definitions f JOIN item_types t ON t.id = f.item_type_id
			WHERE t.space_id = $1 ORDER BY t.position, f.position`, s.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var typeID, typeName, key, name string
			if err := rows.Scan(&typeID, &typeName, &key, &name); err != nil {
				return err
			}
			if hidden[typeID][key] {
				s.HiddenFields = append(s.HiddenFields, typeName+": "+name)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return nil
}
