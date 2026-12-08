package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/crm"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/spaces"
)

// The CRM lives in CRM spaces; the space role decides what a person may
// do there (see authz/crm.go).
func (a *api) crmRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/spaces/{key}/crm/users", a.handleCRMUsers)

	mux.HandleFunc("GET /api/v1/spaces/{key}/crm/stages", a.handleCRMStages)
	mux.HandleFunc("POST /api/v1/spaces/{key}/crm/stages", a.handleCRMCreateStage)
	mux.HandleFunc("PATCH /api/v1/spaces/{key}/crm/stages/{id}", a.handleCRMUpdateStage)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/crm/stages/{id}", a.handleCRMDeleteStage)

	mux.HandleFunc("GET /api/v1/spaces/{key}/crm/organizations", a.handleCRMListOrgs)
	mux.HandleFunc("POST /api/v1/spaces/{key}/crm/organizations", a.handleCRMSaveOrg)
	mux.HandleFunc("GET /api/v1/spaces/{key}/crm/organizations/{id}", a.handleCRMGetOrg)
	mux.HandleFunc("PATCH /api/v1/spaces/{key}/crm/organizations/{id}", a.handleCRMSaveOrg)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/crm/organizations/{id}", a.handleCRMDeleteOrg)

	mux.HandleFunc("GET /api/v1/spaces/{key}/crm/contacts", a.handleCRMListContacts)
	mux.HandleFunc("POST /api/v1/spaces/{key}/crm/contacts", a.handleCRMSaveContact)
	mux.HandleFunc("GET /api/v1/spaces/{key}/crm/contacts/{id}", a.handleCRMGetContact)
	mux.HandleFunc("PATCH /api/v1/spaces/{key}/crm/contacts/{id}", a.handleCRMSaveContact)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/crm/contacts/{id}", a.handleCRMDeleteContact)
	mux.HandleFunc("GET /api/v1/spaces/{key}/crm/contacts/{id}/erasure", a.handleCRMPreviewErasure)
	mux.HandleFunc("POST /api/v1/spaces/{key}/crm/contacts/{id}/erasure", a.handleCRMEraseContact)
	mux.HandleFunc("GET /api/v1/spaces/{key}/crm/erasures", a.handleCRMListErasures)

	mux.HandleFunc("GET /api/v1/spaces/{key}/crm/deals", a.handleCRMListDeals)
	mux.HandleFunc("POST /api/v1/spaces/{key}/crm/deals", a.handleCRMSaveDeal)
	mux.HandleFunc("GET /api/v1/spaces/{key}/crm/deals/{id}", a.handleCRMGetDeal)
	mux.HandleFunc("PATCH /api/v1/spaces/{key}/crm/deals/{id}", a.handleCRMSaveDeal)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/crm/deals/{id}", a.handleCRMDeleteDeal)

	mux.HandleFunc("GET /api/v1/spaces/{key}/crm/activities", a.handleCRMListActivities)
	mux.HandleFunc("POST /api/v1/spaces/{key}/crm/activities", a.handleCRMSaveActivity)
	mux.HandleFunc("PATCH /api/v1/spaces/{key}/crm/activities/{id}", a.handleCRMSaveActivity)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/crm/activities/{id}", a.handleCRMDeleteActivity)
}

// loadCRM finds the CRM space in the path and writes 401, 403 or 404
// unless the caller may do the action there (authz.RequireCRM). Spaces of
// other types have no CRM and answer 404.
func (a *api) loadCRM(w http.ResponseWriter, r *http.Request, action authz.CRMAction) (auth.Principal, spaces.Space, bool) {
	p, s, role, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return p, s, false
	}
	if s.Type != authz.CRMSpaceType {
		a.fail(w, r, crm.ErrNotFound)
		return p, s, false
	}
	if err := authz.RequireCRM(role, action); err != nil {
		if s.ArchivedAt != nil && role.Allows(authz.ViewSpace) {
			httpx.WriteError(w, http.StatusForbidden, "archived", s.Key+" is archived and read-only; restore it to make changes")
			return p, s, false
		}
		a.fail(w, r, err)
		return p, s, false
	}
	return p, s, true
}

// handleCRMUsers lists the members of the CRM space, for owner pickers.
func (a *api) handleCRMUsers(w http.ResponseWriter, r *http.Request) {
	_, s, ok := a.loadCRM(w, r, authz.CRMView)
	if !ok {
		return
	}
	users, err := crm.Users(r.Context(), a.pool, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"users": nonNil(users)})
}

func (a *api) handleCRMStages(w http.ResponseWriter, r *http.Request) {
	_, sp, ok := a.loadCRM(w, r, authz.CRMView)
	if !ok {
		return
	}
	list, err := crm.ListStages(r.Context(), a.pool, sp.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"stages": nonNil(list)})
}

func (a *api) handleCRMCreateStage(w http.ResponseWriter, r *http.Request) {
	_, sp, ok := a.loadCRM(w, r, authz.CRMPipeline)
	if !ok {
		return
	}
	var in crm.StageInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var s crm.Stage
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		s, err = crm.CreateStage(r.Context(), tx, sp.ID, in)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, s)
}

func (a *api) handleCRMUpdateStage(w http.ResponseWriter, r *http.Request) {
	_, sp, ok := a.loadCRM(w, r, authz.CRMPipeline)
	if !ok {
		return
	}
	var in crm.StageInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var s crm.Stage
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		s, err = crm.UpdateStage(r.Context(), tx, sp.ID, r.PathValue("id"), in)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, s)
}

func (a *api) handleCRMDeleteStage(w http.ResponseWriter, r *http.Request) {
	a.crmDelete(w, r, authz.CRMPipeline, crm.DeleteStage)
}

// crmDelete runs del on the path id for callers who may do the action.
func (a *api) crmDelete(w http.ResponseWriter, r *http.Request, action authz.CRMAction, del func(ctx context.Context, tx crm.DB, spaceID, id string) error) {
	_, sp, ok := a.loadCRM(w, r, action)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return del(r.Context(), tx, sp.ID, r.PathValue("id"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// crmSave decodes an input, saves it in a transaction and writes the
// result: 201 for a POST, 200 for a PATCH.
func crmSave[In, Out any](a *api, w http.ResponseWriter, r *http.Request, save func(ctx context.Context, tx crm.DB, spaceID, id string, in In, actor string) (Out, error)) {
	p, sp, ok := a.loadCRM(w, r, authz.CRMEdit)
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
		out, err = save(r.Context(), tx, sp.ID, id, in, p.User.ID)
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
func crmGet[Out any](a *api, w http.ResponseWriter, r *http.Request, get func(ctx context.Context, db crm.DB, spaceID, id string) (Out, error)) {
	_, sp, ok := a.loadCRM(w, r, authz.CRMView)
	if !ok {
		return
	}
	out, err := get(r.Context(), a.pool, sp.ID, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (a *api) handleCRMListOrgs(w http.ResponseWriter, r *http.Request) {
	_, sp, ok := a.loadCRM(w, r, authz.CRMView)
	if !ok {
		return
	}
	list, err := crm.ListOrganizations(r.Context(), a.pool, sp.ID, r.URL.Query().Get("q"))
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
	a.crmDelete(w, r, authz.CRMDelete, crm.DeleteOrganization)
}

func (a *api) handleCRMListContacts(w http.ResponseWriter, r *http.Request) {
	_, sp, ok := a.loadCRM(w, r, authz.CRMView)
	if !ok {
		return
	}
	q := r.URL.Query()
	list, err := crm.ListContacts(r.Context(), a.pool, sp.ID, q.Get("q"), q.Get("organization"))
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
	a.crmDelete(w, r, authz.CRMDelete, crm.DeleteContact)
}

// handleCRMPreviewErasure says what erasing a contact would remove.
func (a *api) handleCRMPreviewErasure(w http.ResponseWriter, r *http.Request) {
	_, sp, ok := a.loadCRM(w, r, authz.CRMErase)
	if !ok {
		return
	}
	counts, err := crm.PreviewErasure(r.Context(), a.pool, sp.ID, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, counts)
}

// handleCRMEraseContact erases a contact's personal data under a case
// reference. When the request is tracked as an item, such as a data
// subject request in a PIMS space, the caller must be able to edit it, and
// it gets a comment saying what was erased (without naming the person).
func (a *api) handleCRMEraseContact(w http.ResponseWriter, r *http.Request) {
	p, sp, ok := a.loadCRM(w, r, authz.CRMErase)
	if !ok {
		return
	}
	var in struct {
		CaseReference string `json:"caseReference"`
		RequestItem   string `json:"requestItem"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var e crm.Erasure
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var req *items.Opened
		if key := strings.ToUpper(strings.TrimSpace(in.RequestItem)); key != "" {
			o, err := items.As(p).Open(r.Context(), tx, key)
			if errors.Is(err, identity.ErrNotFound) {
				return fmt.Errorf("%w: request item %s not found", identity.ErrInvalid, key)
			}
			if err != nil {
				return err
			}
			if !o.CanEdit() {
				return fmt.Errorf("%w: you cannot edit %s", authz.ErrDenied, key)
			}
			req = &o
		}
		input := crm.ErasureInput{CaseReference: in.CaseReference}
		if req != nil {
			input.RequestItemID = req.Item.ID
		}
		var err error
		if e, err = crm.EraseContact(r.Context(), tx, sp.ID, r.PathValue("id"), input, p.User.ID); err != nil {
			return err
		}
		if req == nil {
			return nil
		}
		_, err = req.Comment(r.Context(), tx, erasureComment(sp.Key, e))
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, e)
}

// erasureComment is the note left on the request item. It names the case
// and the counts, never the person.
func erasureComment(spaceKey string, e crm.Erasure) json.RawMessage {
	lines := []string{
		fmt.Sprintf("Personal data erased from the CRM in %s (case %s).", spaceKey, e.CaseReference),
		fmt.Sprintf("The contact was deleted with %d activities only about them. %d links from deals and shared activities were removed, "+
			"%d texts had the name, email or phone blanked and %d audit entries were redacted.",
			e.ActivitiesDeleted, e.LinksRemoved, e.TextsScrubbed, e.AuditEntriesRedacted),
	}
	var paras []any
	for _, l := range lines {
		paras = append(paras, map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": l}}})
	}
	b, _ := json.Marshal(map[string]any{"type": "doc", "content": paras})
	return b
}

// handleCRMListErasures lists the space's erasures for its admins.
func (a *api) handleCRMListErasures(w http.ResponseWriter, r *http.Request) {
	_, sp, ok := a.loadCRM(w, r, authz.CRMErase)
	if !ok {
		return
	}
	list, err := crm.ListErasures(r.Context(), a.pool, sp.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"erasures": nonNil(list)})
}

func (a *api) handleCRMListDeals(w http.ResponseWriter, r *http.Request) {
	p, sp, ok := a.loadCRM(w, r, authz.CRMView)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := crm.DealFilter{Status: q.Get("status"), StageID: q.Get("stage"), OrganizationID: q.Get("organization"),
		ContactID: q.Get("contact"), OwnerID: q.Get("owner"), Q: q.Get("q")}
	if f.OwnerID == "me" {
		f.OwnerID = p.User.ID
	}
	list, err := crm.ListDeals(r.Context(), a.pool, sp.ID, f)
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
	a.crmDelete(w, r, authz.CRMDelete, crm.DeleteDeal)
}

func (a *api) handleCRMListActivities(w http.ResponseWriter, r *http.Request) {
	p, sp, ok := a.loadCRM(w, r, authz.CRMView)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := crm.ActivityFilter{DealID: q.Get("deal"), ContactID: q.Get("contact"), OrganizationID: q.Get("organization"),
		OwnerID: q.Get("owner"), OpenOnly: q.Get("open") == "true"}
	if f.OwnerID == "me" {
		f.OwnerID = p.User.ID
	}
	list, err := crm.ListActivities(r.Context(), a.pool, sp.ID, f)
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
	a.crmDelete(w, r, authz.CRMEdit, crm.DeleteActivity)
}
