package server

import (
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/controls"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/identity"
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
	mux.HandleFunc("PATCH /api/v1/controls/{id}", a.handlePatchControl)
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

func (a *api) handleListControls(w http.ResponseWriter, r *http.Request) {
	p, s, role, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	list, err := controls.List(r.Context(), a.pool, s.ID)
	if err == nil {
		err = controls.As(p).VisibleLinks(r.Context(), a.pool, list)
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
		c, err = controls.As(p).Create(r.Context(), tx, s.ID, in, today())
		return err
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

// openControl opens the control in the {id} path value for the caller.
func (a *api) openControl(w http.ResponseWriter, r *http.Request) (auth.Principal, controls.Opened, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, controls.Opened{}, false
	}
	o, err := controls.As(p).Open(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return p, o, false
	}
	return p, o, true
}

func (a *api) writeControl(w http.ResponseWriter, r *http.Request, p auth.Principal, id string, status int) {
	c, err := controls.Get(r.Context(), a.pool, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	list := []controls.Control{c}
	if err := controls.As(p).VisibleLinks(r.Context(), a.pool, list); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, status, list[0])
}

func (a *api) handleGetControl(w http.ResponseWriter, r *http.Request) {
	p, o, ok := a.openControl(w, r)
	if !ok {
		return
	}
	a.writeControl(w, r, p, o.ID, http.StatusOK)
}

func (a *api) handleUpdateControl(w http.ResponseWriter, r *http.Request) {
	p, o, ok := a.openControl(w, r)
	if !ok {
		return
	}
	var in controls.Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		_, err := o.Update(r.Context(), tx, in, today())
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.runControlTests(r, o.ID, in.ScheduleTests)
	a.writeControl(w, r, p, o.ID, http.StatusOK)
}

// handlePatchControl changes only what the body names; see controls.Patch.
func (a *api) handlePatchControl(w http.ResponseWriter, r *http.Request) {
	p, o, ok := a.openControl(w, r)
	if !ok {
		return
	}
	var patch controls.Patch
	if !httpx.DecodeJSON(w, r, &patch) {
		return
	}
	var in controls.Input
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		_, in, err = o.Patch(r.Context(), tx, patch, today())
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.runControlTests(r, o.ID, in.ScheduleTests)
	a.writeControl(w, r, p, o.ID, http.StatusOK)
}

func (a *api) handleDeleteControl(w http.ResponseWriter, r *http.Request) {
	_, o, ok := a.openControl(w, r)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error { return o.Delete(r.Context(), tx) }); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleAddControlLink(w http.ResponseWriter, r *http.Request) {
	p, o, ok := a.openControl(w, r)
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
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return o.Link(r.Context(), tx, body.Kind, body.Item, body.PageID)
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeControl(w, r, p, o.ID, http.StatusOK)
}

func (a *api) handleRemoveControlLink(w http.ResponseWriter, r *http.Request) {
	p, o, ok := a.openControl(w, r)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return o.Unlink(r.Context(), tx, r.PathValue("link"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeControl(w, r, p, o.ID, http.StatusOK)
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
