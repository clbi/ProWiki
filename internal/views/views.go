// Package views stores saved item list and board views.
package views

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

// Kinds of view.
const (
	KindList  = "list"
	KindBoard = "board"
)

// View is a saved query (list) or filter settings (board).
type View struct {
	ID        string          `json:"id"`
	SpaceID   string          `json:"-"`
	OwnerID   string          `json:"ownerId"`
	OwnerName string          `json:"ownerName"`
	Kind      string          `json:"kind"`
	Name      string          `json:"name"`
	Query     string          `json:"query"`
	Config    json.RawMessage `json:"config"`
	Shared    bool            `json:"shared"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

const columns = `v.id, v.space_id, v.owner_id, u.display_name, v.kind, v.name, v.query, v.config, v.shared, v.updated_at`

func scan(row pgx.Row) (View, error) {
	var v View
	err := row.Scan(&v.ID, &v.SpaceID, &v.OwnerID, &v.OwnerName, &v.Kind, &v.Name, &v.Query, &v.Config, &v.Shared, &v.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, identity.ErrNotFound
	}
	return v, err
}

// List returns the user's own views and the views shared in the space.
func List(ctx context.Context, db identity.DB, spaceID, userID, kind string) ([]View, error) {
	rows, err := db.Query(ctx, `SELECT `+columns+` FROM saved_views v JOIN users u ON u.id = v.owner_id
		WHERE v.space_id = $1 AND ($3 = '' OR v.kind = $3) AND (v.owner_id = $2 OR v.shared)
		ORDER BY v.shared, lower(v.name)`, spaceID, userID, kind)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (View, error) { return scan(r) })
}

// Get returns a view if the user may see it.
func Get(ctx context.Context, db identity.DB, id, userID string) (View, error) {
	v, err := scan(db.QueryRow(ctx, `SELECT `+columns+` FROM saved_views v JOIN users u ON u.id = v.owner_id WHERE v.id = $1`, id))
	if err != nil {
		return v, err
	}
	if !v.Shared && v.OwnerID != userID {
		return View{}, identity.ErrNotFound
	}
	return v, nil
}

// Input is a new or changed view.
type Input struct {
	Kind   string          `json:"kind"`
	Name   string          `json:"name"`
	Query  string          `json:"query"`
	Config json.RawMessage `json:"config"`
	Shared bool            `json:"shared"`
}

func (in *Input) validate() error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 100 {
		return fmt.Errorf("%w: the name must be 1 to 100 characters", identity.ErrInvalid)
	}
	if in.Kind != KindList && in.Kind != KindBoard {
		return fmt.Errorf("%w: kind must be list or board", identity.ErrInvalid)
	}
	if len(in.Query) > 2000 {
		return fmt.Errorf("%w: the query is too long", identity.ErrInvalid)
	}
	if len(in.Config) == 0 || string(in.Config) == "null" {
		in.Config = json.RawMessage(`{}`)
	}
	var obj map[string]any
	if json.Unmarshal(in.Config, &obj) != nil || len(in.Config) > 4000 {
		return fmt.Errorf("%w: config must be a small JSON object", identity.ErrInvalid)
	}
	return nil
}

// Create saves a view owned by userID. Call it with an actor in ctx.
func Create(ctx context.Context, db identity.DB, spaceID, userID string, in Input) (View, error) {
	if err := in.validate(); err != nil {
		return View{}, err
	}
	var id string
	if err := db.QueryRow(ctx, `INSERT INTO saved_views (space_id, owner_id, kind, name, query, config, shared)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`, spaceID, userID, in.Kind, in.Name, in.Query, in.Config, in.Shared).Scan(&id); err != nil {
		return View{}, err
	}
	if err := audit.Record(ctx, db, audit.Entry{Action: "view.create", ObjectType: "view", ObjectID: id, SpaceID: &spaceID,
		After: map[string]any{"name": in.Name, "kind": in.Kind, "shared": in.Shared}}); err != nil {
		return View{}, err
	}
	return Get(ctx, db, id, userID)
}

// Update changes a view. Only the owner, or a space admin for shared views,
// may change it; the caller checks that with CanManage.
func Update(ctx context.Context, db identity.DB, v View, in Input) (View, error) {
	in.Kind = v.Kind
	if err := in.validate(); err != nil {
		return View{}, err
	}
	if _, err := db.Exec(ctx, `UPDATE saved_views SET name = $2, query = $3, config = $4, shared = $5, updated_at = now() WHERE id = $1`,
		v.ID, in.Name, in.Query, in.Config, in.Shared); err != nil {
		return View{}, err
	}
	if err := audit.Record(ctx, db, audit.Entry{Action: "view.update", ObjectType: "view", ObjectID: v.ID, SpaceID: &v.SpaceID,
		Before: map[string]any{"name": v.Name, "shared": v.Shared}, After: map[string]any{"name": in.Name, "shared": in.Shared}}); err != nil {
		return View{}, err
	}
	return Get(ctx, db, v.ID, v.OwnerID)
}

// Delete removes a view.
func Delete(ctx context.Context, db identity.DB, v View) error {
	if _, err := db.Exec(ctx, `DELETE FROM saved_views WHERE id = $1`, v.ID); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "view.delete", ObjectType: "view", ObjectID: v.ID, SpaceID: &v.SpaceID,
		Before: map[string]any{"name": v.Name}})
}

// CanManage reports whether a user may change or delete a view.
func CanManage(v View, userID string, spaceAdmin bool) bool {
	return v.OwnerID == userID || (v.Shared && spaceAdmin)
}
