package server

import (
	"net/http"
	"time"

	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/contracts"
	"github.com/clbi/prowiki/internal/httpx"
)

// Contract register.
func (a *api) contractRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/spaces/{key}/contracts", a.handleContractRegister)
}

func (a *api) handleContractRegister(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	rows, err := contracts.Register(r.Context(), a.pool, p, s.ID, time.Now())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"contracts": nonNil(rows)})
}
