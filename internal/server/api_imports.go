package server

import (
	"net/http"

	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/importer"
)

// Imports from Jira and Confluence, Cloud or Data Center (admins).
func (a *api) importRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/imports", a.handleListImports)
	mux.HandleFunc("POST /api/v1/admin/imports", a.handleStartImport)
	mux.HandleFunc("GET /api/v1/admin/imports/{id}", a.handleGetImport)
}

func (a *api) handleListImports(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	list, err := importer.List(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if list == nil {
		list = []importer.Import{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"imports": list})
}

func (a *api) handleStartImport(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	var req importer.Request
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	im, err := a.importer.Start(r.Context(), req, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, im)
}

func (a *api) handleGetImport(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	im, err := importer.Get(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, im)
}
