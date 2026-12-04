package server

import (
	"net/http"

	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/trackers"
)

// Issue sync with GitLab, GitHub and Azure DevOps.
func (a *api) trackerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/spaces/{key}/trackers", a.handleListTrackers)
	mux.HandleFunc("POST /api/v1/spaces/{key}/trackers", a.handleCreateTracker)
	mux.HandleFunc("PUT /api/v1/spaces/{key}/trackers/{id}", a.handleUpdateTracker)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/trackers/{id}", a.handleDeleteTracker)
	mux.HandleFunc("GET /api/v1/items/{item}/tracker", a.handleGetItemTracker)
	mux.HandleFunc("POST /api/v1/items/{item}/tracker", a.handleSendItemTracker)
	mux.HandleFunc("DELETE /api/v1/items/{item}/tracker", a.handleUnlinkItemTracker)
}

func (a *api) handleListTrackers(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	list, err := trackers.List(r.Context(), a.pool, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if list == nil {
		list = []trackers.Connection{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"connections": list, "secretKeySet": a.trackers.Box.Enabled()})
}

func (a *api) handleCreateTracker(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	var in trackers.Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	c, err := a.trackers.Create(r.Context(), s.ID, p.User.ID, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, c)
}

func (a *api) handleUpdateTracker(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	var in trackers.Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	c, err := a.trackers.Update(r.Context(), s.ID, r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (a *api) handleDeleteTracker(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	if err := trackers.Delete(r.Context(), a.pool, s.ID, r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type trackerOption struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
}

func (a *api) handleGetItemTracker(w http.ResponseWriter, r *http.Request) {
	_, it, _, ok := a.loadItem(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	link, err := trackers.GetLink(r.Context(), a.pool, it.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	list, err := trackers.List(r.Context(), a.pool, it.SpaceID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	opts := []trackerOption{}
	for _, c := range list {
		if c.Enabled {
			opts = append(opts, trackerOption{ID: c.ID, Name: c.Name, Provider: c.Provider})
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"link": link, "connections": opts})
}

func (a *api) handleSendItemTracker(w http.ResponseWriter, r *http.Request) {
	_, it, _, ok := a.loadItem(w, r, authz.EditContent)
	if !ok {
		return
	}
	var req struct {
		ConnectionID string `json:"connectionId"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	link, err := a.trackers.Send(r.Context(), it, req.ConnectionID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"link": link})
}

func (a *api) handleUnlinkItemTracker(w http.ResponseWriter, r *http.Request) {
	_, it, _, ok := a.loadItem(w, r, authz.EditContent)
	if !ok {
		return
	}
	if err := trackers.Unlink(r.Context(), a.pool, it); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
