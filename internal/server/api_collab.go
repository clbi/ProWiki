package server

import (
	"net/http"
	"net/url"

	"github.com/coder/websocket"

	"github.com/clbi/prowiki/internal/collab"
)

func (a *api) collabRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/pages/{id}/collab", a.handlePageCollab)
}

// handlePageCollab upgrades to a WebSocket that relays live edits between
// the people editing a page.
func (a *api) handlePageCollab(w http.ResponseWriter, r *http.Request) {
	p, _, ok := a.loadPage(w, r, true)
	if !ok {
		return
	}
	opts := &websocket.AcceptOptions{}
	if u, err := url.Parse(a.baseURL); err == nil && u.Host != "" {
		opts.OriginPatterns = []string{u.Host}
	}
	ws, err := websocket.Accept(w, r, opts)
	if err != nil {
		return // Accept has written the response
	}
	a.collab.Serve(r.Context(), ws, r.PathValue("id"), collab.Peer{UserID: p.User.ID, Name: p.User.DisplayName})
}
