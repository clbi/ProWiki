package server

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/pages"
)

// Templates and page properties (P-07). Space admins manage a space's
// templates and global admins the global ones; built-in templates are
// read-only. Page editors set properties and record reviews.
func (a *api) pageTemplateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/spaces/{key}/templates", a.handleListTemplates)
	mux.HandleFunc("POST /api/v1/spaces/{key}/templates", a.handleCreateTemplate)
	mux.HandleFunc("PUT /api/v1/templates/{id}", a.handleUpdateTemplate)
	mux.HandleFunc("DELETE /api/v1/templates/{id}", a.handleDeleteTemplate)
	mux.HandleFunc("PUT /api/v1/pages/{id}/properties", a.handleSetPageProperties)
	mux.HandleFunc("PUT /api/v1/pages/{id}/labels", a.handleSetPageLabels)
	mux.HandleFunc("POST /api/v1/pages/{id}/review", a.handleReviewPage)
	mux.HandleFunc("GET /api/v1/spaces/{key}/page-register", a.handlePageRegister)
}

func (a *api) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	p, s, role, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	list, err := pages.Templates(r.Context(), a.pool, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"templates": nonNil(list),
		"canManage": role.Allows(authz.AdminSpace), "canManageGlobal": p.User.IsAdmin()})
}

func (a *api) handleCreateTemplate(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	var body struct {
		pages.TemplateInput
		Global bool `json:"global"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	spaceID := &s.ID
	if body.Global {
		if !p.User.IsAdmin() {
			httpx.WriteError(w, http.StatusForbidden, "forbidden", "only admins can create global templates")
			return
		}
		spaceID = nil
	}
	var t pages.Template
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		t, err = pages.SaveTemplate(r.Context(), tx, spaceID, "", p.User.ID, body.TemplateInput)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, t)
}

// loadTemplate returns a template the caller may change.
func (a *api) loadTemplate(w http.ResponseWriter, r *http.Request) (auth.Principal, pages.Template, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, pages.Template{}, false
	}
	t, err := pages.GetTemplate(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return p, t, false
	}
	switch {
	case t.Scope == "builtin":
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "built-in templates cannot be changed; create your own from it")
		return p, t, false
	case t.SpaceID == nil:
		if !p.User.IsAdmin() {
			httpx.WriteError(w, http.StatusForbidden, "forbidden", "only admins can change global templates")
			return p, t, false
		}
	default:
		role, err := authz.SpaceRole(r.Context(), a.pool, p, *t.SpaceID)
		if err != nil {
			a.fail(w, r, err)
			return p, t, false
		}
		if !role.Allows(authz.ViewSpace) {
			a.fail(w, r, authz.ErrForbidden)
			return p, t, false
		}
		if !role.Allows(authz.AdminSpace) {
			httpx.WriteError(w, http.StatusForbidden, "forbidden", "only space admins can change templates")
			return p, t, false
		}
	}
	return p, t, true
}

func (a *api) handleUpdateTemplate(w http.ResponseWriter, r *http.Request) {
	p, t, ok := a.loadTemplate(w, r)
	if !ok {
		return
	}
	var body pages.TemplateInput
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		t, err = pages.SaveTemplate(r.Context(), tx, t.SpaceID, t.ID, p.User.ID, body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (a *api) handleDeleteTemplate(w http.ResponseWriter, r *http.Request) {
	_, t, ok := a.loadTemplate(w, r)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return pages.DeleteTemplate(r.Context(), tx, t)
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleSetPageProperties(w http.ResponseWriter, r *http.Request) {
	_, _, ok := a.loadPage(w, r, true)
	if !ok {
		return
	}
	var body pages.PropertiesInput
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	pg, err := pages.Get(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var props pages.Properties
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		props, err = pages.SetProperties(r.Context(), tx, pg, body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, props)
}

func (a *api) handleSetPageLabels(w http.ResponseWriter, r *http.Request) {
	_, _, ok := a.loadPage(w, r, true)
	if !ok {
		return
	}
	var body struct {
		Labels []string `json:"labels"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	pg, err := pages.Get(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		pg, err = pages.SetLabels(r.Context(), tx, pg, body.Labels)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"labels": pg.Labels})
}

func (a *api) handleReviewPage(w http.ResponseWriter, r *http.Request) {
	p, _, ok := a.loadPage(w, r, true)
	if !ok {
		return
	}
	pg, err := pages.Get(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var props pages.Properties
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		props, err = pages.MarkReviewed(r.Context(), tx, pg, p.User.ID)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, props)
}

// handlePageRegister lists the pages the caller can see with their
// properties: owners, statuses, classifications and review dates.
func (a *api) handlePageRegister(w http.ResponseWriter, r *http.Request) {
	p, s, role, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	tree, err := pages.Tree(r.Context(), a.pool, p, s.ID, role)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ids := make([]string, len(tree))
	for i, n := range tree {
		ids[i] = n.ID
	}
	rows, err := pages.Register(r.Context(), a.pool, ids)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pages": nonNil(rows)})
}
