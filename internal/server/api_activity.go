package server

import (
	"net/http"
	"strconv"

	"github.com/clbi/prowiki/internal/activity"
	"github.com/clbi/prowiki/internal/httpx"
)

func (a *api) activityRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/activity", a.handleActivity)
}

// handleActivity is the latest-activity feed: recent changes to pages,
// items and spaces the caller can see, newest first. ?space=KEY,
// ?limit= (default 20, max 100), ?before= cursor from the previous page.
func (a *api) handleActivity(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	v := r.URL.Query()
	q := activity.Query{SpaceKey: v.Get("space"), Before: v.Get("before")}
	if s := v.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "limit must be a positive number")
			return
		}
		q.Limit = n
	}
	page, err := activity.Feed(r.Context(), a.pool, p, q)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}
