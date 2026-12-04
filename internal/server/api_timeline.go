package server

import (
	"net/http"

	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/jackc/pgx/v5"
)

const timelineLimit = 500

func (a *api) timelineRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/timeline", a.handleTimeline)
	mux.HandleFunc("GET /api/v1/spaces/{key}/timeline", a.handleTimeline)
}

type timelineLink struct {
	ID   string `json:"id"`
	From string `json:"from"`
	To   string `json:"to"`
}

// handleTimeline returns the items a query matches with what the timeline
// needs besides them: blocks links between them, which types are
// milestones and which spaces the caller can reschedule in (G-10).
func (a *api) handleTimeline(w http.ResponseWriter, r *http.Request) {
	p, list, truncated, ok := a.queryItems(w, r, "", timelineLimit)
	if !ok {
		return
	}
	ids := make([]string, 0, len(list))
	typeIDs := map[string]bool{}
	spaceIDs := map[string]bool{}
	for _, it := range list {
		ids = append(ids, it.ID)
		typeIDs[it.TypeID] = true
		spaceIDs[it.SpaceID] = true
	}
	ctx := r.Context()
	rows, err := a.pool.Query(ctx, `SELECT id, source_id, target_id FROM item_links
		WHERE type = 'blocks' AND source_id = ANY($1) AND target_id = ANY($1) ORDER BY created_at`, ids)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	links, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (timelineLink, error) {
		var l timelineLink
		return l, r.Scan(&l.ID, &l.From, &l.To)
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var milestones []string
	if err := a.pool.QueryRow(ctx, `SELECT coalesce(array_agg(id::text), '{}') FROM item_types WHERE is_milestone AND id = ANY($1)`,
		keys(typeIDs)).Scan(&milestones); err != nil {
		a.fail(w, r, err)
		return
	}
	editable := []string{}
	for id := range spaceIDs {
		role, err := authz.SpaceRole(ctx, a.pool, p, id)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if role.Allows(authz.EditContent) {
			editable = append(editable, id)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"items": nonNil(list), "truncated": truncated, "links": nonNil(links), "milestoneTypes": milestones, "editableSpaces": editable,
	})
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
