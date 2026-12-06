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

// Page approval (G-12).

func (a *api) approvalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PUT /api/v1/pages/{id}/approval", a.handleSetApproval)
	mux.HandleFunc("GET /api/v1/pages/{id}/draft", a.handleGetDraft)
	mux.HandleFunc("DELETE /api/v1/pages/{id}/draft", a.handleDiscardDraft)
	mux.HandleFunc("POST /api/v1/pages/{id}/draft/approve", a.handleApproveDraft)
	mux.HandleFunc("POST /api/v1/pages/{id}/draft/reject", a.handleRejectDraft)
	mux.HandleFunc("GET /api/v1/approvals", a.handleMyApprovals)
}

// saveOrSubmit publishes an edit, or saves it as a draft for approval when
// the page requires approval.
func (a *api) saveOrSubmit(r *http.Request, tx pgx.Tx, id, userID string, e pages.Edit) error {
	ctx := r.Context()
	approval, err := pages.RequiresApproval(ctx, tx, id)
	if err != nil {
		return err
	}
	if !approval {
		_, err := pages.Update(ctx, tx, id, userID, e)
		return err
	}
	pg, err := pages.Get(ctx, tx, id)
	if err != nil {
		return err
	}
	_, err = pages.SubmitDraft(ctx, tx, pg, userID, e)
	return err
}

func (a *api) approvalView(r *http.Request, pg pages.Page, acc authz.PageAccess) (pageApproval, error) {
	var v pageApproval
	var err error
	if v.Approval, err = pages.GetApproval(r.Context(), a.pool, pg); err != nil {
		return v, err
	}
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		return v, nil
	}
	v.CanManage = acc.CanEdit && (acc.SpaceRole >= authz.RoleAdmin || p.User.IsAdmin())
	if v.CanApprove, err = pages.CanApprove(r.Context(), a.pool, pg, p.User.ID, p.User.IsAdmin()); err != nil {
		return v, err
	}
	v.CanApprove = v.CanApprove && !acc.Archived // archived spaces are read-only
	// Only those who edit or approve see that a draft exists.
	if !acc.CanEdit && !v.CanApprove {
		v.Draft = nil
	}
	return v, nil
}

func (a *api) loadApprovalPage(w http.ResponseWriter, r *http.Request) (auth.Principal, pages.Page, authz.PageAccess, pageApproval, bool) {
	p, acc, ok := a.loadPage(w, r, false)
	if !ok {
		return p, pages.Page{}, acc, pageApproval{}, false
	}
	pg, err := pages.Get(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return p, pg, acc, pageApproval{}, false
	}
	v, err := a.approvalView(r, pg, acc)
	if err != nil {
		a.fail(w, r, err)
		return p, pg, acc, v, false
	}
	return p, pg, acc, v, true
}

func (a *api) handleSetApproval(w http.ResponseWriter, r *http.Request) {
	_, pg, acc, v, ok := a.loadApprovalPage(w, r)
	if !ok {
		return
	}
	if !v.CanManage {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "only space admins can change approval settings")
		return
	}
	var body struct {
		Required  bool              `json:"required"`
		Approvers []pages.Principal `json:"approvers"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return pages.SetApproval(r.Context(), tx, pg, body.Required, body.Approvers)
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writePage(w, r, pg.ID, acc)
}

func (a *api) handleGetDraft(w http.ResponseWriter, r *http.Request) {
	_, pg, acc, v, ok := a.loadApprovalPage(w, r)
	if !ok {
		return
	}
	if !acc.CanEdit && !v.CanApprove {
		a.fail(w, r, authz.ErrForbidden)
		return
	}
	d, err := pages.GetDraft(r.Context(), a.pool, pg.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

func (a *api) handleDiscardDraft(w http.ResponseWriter, r *http.Request) {
	p, pg, acc, v, ok := a.loadApprovalPage(w, r)
	if !ok {
		return
	}
	mine := v.Draft != nil && v.Draft.AuthorID != nil && *v.Draft.AuthorID == p.User.ID
	if !(acc.CanEdit && mine) && !v.CanManage {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "only the author or a space admin can discard these changes")
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error { return pages.DiscardDraft(r.Context(), tx, pg) }); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writePage(w, r, pg.ID, acc)
}

type decisionBody struct {
	Comment string `json:"comment"`
}

func (a *api) handleApproveDraft(w http.ResponseWriter, r *http.Request) {
	p, pg, acc, v, ok := a.loadApprovalPage(w, r)
	if !ok {
		return
	}
	if !v.CanApprove {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "you are not an approver of this page")
		return
	}
	var body decisionBody
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		_, err := pages.Approve(r.Context(), tx, pg, p.User.ID, body.Comment)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writePage(w, r, pg.ID, acc)
}

func (a *api) handleRejectDraft(w http.ResponseWriter, r *http.Request) {
	p, pg, acc, v, ok := a.loadApprovalPage(w, r)
	if !ok {
		return
	}
	if !v.CanApprove {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "you are not an approver of this page")
		return
	}
	var body decisionBody
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return pages.Reject(r.Context(), tx, pg, p.User.ID, body.Comment)
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writePage(w, r, pg.ID, acc)
}

// handleMyApprovals lists changes waiting for the caller's approval.
func (a *api) handleMyApprovals(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	rows, err := a.pool.Query(r.Context(), `SELECT page_id::text FROM page_drafts WHERE state = 'pending'`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		a.fail(w, r, err)
		return
	}
	visible, err := authz.VisiblePages(r.Context(), a.pool, p, ids)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var seen []string
	for _, id := range ids {
		if visible[id] {
			seen = append(seen, id)
		}
	}
	list, err := pages.PendingFor(r.Context(), a.pool, seen, p.User.ID, p.User.IsAdmin())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"approvals": list})
}
