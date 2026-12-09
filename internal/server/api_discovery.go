package server

import (
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/spaces"
)

// Discovery (spec 5.1, backlog P-20): idea portfolio, promotion of ideas to
// delivery items, and adding discovery to an existing space.
func (a *api) discoveryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/ideas", a.handlePortfolio)
	mux.HandleFunc("POST /api/v1/items/{item}/promote", a.handlePromote)
	mux.HandleFunc("POST /api/v1/spaces/{key}/discovery", a.handleEnableDiscovery)
}

const maxPortfolio = 1000

type portfolioType struct {
	ID       string           `json:"id"`
	Key      string           `json:"key"`
	Name     string           `json:"name"`
	Color    string           `json:"color"`
	SpaceKey string           `json:"spaceKey"`
	Scoring  *items.Scoring   `json:"scoring"`
	Fields   []items.FieldDef `json:"fields"`
}

type funnelStep struct {
	Status   string `json:"status"`
	Category string `json:"category"`
	Count    int    `json:"count"`
}

// handlePortfolio lists scored items (ideas) in the spaces the caller can
// see, highest score first, with their types and a funnel by status.
// ?space=KEY limits it to one space.
func (a *api) handlePortfolio(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	caller := items.As(p)
	where, args := caller.Visible(items.Scope{SpaceKey: r.URL.Query().Get("space")})
	where += " AND t.scoring IS NOT NULL"
	ctx := r.Context()
	rows, err := a.pool.Query(ctx, items.SelectSQL(false)+" WHERE "+where+
		fmt.Sprintf(" ORDER BY i.score DESC NULLS LAST, i.created_at DESC LIMIT %d", maxPortfolio+1), args...)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (items.Item, error) { return items.ScanItem(r) })
	if err != nil {
		a.fail(w, r, err)
		return
	}
	truncated := len(list) > maxPortfolio
	if truncated {
		list = list[:maxPortfolio]
	}
	if err := caller.Redact(ctx, a.pool, list); err != nil {
		a.fail(w, r, err)
		return
	}

	// Types of the listed items, with their scoring models (for matrix axes).
	types := []portfolioType{}
	seen := map[string]bool{}
	for _, it := range list {
		if seen[it.TypeID] {
			continue
		}
		seen[it.TypeID] = true
		t, err := items.GetType(ctx, a.pool, it.SpaceID, it.TypeID)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		types = append(types, portfolioType{ID: t.ID, Key: t.Key, Name: t.Name, Color: t.Color, SpaceKey: it.SpaceKey,
			Scoring: t.Scoring, Fields: t.Fields})
	}

	rows, err = a.pool.Query(ctx, `SELECT st.name, st.category, count(*)
		FROM items i JOIN spaces s ON s.id = i.space_id JOIN item_types t ON t.id = i.type_id JOIN statuses st ON st.id = i.status_id
		WHERE `+where+` GROUP BY st.name, st.category ORDER BY min(st.position), st.name`, args...)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	funnel, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (funnelStep, error) {
		var f funnelStep
		return f, r.Scan(&f.Status, &f.Category, &f.Count)
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"items": nonNil(list), "types": types, "funnel": nonNil(funnel), "truncated": truncated,
	})
}

// handlePromote turns an idea into a delivery item (an epic by default),
// in the idea's own space or in the space named by "space".
func (a *api) handlePromote(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		Type  string `json:"type"`
		Space string `json:"space"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	ctx := r.Context()
	var created items.Item
	if err := db.WithTx(ctx, a.pool, func(tx pgx.Tx) error {
		idea, err := items.As(p).Open(ctx, tx, r.PathValue("item"))
		if err != nil {
			return err
		}
		toSpace := ""
		if body.Space != "" {
			s, err := spaces.As(p).Open(ctx, tx, body.Space)
			if err != nil {
				return err
			}
			toSpace = s.Space.ID
		}
		created, err = idea.Promote(ctx, tx, toSpace, body.Type)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, created)
}

// handleEnableDiscovery adds the Discovery workflow and Idea type to a space.
func (a *api) handleEnableDiscovery(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return items.SeedDiscovery(r.Context(), tx, s.ID)
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	t, err := items.GetType(r.Context(), a.pool, s.ID, "idea")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, t)
}
