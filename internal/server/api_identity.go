package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/pages"
	"github.com/clbi/prowiki/internal/spaces"
)

func (a *api) identityRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/me", a.handleMe)
	mux.HandleFunc("GET /api/v1/me/tokens", a.handleListTokens)
	mux.HandleFunc("POST /api/v1/me/tokens", a.handleCreateToken)
	mux.HandleFunc("DELETE /api/v1/me/tokens/{id}", a.handleRevokeToken)
	mux.HandleFunc("GET /api/v1/users", a.handleSearchUsers)
	mux.HandleFunc("GET /api/v1/groups", a.handleListGroups)
	mux.HandleFunc("POST /api/v1/groups", a.handleCreateGroup)
	mux.HandleFunc("GET /api/v1/admin/group-mappings", a.handleListMappings)
	mux.HandleFunc("POST /api/v1/admin/group-mappings", a.handleCreateMapping)
	mux.HandleFunc("DELETE /api/v1/admin/group-mappings", a.handleDeleteMapping)
}

func (a *api) handleMe(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	hasPassword, err := auth.HasPassword(r.Context(), a.pool, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"user": p.User, "groupIds": nonNil(p.GroupIDs),
		"hasPassword": hasPassword, "localAccounts": a.sys.Current().LocalAccounts})
}

func (a *api) handleListTokens(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	tokens, err := auth.ListTokens(r.Context(), a.pool, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tokens": nonNil(tokens)})
}

func (a *api) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	if p.TokenID != "" {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "API tokens cannot create other tokens")
		return
	}
	var body struct {
		Name      string     `json:"name"`
		ReadOnly  bool       `json:"readOnly"`
		ExpiresAt *time.Time `json:"expiresAt"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var tok auth.APIToken
	var secret string
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		tok, secret, err = auth.CreateToken(r.Context(), tx, p.User.ID, auth.NewToken{Name: body.Name, ReadOnly: body.ReadOnly, ExpiresAt: body.ExpiresAt})
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"token": tok, "secret": secret})
}

func (a *api) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return auth.RevokeToken(r.Context(), tx, p.User.ID, r.PathValue("id"))
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleSearchUsers(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	if p.User.GlobalRole == identity.RoleGuest {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "guests cannot list users")
		return
	}
	users, err := identity.SearchUsers(r.Context(), a.pool, r.URL.Query().Get("q"), 20)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"users": nonNil(users)})
}

func (a *api) handleListGroups(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	if p.User.GlobalRole == identity.RoleGuest {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "guests cannot list groups")
		return
	}
	groups, err := identity.ListGroups(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"groups": nonNil(groups)})
}

func (a *api) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var g identity.Group
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		g, err = identity.CreateGroup(r.Context(), tx, body.Name, body.Description)
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, g)
}

func (a *api) handleListMappings(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	m, err := identity.ListMappings(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"mappings": nonNil(m)})
}

func (a *api) handleCreateMapping(w http.ResponseWriter, r *http.Request) {
	a.changeMapping(w, r, identity.CreateMapping, http.StatusCreated)
}

func (a *api) handleDeleteMapping(w http.ResponseWriter, r *http.Request) {
	a.changeMapping(w, r, identity.DeleteMapping, http.StatusNoContent)
}

func (a *api) changeMapping(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, db identity.DB, m identity.Mapping) error, status int) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var m identity.Mapping
	if !httpx.DecodeJSON(w, r, &m) {
		return
	}
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error { return fn(r.Context(), tx, m) })
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	httpx.WriteJSON(w, status, m)
}

// requireUser writes 401 and returns false for anonymous requests.
func requireUser(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated", "sign in required")
	}
	return p, ok
}

// requireAdmin writes 401 or 403 and returns false unless the caller is a global admin.
func requireAdmin(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, false
	}
	if !p.User.IsAdmin() {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "administrator role required")
		return p, false
	}
	return p, true
}

// requireSuperadmin is requireAdmin for system settings, such as sign-in,
// email and AI, which only superadmins change.
func requireSuperadmin(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, false
	}
	if !p.User.IsSuperadmin() {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "superadmin role required")
		return p, false
	}
	return p, true
}

// fail maps domain errors to HTTP responses.
func (a *api) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, identity.ErrNotFound), errors.Is(err, authz.ErrForbidden):
		// Forbidden reads as not found so hidden spaces and pages are not revealed.
		httpx.WriteError(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, pages.ErrVersionConflict), errors.Is(err, items.ErrVersionConflict):
		httpx.WriteError(w, http.StatusConflict, "version_conflict", strings.TrimPrefix(err.Error(), identity.ErrConflict.Error()+": "))
	case errors.Is(err, identity.ErrConflict):
		httpx.WriteError(w, http.StatusConflict, "conflict", strings.TrimPrefix(err.Error(), identity.ErrConflict.Error()+": "))
	case errors.Is(err, spaces.ErrArchived):
		httpx.WriteError(w, http.StatusForbidden, "archived", archivedMessage(err))
	case errors.Is(err, authz.ErrDenied):
		httpx.WriteError(w, http.StatusForbidden, "forbidden", strings.TrimPrefix(err.Error(), authz.ErrDenied.Error()+": "))
	case errors.Is(err, identity.ErrInvalid):
		httpx.WriteError(w, http.StatusBadRequest, "invalid", err.Error())
	default:
		a.log.ErrorContext(r.Context(), "request failed", "error", err, "path", r.URL.Path, "request_id", RequestID(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "internal server error")
	}
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// archivedMessage is the message of the spaces.ArchivedError in err.
func archivedMessage(err error) string {
	var ae spaces.ArchivedError
	if errors.As(err, &ae) {
		return ae.Error()
	}
	return err.Error()
}
