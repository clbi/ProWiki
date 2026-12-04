package authz

import (
	"context"
	"fmt"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/identity"
)

// ItemFilter returns an SQL condition that holds for items the principal
// may see: the space is visible and neither the item's own restriction nor
// its type's restriction excludes the caller. Space admins see all items in
// their space. item and space are the table aliases of items and spaces;
// placeholders start after argOffset.
func ItemFilter(p auth.Principal, item, space string, argOffset int) (string, []any) {
	spaceCond, args := SpaceFilter(p, space, argOffset)
	if p.User.IsAdmin() {
		return spaceCond, args
	}
	u, g := fmt.Sprintf("$%d", argOffset+1), fmt.Sprintf("$%d", argOffset+2)
	match := fmt.Sprintf(`((r.principal_type = 'user' AND r.principal_id = %s) OR (r.principal_type = 'group' AND r.principal_id = ANY(%s::uuid[])))`, u, g)
	level := func(col, val string) string {
		return fmt.Sprintf(`(NOT EXISTS (SELECT 1 FROM item_restrictions r WHERE r.%s = %s) OR EXISTS (SELECT 1 FROM item_restrictions r WHERE r.%s = %s AND %s))`,
			col, val, col, val, match)
	}
	admin := fmt.Sprintf(`EXISTS (SELECT 1 FROM space_members m WHERE m.space_id = %s.space_id AND m.role = 'admin' AND (
		(m.principal_type = 'user' AND m.principal_id = %s) OR (m.principal_type = 'group' AND m.principal_id = ANY(%s::uuid[]))))`, item, u, g)
	cond := fmt.Sprintf("%s AND (%s OR (%s AND %s))", spaceCond, admin, level("item_id", item+".id"), level("type_id", item+".type_id"))
	return cond, args
}

// CanViewItem reports whether the principal may see the item.
func CanViewItem(ctx context.Context, db identity.DB, p auth.Principal, itemID string) (bool, error) {
	cond, args := ItemFilter(p, "i", "s", 1)
	var ok bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM items i JOIN spaces s ON s.id = i.space_id WHERE i.id = $1 AND `+cond+`)`,
		append([]any{itemID}, args...)...).Scan(&ok)
	return ok, err
}

// CanUseType reports whether the principal passes the item type's
// restriction, which is needed to create items of the type.
func CanUseType(ctx context.Context, db identity.DB, p auth.Principal, role Role, typeID string) (bool, error) {
	if p.User.IsAdmin() || role >= RoleAdmin {
		return true, nil
	}
	var ok bool
	err := db.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM item_restrictions r WHERE r.type_id = $1)
		OR EXISTS (SELECT 1 FROM item_restrictions r WHERE r.type_id = $1 AND
			((r.principal_type = 'user' AND r.principal_id = $2) OR (r.principal_type = 'group' AND r.principal_id = ANY($3::uuid[]))))`,
		typeID, p.User.ID, groupIDs(p)).Scan(&ok)
	return ok, err
}

// HiddenFields returns, per item type id, the custom field keys whose
// values the principal may not see or change. Space admins see every field.
func HiddenFields(ctx context.Context, db identity.DB, p auth.Principal) (map[string]map[string]bool, error) {
	out := map[string]map[string]bool{}
	if p.User.IsAdmin() {
		return out, nil
	}
	rows, err := db.Query(ctx, `
		SELECT f.item_type_id, f.key FROM field_definitions f JOIN item_types t ON t.id = f.item_type_id
		WHERE cardinality(f.restricted_groups) > 0 AND NOT (f.restricted_groups && $2::uuid[])
		AND NOT EXISTS (SELECT 1 FROM space_members m WHERE m.space_id = t.space_id AND m.role = 'admin' AND (
			(m.principal_type = 'user' AND m.principal_id = $1) OR (m.principal_type = 'group' AND m.principal_id = ANY($2::uuid[]))))`,
		p.User.ID, groupIDs(p))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var typeID, key string
		if err := rows.Scan(&typeID, &key); err != nil {
			return nil, err
		}
		if out[typeID] == nil {
			out[typeID] = map[string]bool{}
		}
		out[typeID][key] = true
	}
	return out, rows.Err()
}

// VisibleItems returns which of the item ids the principal may see.
func VisibleItems(ctx context.Context, db identity.DB, p auth.Principal, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	cond, args := ItemFilter(p, "i", "s", 1)
	rows, err := db.Query(ctx, `SELECT i.id FROM items i JOIN spaces s ON s.id = i.space_id
		WHERE i.id = ANY($1::uuid[]) AND i.deleted_at IS NULL AND `+cond, append([]any{ids}, args...)...)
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
