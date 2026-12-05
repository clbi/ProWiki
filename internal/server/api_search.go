package server

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/search"
)

func (a *api) searchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/search", a.handleSearch)
	mux.HandleFunc("GET /api/v1/labels", a.handleLabels)
}

// handleSearch is full-text search over pages, items and comments the
// caller can see. ?q= text (prefix match per word), ?kind=page,item,comment,
// ?space=KEY, ?label= (only pages and items with the label; q may then be
// empty), ?limit= (default 20, max 100).
func (a *api) handleSearch(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	v := r.URL.Query()
	q := search.Query{Text: v.Get("q"), SpaceKey: v.Get("space"), Label: v.Get("label")}
	if len(q.Text) > 200 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "search text is too long")
		return
	}
	for _, k := range strings.Split(v.Get("kind"), ",") {
		switch k = strings.TrimSpace(k); k {
		case "":
		case search.KindPage, search.KindItem, search.KindComment:
			q.Kinds = append(q.Kinds, k)
		default:
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "kind must be page, item or comment")
			return
		}
	}
	if s := v.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "limit must be a positive number")
			return
		}
		q.Limit = min(n, 100)
	}
	results, err := search.Search(r.Context(), a.pool, p, q)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"results": results})
}

// handleLabels lists the labels in use on pages and items the caller can
// see, most used first, for autocomplete. ?q= label prefix, ?space=KEY.
func (a *api) handleLabels(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	v := r.URL.Query()
	if len(v.Get("q")) > 50 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "label prefix is too long")
		return
	}
	labels, err := search.Labels(r.Context(), a.pool, p, v.Get("q"), v.Get("space"), 50)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"labels": labels})
}
