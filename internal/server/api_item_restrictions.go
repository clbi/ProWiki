package server

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/items"
)

func (a *api) itemRestrictionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/items/{item}/restrictions", a.handleGetItemRestrictions)
	mux.HandleFunc("PUT /api/v1/items/{item}/restrictions", a.handleSetItemRestrictions)
	mux.HandleFunc("GET /api/v1/spaces/{key}/item-types/{type}/restrictions", a.handleGetTypeRestrictions)
	mux.HandleFunc("PUT /api/v1/spaces/{key}/item-types/{type}/restrictions", a.handleSetTypeRestrictions)
}

type itemRestrictionsView struct {
	items.Restrictions
	// Type lists the item type's restriction, which also applies.
	Type items.Restrictions `json:"type"`
}

func (a *api) handleGetItemRestrictions(w http.ResponseWriter, r *http.Request) {
	_, it, _, ok := a.loadItem(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	a.writeItemRestrictions(w, r, it)
}

func (a *api) writeItemRestrictions(w http.ResponseWriter, r *http.Request, it items.Item) {
	own, err := items.GetItemRestrictions(r.Context(), a.pool, it.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	typ, err := items.GetTypeRestrictions(r.Context(), a.pool, it.TypeID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, itemRestrictionsView{Restrictions: own, Type: typ})
}

// handleSetItemRestrictions replaces an item's restrictions. Editors may set
// them; unless they are space admins they must keep themselves included.
func (a *api) handleSetItemRestrictions(w http.ResponseWriter, r *http.Request) {
	p, it, role, ok := a.loadItem(w, r, authz.EditContent)
	if !ok {
		return
	}
	var body items.Restrictions
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if role != authz.RoleAdmin && !p.User.IsAdmin() && len(body.View) > 0 && !includes(body.View, p) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "add yourself or one of your groups, or you would lose access to the item")
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error { return items.SetItemRestrictions(r.Context(), tx, it, body) }); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeItemRestrictions(w, r, it)
}

func (a *api) handleGetTypeRestrictions(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	t, err := items.GetType(r.Context(), a.pool, s.ID, r.PathValue("type"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	res, err := items.GetTypeRestrictions(r.Context(), a.pool, t.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (a *api) handleSetTypeRestrictions(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	t, err := items.GetType(r.Context(), a.pool, s.ID, r.PathValue("type"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var body items.Restrictions
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error { return items.SetTypeRestrictions(r.Context(), tx, t, s.ID, body) }); err != nil {
		a.fail(w, r, err)
		return
	}
	res, err := items.GetTypeRestrictions(r.Context(), a.pool, t.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}
