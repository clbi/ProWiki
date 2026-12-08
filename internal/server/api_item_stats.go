package server

import (
	"net/http"

	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/items"
)

// handleItemStats groups the matching items by the dimension in by, and
// optionally by a second one in split, for charts in pages (see
// items.Caller.Stats). measure is count (default), estimate or field:<key>.
func (a *api) handleItemStats(w http.ResponseWriter, r *http.Request) {
	p, q, ok := a.itemQuery(w, r, "")
	if !ok {
		return
	}
	v := r.URL.Query()
	out, err := items.As(p).Stats(r.Context(), a.pool, q, items.StatsRequest{By: v.Get("by"), Split: v.Get("split"), Measure: v.Get("measure")})
	if err != nil {
		a.failQuery(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
