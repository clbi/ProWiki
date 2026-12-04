package pages

import (
	"context"
	"fmt"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

// Principal is a user or group named in a restriction.
type Principal struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// Restrictions are the users and groups a page is limited to. An empty list
// means no restriction of that kind on this page (ancestors may still restrict).
type Restrictions struct {
	View []Principal `json:"view"`
	Edit []Principal `json:"edit"`
}

// GetRestrictions returns the restrictions set directly on a page.
func GetRestrictions(ctx context.Context, db identity.DB, pageID string) (Restrictions, error) {
	rows, err := db.Query(ctx, `
		SELECT r.kind, r.principal_type, r.principal_id, coalesce(u.display_name, g.name, '(deleted)')
		FROM page_restrictions r
		LEFT JOIN users u ON r.principal_type = 'user' AND u.id = r.principal_id
		LEFT JOIN groups g ON r.principal_type = 'group' AND g.id = r.principal_id
		WHERE r.page_id = $1 ORDER BY r.principal_type DESC, 4`, pageID)
	if err != nil {
		return Restrictions{}, err
	}
	res := Restrictions{View: []Principal{}, Edit: []Principal{}}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var p Principal
		if err := rows.Scan(&kind, &p.Type, &p.ID, &p.Name); err != nil {
			return res, err
		}
		if kind == "view" {
			res.View = append(res.View, p)
		} else {
			res.Edit = append(res.Edit, p)
		}
	}
	return res, rows.Err()
}

// SetRestrictions replaces the restrictions on a page.
func SetRestrictions(ctx context.Context, db identity.DB, pageID string, r Restrictions) error {
	pg, err := Get(ctx, db, pageID)
	if err != nil {
		return err
	}
	before, err := GetRestrictions(ctx, db, pageID)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `DELETE FROM page_restrictions WHERE page_id = $1`, pageID); err != nil {
		return err
	}
	for kind, list := range map[string][]Principal{"view": r.View, "edit": r.Edit} {
		for _, p := range list {
			if err := CheckPrincipal(ctx, db, p); err != nil {
				return err
			}
			if _, err := db.Exec(ctx, `INSERT INTO page_restrictions (page_id, kind, principal_type, principal_id)
				VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, pageID, kind, p.Type, p.ID); err != nil {
				return err
			}
		}
	}
	return audit.Record(ctx, db, audit.Entry{Action: "page.restrictions_set", ObjectType: "page", ObjectID: pageID,
		SpaceID: &pg.SpaceID, Before: before, After: r})
}

// CheckPrincipal checks that a restriction names an existing user or group.
func CheckPrincipal(ctx context.Context, db identity.DB, p Principal) error {
	table := map[string]string{"user": "users", "group": "groups"}[p.Type]
	if table == "" {
		return fmt.Errorf("%w: restriction type must be user or group", identity.ErrInvalid)
	}
	var ok bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+table+` WHERE id::text = $1)`, p.ID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %s %s not found", identity.ErrInvalid, p.Type, p.ID)
	}
	return nil
}
