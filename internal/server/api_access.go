package server

import (
	"net/http"
	"regexp"

	"github.com/clbi/prowiki/internal/access"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/spaces"
)

// The access overview (global admins): who has access to which space,
// through which grants and restrictions, and one user's effective access.
func (a *api) accessRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/access/spaces", a.handleAccessSpaces)
	mux.HandleFunc("GET /api/v1/admin/access/spaces/{key}", a.handleAccessSpace)
	mux.HandleFunc("GET /api/v1/admin/access/users/{id}", a.handleAccessUser)
}

func (a *api) handleAccessSpaces(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	list, err := access.Spaces(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"spaces": list})
}

func (a *api) handleAccessSpace(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	s, err := spaces.GetByKey(r.Context(), a.pool, r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	res, err := access.Restrictions(r.Context(), a.pool, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (a *api) handleAccessUser(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if !validUUID(r.PathValue("id")) {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "no such user")
		return
	}
	res, err := access.ForUser(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func validUUID(s string) bool { return uuidPattern.MatchString(s) }
