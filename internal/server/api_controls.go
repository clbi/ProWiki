package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/controls"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/recurrences"
)

// Frameworks, controls and the Statement of Applicability (G-04..G-06).
// Frameworks are organization-wide and managed by admins; controls and SoA
// entries live in a space and follow its roles.
func (a *api) controlRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/frameworks", a.handleListFrameworks)
	mux.HandleFunc("POST /api/v1/frameworks/import", a.handleImportFramework)
	mux.HandleFunc("GET /api/v1/frameworks/{fw}", a.handleGetFramework)
	mux.HandleFunc("DELETE /api/v1/frameworks/{fw}", a.handleDeleteFramework)
	mux.HandleFunc("GET /api/v1/framework-library", a.handleFrameworkLibrary)
	mux.HandleFunc("POST /api/v1/framework-library/{fw}", a.handleInstallFramework)
	mux.HandleFunc("GET /api/v1/requirements", a.handleSearchRequirements)
	mux.HandleFunc("GET /api/v1/spaces/{key}/controls", a.handleListControls)
	mux.HandleFunc("POST /api/v1/spaces/{key}/controls", a.handleCreateControl)
	mux.HandleFunc("GET /api/v1/controls/{id}", a.handleGetControl)
	mux.HandleFunc("PUT /api/v1/controls/{id}", a.handleUpdateControl)
	mux.HandleFunc("DELETE /api/v1/controls/{id}", a.handleDeleteControl)
	mux.HandleFunc("POST /api/v1/controls/{id}/links", a.handleAddControlLink)
	mux.HandleFunc("DELETE /api/v1/controls/{id}/links/{link}", a.handleRemoveControlLink)
	mux.HandleFunc("GET /api/v1/spaces/{key}/soa", a.handleSoA)
	mux.HandleFunc("GET /api/v1/spaces/{key}/soa.csv", a.handleSoACSV)
	mux.HandleFunc("PUT /api/v1/spaces/{key}/soa/{requirement}", a.handleSetApplicability)
	mux.HandleFunc("GET /api/v1/compliance", a.handleCompliance)
}

func (a *api) handleListFrameworks(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	list, err := controls.Frameworks(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"frameworks": nonNil(list), "canManage": p.User.IsAdmin() && !p.ReadOnly})
}

func (a *api) handleGetFramework(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireUser(w, r); !ok {
		return
	}
	f, err := controls.GetFramework(r.Context(), a.pool, r.PathValue("fw"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	reqs, err := controls.Requirements(r.Context(), a.pool, f.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"framework": f, "requirements": nonNil(reqs)})
}

func (a *api) importFramework(w http.ResponseWriter, r *http.Request, p auth.Principal, f controls.File, source string) {
	var fw controls.Framework
	var res controls.ImportResult
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		fw, res, err = controls.Import(r.Context(), tx, f, source, p.User.ID)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"framework": fw, "result": res})
}

func (a *api) handleImportFramework(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	var body struct {
		Format      string `json:"format"` // yaml or csv
		Content     string `json:"content"`
		Key         string `json:"key"` // csv only
		Name        string `json:"name"`
		Version     string `json:"version"`
		Description string `json:"description"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var f controls.File
	var err error
	switch body.Format {
	case "yaml":
		f, err = controls.ParseYAML([]byte(body.Content))
	case "csv":
		f, err = controls.ParseCSV([]byte(body.Content), controls.File{Key: body.Key, Name: body.Name, Version: body.Version, Description: body.Description})
	default:
		err = fmt.Errorf("%w: format must be yaml or csv", identity.ErrInvalid)
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.importFramework(w, r, p, f, "import")
}

func (a *api) handleDeleteFramework(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return controls.DeleteFramework(r.Context(), tx, r.PathValue("fw"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleFrameworkLibrary(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireUser(w, r); !ok {
		return
	}
	lib, err := controls.Library()
	if err != nil {
		a.fail(w, r, err)
		return
	}
	installed, err := controls.Frameworks(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	have := map[string]bool{}
	for _, f := range installed {
		have[f.Key] = true
	}
	type entry struct {
		controls.LibraryEntry
		Installed bool `json:"installed"`
	}
	out := make([]entry, len(lib))
	for i, e := range lib {
		out[i] = entry{e, have[e.Key]}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"frameworks": out})
}

func (a *api) handleInstallFramework(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	f, err := controls.LibraryFile(r.PathValue("fw"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.importFramework(w, r, p, f, "library")
}

func (a *api) handleSearchRequirements(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireUser(w, r); !ok {
		return
	}
	q := r.URL.Query()
	list, err := controls.SearchRequirements(r.Context(), a.pool, q.Get("q"), q.Get("framework"), 50)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"requirements": nonNil(list)})
}

// visibleLinks drops links to items and pages the caller cannot see.
func (a *api) visibleLinks(r *http.Request, p auth.Principal, list []controls.Control) error {
	roles := map[string]bool{}
	var pageIDs, itemIDs []string
	for _, c := range list {
		for _, l := range c.Links {
			if l.PageID != nil {
				pageIDs = append(pageIDs, *l.PageID)
			}
			if l.ItemID != nil {
				itemIDs = append(itemIDs, *l.ItemID)
			}
			if _, done := roles[l.SpaceID]; !done {
				role, err := authz.SpaceRole(r.Context(), a.pool, p, l.SpaceID)
				if err != nil {
					return err
				}
				roles[l.SpaceID] = role.Allows(authz.ViewSpace)
			}
		}
	}
	pagesOK, err := authz.VisiblePages(r.Context(), a.pool, p, pageIDs)
	if err != nil {
		return err
	}
	itemsOK, err := authz.VisibleItems(r.Context(), a.pool, p, itemIDs)
	if err != nil {
		return err
	}
	for i := range list {
		kept := list[i].Links[:0]
		for _, l := range list[i].Links {
			if roles[l.SpaceID] && (l.PageID == nil || pagesOK[*l.PageID]) && (l.ItemID == nil || itemsOK[*l.ItemID]) {
				kept = append(kept, l)
			}
		}
		list[i].Links = kept
	}
	return nil
}

func (a *api) handleListControls(w http.ResponseWriter, r *http.Request) {
	p, s, role, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	list, err := controls.List(r.Context(), a.pool, s.ID)
	if err == nil {
		err = a.visibleLinks(r, p, list)
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"controls": nonNil(list), "canEdit": role.Allows(authz.EditContent)})
}

func (a *api) handleCreateControl(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.EditContent)
	if !ok {
		return
	}
	var in controls.Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var c controls.Control
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		if c, err = controls.Create(r.Context(), tx, s.ID, p.User.ID, in); err != nil {
			return err
		}
		return recurrences.SyncControlTests(r.Context(), tx, c.ID, in.ScheduleTests, p.User.ID, today())
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.runControlTests(r, c.ID, in.ScheduleTests)
	a.writeControl(w, r, p, c.ID, http.StatusCreated)
}

// runControlTests creates test items that are already due, so a newly
// scheduled test shows up without waiting for the hourly run.
func (a *api) runControlTests(r *http.Request, controlID string, enabled bool) {
	if !enabled {
		return
	}
	var id string
	if err := a.pool.QueryRow(r.Context(), `SELECT id FROM recurrences WHERE control_id = $1 AND active`, controlID).Scan(&id); err != nil {
		return
	}
	rec, err := recurrences.Get(r.Context(), a.pool, id, today())
	if err == nil {
		_, err = recurrences.RunNow(r.Context(), a.pool, rec, today())
	}
	if err != nil {
		a.log.WarnContext(r.Context(), "control test run failed", "control", controlID, "error", err)
	}
}

// loadControl returns a control in a space where the caller may do action.
func (a *api) loadControl(w http.ResponseWriter, r *http.Request, action authz.Action) (auth.Principal, controls.Control, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, controls.Control{}, false
	}
	c, err := controls.Get(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return p, c, false
	}
	role, err := authz.SpaceRole(r.Context(), a.pool, p, c.SpaceID)
	if err != nil {
		a.fail(w, r, err)
		return p, c, false
	}
	if !role.Allows(authz.ViewSpace) {
		a.fail(w, r, authz.ErrForbidden)
		return p, c, false
	}
	if !role.Allows(action) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "you do not have permission to change controls in "+c.SpaceKey)
		return p, c, false
	}
	return p, c, true
}

func (a *api) writeControl(w http.ResponseWriter, r *http.Request, p auth.Principal, id string, status int) {
	c, err := controls.Get(r.Context(), a.pool, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	list := []controls.Control{c}
	if err := a.visibleLinks(r, p, list); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, status, list[0])
}

func (a *api) handleGetControl(w http.ResponseWriter, r *http.Request) {
	p, c, ok := a.loadControl(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	a.writeControl(w, r, p, c.ID, http.StatusOK)
}

func (a *api) handleUpdateControl(w http.ResponseWriter, r *http.Request) {
	p, c, ok := a.loadControl(w, r, authz.EditContent)
	if !ok {
		return
	}
	var in controls.Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := controls.Update(r.Context(), tx, c, in); err != nil {
			return err
		}
		return recurrences.SyncControlTests(r.Context(), tx, c.ID, in.ScheduleTests, p.User.ID, today())
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.runControlTests(r, c.ID, in.ScheduleTests)
	a.writeControl(w, r, p, c.ID, http.StatusOK)
}

func (a *api) handleDeleteControl(w http.ResponseWriter, r *http.Request) {
	_, c, ok := a.loadControl(w, r, authz.EditContent)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error { return controls.Delete(r.Context(), tx, c) }); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleAddControlLink(w http.ResponseWriter, r *http.Request) {
	p, c, ok := a.loadControl(w, r, authz.EditContent)
	if !ok {
		return
	}
	var body struct {
		Kind   string `json:"kind"`
		Item   string `json:"item"`   // item key
		PageID string `json:"pageId"` // page id
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var itemID, pageID *string
	switch {
	case body.Item != "" && body.PageID == "":
		it, err := items.GetByKey(r.Context(), a.pool, strings.ToUpper(strings.TrimSpace(body.Item)))
		if err == nil {
			_, err = authz.Require(r.Context(), a.pool, p, it.SpaceID, authz.ViewSpace)
		}
		if err == nil {
			if ok, verr := authz.CanViewItem(r.Context(), a.pool, p, it.ID); verr != nil || !ok {
				err = verr
				if err == nil {
					err = authz.ErrForbidden
				}
			}
		}
		if errors.Is(err, identity.ErrNotFound) || errors.Is(err, authz.ErrForbidden) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "item "+body.Item+" not found")
			return
		}
		if err != nil {
			a.fail(w, r, err)
			return
		}
		itemID = &it.ID
	case body.PageID != "" && body.Item == "":
		access, err := authz.PageAccessFor(r.Context(), a.pool, p, body.PageID)
		if err != nil && !errors.Is(err, identity.ErrNotFound) {
			a.fail(w, r, err)
			return
		}
		if err != nil || !access.CanView {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "page not found")
			return
		}
		pageID = &body.PageID
	default:
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "give either an item key or a page id")
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return controls.AddLink(r.Context(), tx, c, body.Kind, itemID, pageID, p.User.ID)
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeControl(w, r, p, c.ID, http.StatusOK)
}

func (a *api) handleRemoveControlLink(w http.ResponseWriter, r *http.Request) {
	p, c, ok := a.loadControl(w, r, authz.EditContent)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return controls.RemoveLink(r.Context(), tx, c, r.PathValue("link"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeControl(w, r, p, c.ID, http.StatusOK)
}

func (a *api) soaFramework(w http.ResponseWriter, r *http.Request) (controls.Framework, bool) {
	key := r.URL.Query().Get("framework")
	if key == "" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "framework is required")
		return controls.Framework{}, false
	}
	f, err := controls.GetFramework(r.Context(), a.pool, key)
	if err != nil {
		a.fail(w, r, err)
		return f, false
	}
	return f, true
}

func (a *api) handleSoA(w http.ResponseWriter, r *http.Request) {
	_, s, role, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	f, ok := a.soaFramework(w, r)
	if !ok {
		return
	}
	rows, sum, err := controls.SoA(r.Context(), a.pool, s.ID, f.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"framework": f, "rows": nonNil(rows), "summary": sum, "canEdit": role.Allows(authz.EditContent)})
}

func (a *api) handleSoACSV(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	f, ok := a.soaFramework(w, r)
	if !ok {
		return
	}
	rows, _, err := controls.SoA(r.Context(), a.pool, s.ID, f.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+s.Key+"-soa-"+f.Key+`.csv"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if err := controls.WriteSoACSV(w, rows); err != nil {
		a.log.ErrorContext(r.Context(), "soa csv", "error", err)
	}
}

func (a *api) handleSetApplicability(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.EditContent)
	if !ok {
		return
	}
	var body struct {
		Applicable    bool   `json:"applicable"`
		Justification string `json:"justification"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return controls.SetApplicability(r.Context(), tx, s.ID, r.PathValue("requirement"), body.Applicable, body.Justification, p.User.ID)
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleCompliance(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	cond, args := authz.SpaceFilter(p, "s", 0)
	list, err := controls.Overview(r.Context(), a.pool, cond+" AND "+authz.ActiveSpace("s"), args)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"postures": nonNil(list)})
}
