package server

import (
	"net/http"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/scim"
)

// Provisioning tokens for the SCIM endpoint at /scim/v2.
func (a *api) scimRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/scim", a.handleListSCIMTokens)
	mux.HandleFunc("POST /api/v1/admin/scim/tokens", a.handleCreateSCIMToken)
	mux.HandleFunc("DELETE /api/v1/admin/scim/tokens/{id}", a.handleRevokeSCIMToken)
}

func (a *api) handleListSCIMTokens(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSuperadmin(w, r); !ok {
		return
	}
	tokens, err := auth.ListSCIMTokens(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if tokens == nil {
		tokens = []auth.SCIMToken{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"url": a.baseURL + scim.Prefix, "tokens": tokens})
}

func (a *api) handleCreateSCIMToken(w http.ResponseWriter, r *http.Request) {
	p, ok := requireSuperadmin(w, r)
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	t, secret, err := auth.CreateSCIMToken(r.Context(), a.pool, req.Name, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"token": t, "secret": secret})
}

func (a *api) handleRevokeSCIMToken(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSuperadmin(w, r); !ok {
		return
	}
	if err := auth.RevokeSCIMToken(r.Context(), a.pool, r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
