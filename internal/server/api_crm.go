package server

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/crm"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
)

// The CRM is a separate module with its own access list. Superadmins grant
// CRM roles; nobody else, admins included, sees the CRM without one. AI
// clients (the assistant and MCP) never reach it.
func (a *api) crmRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/crm/access", a.handleCRMListAccess)
	mux.HandleFunc("PUT /api/v1/crm/access/{user}", a.handleCRMGrant)
	mux.HandleFunc("DELETE /api/v1/crm/access/{user}", a.handleCRMRevoke)
	mux.HandleFunc("GET /api/v1/crm/users", a.handleCRMUsers)

	mux.HandleFunc("GET /api/v1/crm/stages", a.handleCRMStages)
	mux.HandleFunc("POST /api/v1/crm/stages", a.handleCRMCreateStage)
	mux.HandleFunc("PATCH /api/v1/crm/stages/{id}", a.handleCRMUpdateStage)
	mux.HandleFunc("DELETE /api/v1/crm/stages/{id}", a.handleCRMDeleteStage)

	mux.HandleFunc("GET /api/v1/crm/organizations", a.handleCRMListOrgs)
	mux.HandleFunc("POST /api/v1/crm/organizations", a.handleCRMSaveOrg)
	mux.HandleFunc("GET /api/v1/crm/organizations/{id}", a.handleCRMGetOrg)
	mux.HandleFunc("PATCH /api/v1/crm/organizations/{id}", a.handleCRMSaveOrg)
	mux.HandleFunc("DELETE /api/v1/crm/organizations/{id}", a.handleCRMDeleteOrg)

	mux.HandleFunc("GET /api/v1/crm/contacts", a.handleCRMListContacts)
	mux.HandleFunc("POST /api/v1/crm/contacts", a.handleCRMSaveContact)
	mux.HandleFunc("GET /api/v1/crm/contacts/{id}", a.handleCRMGetContact)
	mux.HandleFunc("PATCH /api/v1/crm/contacts/{id}", a.handleCRMSaveContact)
	mux.HandleFunc("DELETE /api/v1/crm/contacts/{id}", a.handleCRMDeleteContact)

	mux.HandleFunc("GET /api/v1/crm/deals", a.handleCRMListDeals)
	mux.HandleFunc("POST /api/v1/crm/deals", a.handleCRMSaveDeal)
	mux.HandleFunc("GET /api/v1/crm/deals/{id}", a.handleCRMGetDeal)
	mux.HandleFunc("PATCH /api/v1/crm/deals/{id}", a.handleCRMSaveDeal)
	mux.HandleFunc("DELETE /api/v1/crm/deals/{id}", a.handleCRMDeleteDeal)

	mux.HandleFunc("GET /api/v1/crm/activities", a.handleCRMListActivities)
	mux.HandleFunc("POST /api/v1/crm/activities", a.handleCRMSaveActivity)
	mux.HandleFunc("PATCH /api/v1/crm/activities/{id}", a.handleCRMSaveActivity)
	mux.HandleFunc("DELETE /api/v1/crm/activities/{id}", a.handleCRMDeleteActivity)
}

// requireCRM writes 401 or 403 and returns false unless the caller has at
// least the CRM role min.
func (a *api) requireCRM(w http.ResponseWriter, r *http.Request, min string) (auth.Principal, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, false
	}
	if p.AI {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "the CRM is not available to AI clients")
		return p, false
	}
	role, err := crm.RoleOf(r.Context(), a.pool, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return p, false
	}
	if !crm.Allows(role, min) {
		msg := "CRM access required; a superadmin grants it"
		if role != "" {
			msg = "your CRM role does not allow this"
		}
		httpx.WriteError(w, http.StatusForbidden, "forbidden", msg)
		return p, false
	}
	return p, true
}

func (a *api) handleCRMListAccess(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSuperadmin(w, r); !ok {
		return
	}
	list, err := crm.ListAccess(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"access": nonNil(list)})
}

func (a *api) handleCRMGrant(w http.ResponseWriter, r *http.Request) {
	p, ok := requireSuperadmin(w, r)
	if !ok {
		return
	}
	var body struct {
		Role string `json:"role"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return crm.Grant(r.Context(), tx, r.PathValue("user"), body.Role, p.User.ID)
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleCRMRevoke(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSuperadmin(w, r); !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return crm.Revoke(r.Context(), tx, r.PathValue("user"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleCRMUsers lists the people with CRM access, for owner pickers.
func (a *api) handleCRMUsers(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireCRM(w, r, crm.RoleViewer); !ok {
		return
	}
	list, err := crm.ListAccess(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	users := make([]crm.UserRef, 0, len(list))
	for _, x := range list {
		users = append(users, x.User)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (a *api) handleCRMStages(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireCRM(w, r, crm.RoleViewer); !ok {
		return
	}
	list, err := crm.ListStages(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"stages": nonNil(list)})
}

func (a *api) handleCRMCreateStage(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireCRM(w, r, crm.RoleManager); !ok {
		return
	}
	var in crm.StageInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var s crm.Stage
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		s, err = crm.CreateStage(r.Context(), tx, in)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, s)
}

func (a *api) handleCRMUpdateStage(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireCRM(w, r, crm.RoleManager); !ok {
		return
	}
	var in crm.StageInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var s crm.Stage
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		s, err = crm.UpdateStage(r.Context(), tx, r.PathValue("id"), in)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, s)
}

func (a *api) handleCRMDeleteStage(w http.ResponseWriter, r *http.Request) {
	a.crmDelete(w, r, crm.RoleManager, crm.DeleteStage)
}

// crmDelete runs del on the path id for callers with role min.
func (a *api) crmDelete(w http.ResponseWriter, r *http.Request, min string, del func(ctx context.Context, tx crm.DB, id string) error) {
	if _, ok := a.requireCRM(w, r, min); !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return del(r.Context(), tx, r.PathValue("id"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// crmSave decodes an input, saves it in a transaction and writes the
// result: 201 for a POST, 200 for a PATCH.
func crmSave[In, Out any](a *api, w http.ResponseWriter, r *http.Request, save func(ctx context.Context, tx crm.DB, id string, in In, actor string) (Out, error)) {
	p, ok := a.requireCRM(w, r, crm.RoleEditor)
	if !ok {
		return
	}
	var in In
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var out Out
	id := r.PathValue("id")
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		out, err = save(r.Context(), tx, id, in, p.User.ID)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	status := http.StatusOK
	if r.Method == http.MethodPost {
		status = http.StatusCreated
	}
	httpx.WriteJSON(w, status, out)
}

// crmGet writes the record with the path id.
func crmGet[Out any](a *api, w http.ResponseWriter, r *http.Request, get func(ctx context.Context, db crm.DB, id string) (Out, error)) {
	if _, ok := a.requireCRM(w, r, crm.RoleViewer); !ok {
		return
	}
	out, err := get(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (a *api) handleCRMListOrgs(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireCRM(w, r, crm.RoleViewer); !ok {
		return
	}
	list, err := crm.ListOrganizations(r.Context(), a.pool, r.URL.Query().Get("q"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"organizations": nonNil(list)})
}

func (a *api) handleCRMGetOrg(w http.ResponseWriter, r *http.Request) {
	crmGet(a, w, r, crm.GetOrganization)
}

func (a *api) handleCRMSaveOrg(w http.ResponseWriter, r *http.Request) {
	crmSave(a, w, r, crm.SaveOrganization)
}

func (a *api) handleCRMDeleteOrg(w http.ResponseWriter, r *http.Request) {
	a.crmDelete(w, r, crm.RoleManager, crm.DeleteOrganization)
}

func (a *api) handleCRMListContacts(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireCRM(w, r, crm.RoleViewer); !ok {
		return
	}
	q := r.URL.Query()
	list, err := crm.ListContacts(r.Context(), a.pool, q.Get("q"), q.Get("organization"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"contacts": nonNil(list)})
}

func (a *api) handleCRMGetContact(w http.ResponseWriter, r *http.Request) {
	crmGet(a, w, r, crm.GetContact)
}

func (a *api) handleCRMSaveContact(w http.ResponseWriter, r *http.Request) {
	crmSave(a, w, r, crm.SaveContact)
}

func (a *api) handleCRMDeleteContact(w http.ResponseWriter, r *http.Request) {
	a.crmDelete(w, r, crm.RoleManager, crm.DeleteContact)
}

func (a *api) handleCRMListDeals(w http.ResponseWriter, r *http.Request) {
	p, ok := a.requireCRM(w, r, crm.RoleViewer)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := crm.DealFilter{Status: q.Get("status"), StageID: q.Get("stage"), OrganizationID: q.Get("organization"),
		ContactID: q.Get("contact"), OwnerID: q.Get("owner"), Q: q.Get("q")}
	if f.OwnerID == "me" {
		f.OwnerID = p.User.ID
	}
	list, err := crm.ListDeals(r.Context(), a.pool, f)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deals": nonNil(list)})
}

func (a *api) handleCRMGetDeal(w http.ResponseWriter, r *http.Request) {
	crmGet(a, w, r, crm.GetDeal)
}

func (a *api) handleCRMSaveDeal(w http.ResponseWriter, r *http.Request) {
	crmSave(a, w, r, crm.SaveDeal)
}

func (a *api) handleCRMDeleteDeal(w http.ResponseWriter, r *http.Request) {
	a.crmDelete(w, r, crm.RoleManager, crm.DeleteDeal)
}

func (a *api) handleCRMListActivities(w http.ResponseWriter, r *http.Request) {
	p, ok := a.requireCRM(w, r, crm.RoleViewer)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := crm.ActivityFilter{DealID: q.Get("deal"), ContactID: q.Get("contact"), OrganizationID: q.Get("organization"),
		OwnerID: q.Get("owner"), OpenOnly: q.Get("open") == "true"}
	if f.OwnerID == "me" {
		f.OwnerID = p.User.ID
	}
	list, err := crm.ListActivities(r.Context(), a.pool, f)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"activities": nonNil(list)})
}

func (a *api) handleCRMSaveActivity(w http.ResponseWriter, r *http.Request) {
	crmSave(a, w, r, crm.SaveActivity)
}

func (a *api) handleCRMDeleteActivity(w http.ResponseWriter, r *http.Request) {
	a.crmDelete(w, r, crm.RoleEditor, crm.DeleteActivity)
}
