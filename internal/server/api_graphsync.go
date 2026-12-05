package server

import (
	"net/http"

	"github.com/clbi/prowiki/internal/graphsync"
	"github.com/clbi/prowiki/internal/httpx"
)

// Group member sync from Microsoft Graph (Entra ID).
func (a *api) graphSyncRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/graph-sync", a.handleGraphSyncStatus)
	mux.HandleFunc("POST /api/v1/admin/graph-sync", a.handleGraphSyncRun)
}

func (a *api) graphSyncProviders() []string {
	ids := []string{}
	for _, p := range a.graphSync.List() {
		ids = append(ids, p.ID)
	}
	return ids
}

func (a *api) handleGraphSyncStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSuperadmin(w, r); !ok {
		return
	}
	enabled := len(a.graphSync.List()) > 0
	resp := map[string]any{"enabled": enabled, "providers": a.graphSyncProviders(), "status": nil}
	if enabled {
		st, err := graphsync.LastStatus(r.Context(), a.pool)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if st != nil {
			resp["status"] = st
		}
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (a *api) handleGraphSyncRun(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSuperadmin(w, r); !ok {
		return
	}
	if len(a.graphSync.List()) == 0 {
		httpx.WriteError(w, http.StatusConflict, "graph_sync_disabled", "Graph group sync is not configured")
		return
	}
	st := a.graphSync.Sync(r.Context())
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"enabled": true, "providers": a.graphSyncProviders(), "status": st})
}
