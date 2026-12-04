package server

import (
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/pages"
)

func (a *api) pageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/spaces/{key}/pages", a.handlePageTree)
	mux.HandleFunc("POST /api/v1/spaces/{key}/pages", a.handleCreatePage)
	mux.HandleFunc("GET /api/v1/pages/{id}", a.handleGetPage)
	mux.HandleFunc("PUT /api/v1/pages/{id}", a.handleUpdatePage)
	mux.HandleFunc("DELETE /api/v1/pages/{id}", a.handleDeletePage)
	mux.HandleFunc("POST /api/v1/pages/{id}/move", a.handleMovePage)
	mux.HandleFunc("GET /api/v1/pages/{id}/versions", a.handleListVersions)
	mux.HandleFunc("GET /api/v1/pages/{id}/versions/{version}", a.handleGetVersion)
	mux.HandleFunc("POST /api/v1/pages/{id}/versions/{version}/restore", a.handleRestoreVersion)
	mux.HandleFunc("GET /api/v1/pages/{id}/restrictions", a.handleGetRestrictions)
	mux.HandleFunc("PUT /api/v1/pages/{id}/restrictions", a.handleSetRestrictions)
}

// loadPage checks access to the page in the {id} path value. Pages the caller
// cannot view are reported as not found. needEdit requires edit permission.
func (a *api) loadPage(w http.ResponseWriter, r *http.Request, needEdit bool) (auth.Principal, authz.PageAccess, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, authz.PageAccess{}, false
	}
	acc, err := authz.PageAccessFor(r.Context(), a.pool, p, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return p, acc, false
	}
	if !acc.CanView {
		a.fail(w, r, authz.ErrForbidden)
		return p, acc, false
	}
	if needEdit && !acc.CanEdit {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "you cannot edit this page")
		return p, acc, false
	}
	return p, acc, true
}

func (a *api) handlePageTree(w http.ResponseWriter, r *http.Request) {
	p, s, role, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	tree, err := pages.Tree(r.Context(), a.pool, p, s.ID, role)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pages": nonNil(tree)})
}

func (a *api) handleCreatePage(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.EditContent)
	if !ok {
		return
	}
	var body pages.New
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if body.ParentID != nil {
		acc, err := authz.PageAccessFor(r.Context(), a.pool, p, *body.ParentID)
		if err != nil || acc.SpaceID != s.ID || !acc.CanEdit {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "you cannot add pages under this parent")
			return
		}
	}
	var pg pages.Page
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		pg, err = pages.Create(r.Context(), tx, s.ID, p.User.ID, body)
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, pg)
}

type pageView struct {
	pages.Page
	SpaceKey   string           `json:"spaceKey"`
	Ancestors  []pages.Crumb    `json:"ancestors"`
	CanEdit    bool             `json:"canEdit"`
	Restricted bool             `json:"restricted"`
	Watching   bool             `json:"watching"`
	Watchers   int              `json:"watchers"`
	Properties pages.Properties `json:"properties"`
	Approval   pageApproval     `json:"approval"`
}

type pageApproval struct {
	pages.Approval
	CanApprove bool `json:"canApprove"`
	CanManage  bool `json:"canManage"`
}

func (a *api) handleGetPage(w http.ResponseWriter, r *http.Request) {
	_, acc, ok := a.loadPage(w, r, false)
	if !ok {
		return
	}
	a.writePage(w, r, r.PathValue("id"), acc)
}

func (a *api) writePage(w http.ResponseWriter, r *http.Request, id string, acc authz.PageAccess) {
	pg, err := pages.Get(r.Context(), a.pool, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	crumbs, err := pages.Ancestors(r.Context(), a.pool, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var key string
	if err := a.pool.QueryRow(r.Context(), `SELECT key FROM spaces WHERE id = $1`, pg.SpaceID).Scan(&key); err != nil {
		a.fail(w, r, err)
		return
	}
	view := pageView{Page: pg, SpaceKey: key, Ancestors: nonNil(crumbs), CanEdit: acc.CanEdit, Restricted: acc.Restricted}
	if p, ok := auth.PrincipalFrom(r.Context()); ok {
		if view.Watching, view.Watchers, err = pages.Watching(r.Context(), a.pool, pg, p.User.ID); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if view.Properties, err = pages.GetProperties(r.Context(), a.pool, pg.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	if view.Approval, err = a.approvalView(r, pg, acc); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

func (a *api) handleUpdatePage(w http.ResponseWriter, r *http.Request) {
	p, acc, ok := a.loadPage(w, r, true)
	if !ok {
		return
	}
	var body pages.Edit
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return a.saveOrSubmit(r, tx, id, p.User.ID, body)
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.writePage(w, r, id, acc)
}

func (a *api) handleDeletePage(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.loadPage(w, r, true); !ok {
		return
	}
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error { return pages.Delete(r.Context(), tx, r.PathValue("id")) })
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleMovePage(w http.ResponseWriter, r *http.Request) {
	p, acc, ok := a.loadPage(w, r, true)
	if !ok {
		return
	}
	var body struct {
		ParentID *string `json:"parentId"`
		Index    int     `json:"index"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if body.ParentID != nil {
		target, err := authz.PageAccessFor(r.Context(), a.pool, p, *body.ParentID)
		if err != nil || target.SpaceID != acc.SpaceID || !target.CanEdit {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "you cannot move the page under this parent")
			return
		}
	}
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return pages.Move(r.Context(), tx, r.PathValue("id"), body.ParentID, body.Index)
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleListVersions(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.loadPage(w, r, false); !ok {
		return
	}
	vs, err := pages.Versions(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"versions": nonNil(vs)})
}

func versionParam(w http.ResponseWriter, r *http.Request) (int, bool) {
	v, err := strconv.Atoi(r.PathValue("version"))
	if err != nil || v < 1 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "version must be a positive number")
		return 0, false
	}
	return v, true
}

func (a *api) handleGetVersion(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.loadPage(w, r, false); !ok {
		return
	}
	v, ok := versionParam(w, r)
	if !ok {
		return
	}
	ver, err := pages.GetVersion(r.Context(), a.pool, r.PathValue("id"), v)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ver)
}

func (a *api) handleRestoreVersion(w http.ResponseWriter, r *http.Request) {
	p, acc, ok := a.loadPage(w, r, true)
	if !ok {
		return
	}
	v, ok := versionParam(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		approval, err := pages.RequiresApproval(r.Context(), tx, id)
		if err != nil || !approval {
			if err == nil {
				_, err = pages.Restore(r.Context(), tx, id, v, p.User.ID)
			}
			return err
		}
		old, err := pages.GetVersion(r.Context(), tx, id, v)
		if err != nil {
			return err
		}
		cur, err := pages.Get(r.Context(), tx, id)
		if err != nil {
			return err
		}
		return a.saveOrSubmit(r, tx, id, p.User.ID, pages.Edit{Title: old.Title, Body: old.Body, BaseVersion: cur.Version})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.writePage(w, r, id, acc)
}

func (a *api) handleGetRestrictions(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.loadPage(w, r, false); !ok {
		return
	}
	res, err := pages.GetRestrictions(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// handleSetRestrictions replaces a page's restrictions. Editors may set them;
// unless they are space admins they must keep themselves included, so they
// cannot lock themselves out by mistake.
func (a *api) handleSetRestrictions(w http.ResponseWriter, r *http.Request) {
	p, acc, ok := a.loadPage(w, r, true)
	if !ok {
		return
	}
	var body pages.Restrictions
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if acc.SpaceRole != authz.RoleAdmin {
		for kind, list := range map[string][]pages.Principal{"view": body.View, "edit": body.Edit} {
			if len(list) > 0 && !includes(list, p) {
				httpx.WriteError(w, http.StatusBadRequest, "invalid",
					"add yourself or one of your groups to the "+kind+" restriction, or you would lose access")
				return
			}
		}
	}
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return pages.SetRestrictions(r.Context(), tx, r.PathValue("id"), body)
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	res, err := pages.GetRestrictions(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func includes(list []pages.Principal, p auth.Principal) bool {
	for _, x := range list {
		if x.Type == "user" && x.ID == p.User.ID {
			return true
		}
		if x.Type == "group" {
			for _, g := range p.GroupIDs {
				if g == x.ID {
					return true
				}
			}
		}
	}
	return false
}
