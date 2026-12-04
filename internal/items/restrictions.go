package items

import (
	"context"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/pages"
)

// Restrictions limit who sees an item or an item type. Both an item's own
// list and its type's list must allow the caller; an empty list allows
// everyone in the space. Space admins always see everything.
type Restrictions struct {
	View []pages.Principal `json:"view"`
}

// GetItemRestrictions returns the users and groups an item is limited to.
func GetItemRestrictions(ctx context.Context, db identity.DB, itemID string) (Restrictions, error) {
	return getRestrictions(ctx, db, "item_id", itemID)
}

// GetTypeRestrictions returns the users and groups an item type is limited to.
func GetTypeRestrictions(ctx context.Context, db identity.DB, typeID string) (Restrictions, error) {
	return getRestrictions(ctx, db, "type_id", typeID)
}

func getRestrictions(ctx context.Context, db identity.DB, col, id string) (Restrictions, error) {
	rows, err := db.Query(ctx, `
		SELECT r.principal_type, r.principal_id, coalesce(u.display_name, g.name, '(deleted)')
		FROM item_restrictions r
		LEFT JOIN users u ON r.principal_type = 'user' AND u.id = r.principal_id
		LEFT JOIN groups g ON r.principal_type = 'group' AND g.id = r.principal_id
		WHERE r.`+col+` = $1 ORDER BY r.principal_type DESC, 3`, id)
	if err != nil {
		return Restrictions{}, err
	}
	defer rows.Close()
	res := Restrictions{View: []pages.Principal{}}
	for rows.Next() {
		var p pages.Principal
		if err := rows.Scan(&p.Type, &p.ID, &p.Name); err != nil {
			return res, err
		}
		res.View = append(res.View, p)
	}
	return res, rows.Err()
}

// SetItemRestrictions replaces an item's restrictions. Call it in a
// transaction with an actor in ctx.
func SetItemRestrictions(ctx context.Context, db identity.DB, it Item, r Restrictions) error {
	before, err := GetItemRestrictions(ctx, db, it.ID)
	if err != nil {
		return err
	}
	if err := setRestrictions(ctx, db, "item_id", it.ID, r); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "item.restrictions_set", ObjectType: "item", ObjectID: it.ID, SpaceID: &it.SpaceID,
		Before: before, After: r, Metadata: map[string]any{"key": it.Key}})
}

// SetTypeRestrictions replaces an item type's restrictions.
func SetTypeRestrictions(ctx context.Context, db identity.DB, t ItemType, spaceID string, r Restrictions) error {
	before, err := GetTypeRestrictions(ctx, db, t.ID)
	if err != nil {
		return err
	}
	if err := setRestrictions(ctx, db, "type_id", t.ID, r); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "item_type.restrictions_set", ObjectType: "item_type", ObjectID: t.ID, SpaceID: &spaceID,
		Before: before, After: r, Metadata: map[string]any{"key": t.Key}})
}

func setRestrictions(ctx context.Context, db identity.DB, col, id string, r Restrictions) error {
	if _, err := db.Exec(ctx, `DELETE FROM item_restrictions WHERE `+col+` = $1`, id); err != nil {
		return err
	}
	for _, p := range r.View {
		if err := pages.CheckPrincipal(ctx, db, p); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, `INSERT INTO item_restrictions (`+col+`, principal_type, principal_id) VALUES ($1, $2, $3)
			ON CONFLICT DO NOTHING`, id, p.Type, p.ID); err != nil {
			return err
		}
	}
	return nil
}
