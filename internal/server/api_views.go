package server

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/views"
)

func (a *api) viewRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/spaces/{key}/views", a.handleListViews)
	mux.HandleFunc("POST /api/v1/spaces/{key}/views", a.handleCreateView)
	mux.HandleFunc("PUT /api/v1/spaces/{key}/views/{id}", a.handleUpdateView)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/views/{id}", a.handleDeleteView)
	mux.HandleFunc("POST /api/v1/spaces/{key}/items/bulk", a.handleBulkItems)
}

func (a *api) handleListViews(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	list, err := views.List(r.Context(), a.pool, s.ID, p.User.ID, r.URL.Query().Get("kind"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"views": nonNil(list)})
}

func (a *api) handleCreateView(w http.ResponseWriter, r *http.Request) {
	p, s, role, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	var in views.Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	if in.Shared && !role.Allows(authz.EditContent) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "only space editors can share views")
		return
	}
	var v views.View
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		v, err = views.Create(r.Context(), tx, s.ID, p.User.ID, in)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, v)
}

// loadView returns a view in the space that the caller may change.
func (a *api) loadView(w http.ResponseWriter, r *http.Request) (views.View, authz.Role, bool) {
	p, s, role, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return views.View{}, role, false
	}
	v, err := views.Get(r.Context(), a.pool, r.PathValue("id"), p.User.ID)
	if err == nil && v.SpaceID != s.ID {
		err = identity.ErrNotFound
	}
	if err != nil {
		a.fail(w, r, err)
		return v, role, false
	}
	if !views.CanManage(v, p.User.ID, role.Allows(authz.AdminSpace)) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "only the owner or a space admin can change this view")
		return v, role, false
	}
	return v, role, true
}

func (a *api) handleUpdateView(w http.ResponseWriter, r *http.Request) {
	v, role, ok := a.loadView(w, r)
	if !ok {
		return
	}
	var in views.Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	if in.Shared && !v.Shared && !role.Allows(authz.EditContent) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "only space editors can share views")
		return
	}
	var out views.View
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		out, err = views.Update(r.Context(), tx, v, in)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (a *api) handleDeleteView(w http.ResponseWriter, r *http.Request) {
	v, _, ok := a.loadView(w, r)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error { return views.Delete(r.Context(), tx, v) }); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

const maxBulkItems = 200

// handleBulkItems changes many items in one transaction: all changes are
// applied or none. Each item gets its own history entry and audit record.
func (a *api) handleBulkItems(w http.ResponseWriter, r *http.Request) {
	p, s, role, ok := a.loadSpace(w, r, authz.EditContent)
	if !ok {
		return
	}
	var body struct {
		Keys         []string    `json:"keys"`
		Patch        items.Patch `json:"patch"`
		Status       string      `json:"status"`
		LabelsAdd    []string    `json:"labelsAdd"`
		LabelsRemove []string    `json:"labelsRemove"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if len(body.Keys) == 0 || len(body.Keys) > maxBulkItems {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", fmt.Sprintf("select 1 to %d items", maxBulkItems))
		return
	}
	for k := range body.Patch {
		if k != "assigneeId" && k != "priority" && k != "dueDate" && k != "startDate" && k != "parent" {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "bulk edit can change assigneeId, priority, startDate, dueDate and parent")
			return
		}
	}
	if len(body.LabelsAdd) > 0 || len(body.LabelsRemove) > 0 {
		if _, ok := body.Patch["labels"]; ok {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "use labelsAdd and labelsRemove")
			return
		}
	}
	updated := 0
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		for _, key := range body.Keys {
			it, err := items.GetByKey(r.Context(), tx, key)
			if err == nil && it.SpaceID == s.ID {
				var visible bool
				if visible, err = authz.CanViewItem(r.Context(), tx, p, it.ID); err == nil && !visible {
					err = identity.ErrNotFound
				}
			}
			if err != nil || it.SpaceID != s.ID {
				return fmt.Errorf("%w: item %s is not in this space", identity.ErrInvalid, key)
			}
			patch := items.Patch{}
			for k, v := range body.Patch {
				patch[k] = v
			}
			if len(body.LabelsAdd) > 0 || len(body.LabelsRemove) > 0 {
				raw, _ := json.Marshal(editLabels(it.Labels, body.LabelsAdd, body.LabelsRemove))
				patch["labels"] = raw
			}
			if len(patch) > 0 {
				if _, err := items.Update(r.Context(), tx, it.ID, patch); err != nil {
					return fmt.Errorf("%s: %w", key, err)
				}
			}
			if body.Status != "" {
				if _, err := items.Move(r.Context(), tx, it.ID, body.Status, role); err != nil {
					return fmt.Errorf("%s: %w", key, err)
				}
			}
			updated++
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]int{"updated": updated})
}

func editLabels(labels, add, remove []string) []string {
	drop := map[string]bool{}
	for _, l := range remove {
		drop[l] = true
	}
	out := []string{}
	seen := map[string]bool{}
	for _, l := range append(append([]string{}, labels...), add...) {
		if !drop[l] && !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out
}
