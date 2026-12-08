package server

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/views"
)

func (a *api) itemRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/spaces/{key}/workflows", a.handleListWorkflows)
	mux.HandleFunc("POST /api/v1/spaces/{key}/workflows", a.handleCreateWorkflow)
	mux.HandleFunc("PUT /api/v1/spaces/{key}/workflows/{id}", a.handleUpdateWorkflow)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/workflows/{id}", a.handleDeleteWorkflow)
	mux.HandleFunc("GET /api/v1/spaces/{key}/item-types", a.handleListTypes)
	mux.HandleFunc("POST /api/v1/spaces/{key}/item-types", a.handleCreateType)
	mux.HandleFunc("PUT /api/v1/spaces/{key}/item-types/{type}", a.handleUpdateType)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/item-types/{type}", a.handleDeleteType)
	mux.HandleFunc("GET /api/v1/spaces/{key}/items", a.handleQueryItems)
	mux.HandleFunc("POST /api/v1/spaces/{key}/items", a.handleCreateItem)
	mux.HandleFunc("GET /api/v1/items", a.handleQueryItems)
	mux.HandleFunc("GET /api/v1/items/stats", a.handleItemStats)
	mux.HandleFunc("GET /api/v1/spaces/{key}/items/stats", a.handleItemStats)
	mux.HandleFunc("GET /api/v1/items/{item}", a.handleGetItem)
	mux.HandleFunc("PATCH /api/v1/items/{item}", a.handleUpdateItem)
	mux.HandleFunc("DELETE /api/v1/items/{item}", a.handleDeleteItem)
	mux.HandleFunc("POST /api/v1/items/{item}/transition", a.handleTransitionItem)
	mux.HandleFunc("GET /api/v1/items/{item}/history", a.handleItemHistory)
	mux.HandleFunc("GET /api/v1/items/{item}/comments", a.handleListComments)
	mux.HandleFunc("POST /api/v1/items/{item}/comments", a.handleAddComment)
	mux.HandleFunc("PUT /api/v1/items/{item}/comments/{id}", a.handleUpdateComment)
	mux.HandleFunc("DELETE /api/v1/items/{item}/comments/{id}", a.handleDeleteComment)
	mux.HandleFunc("POST /api/v1/items/{item}/links", a.handleAddLink)
	mux.HandleFunc("DELETE /api/v1/items/{item}/links/{id}", a.handleRemoveLink)
}

// ---- workflows and item types (space admins change them) ----

func (a *api) handleListWorkflows(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	list, err := items.ListWorkflows(r.Context(), a.pool, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"workflows": nonNil(list)})
}

func (a *api) handleCreateWorkflow(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	var body items.Workflow
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var out items.Workflow
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		out, err = items.CreateWorkflow(r.Context(), tx, s.ID, body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

// workflowInSpace returns ErrNotFound unless the workflow belongs to the space.
func (a *api) workflowInSpace(r *http.Request, spaceID string) error {
	wf, err := items.GetWorkflow(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		return err
	}
	if wf.SpaceID != spaceID {
		return identity.ErrNotFound
	}
	return nil
}

func (a *api) handleUpdateWorkflow(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	var body items.Workflow
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if err := a.workflowInSpace(r, s.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	var out items.Workflow
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		out, err = items.UpdateWorkflow(r.Context(), tx, r.PathValue("id"), body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (a *api) handleDeleteWorkflow(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	if err := a.workflowInSpace(r, s.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return items.DeleteWorkflow(r.Context(), tx, r.PathValue("id"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleListTypes(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	list, err := items.ListTypes(r.Context(), a.pool, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"itemTypes": nonNil(list)})
}

func (a *api) handleCreateType(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	var body items.ItemType
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var out items.ItemType
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		out, err = items.CreateType(r.Context(), tx, s.ID, body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (a *api) handleUpdateType(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	var body items.ItemType
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var out items.ItemType
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		out, err = items.UpdateType(r.Context(), tx, s.ID, r.PathValue("type"), body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (a *api) handleDeleteType(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return items.DeleteType(r.Context(), tx, s.ID, r.PathValue("type"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- items ----

// handleQueryItems runs a query over the items the caller can see, in one
// space (/spaces/{key}/items) or all spaces (/items).
func (a *api) handleQueryItems(w http.ResponseWriter, r *http.Request) {
	_, list, truncated, ok := a.queryItems(w, r, "", items.DefaultLimit)
	if !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": list, "truncated": truncated})
}

// queryItems runs the q parameter over the items the caller can see, in the
// space named by the path or the space parameter, or in all spaces. extra is
// an SQL condition on i (items) that takes no arguments. On failure it has
// written the response.
func (a *api) queryItems(w http.ResponseWriter, r *http.Request, extra string, limit int) (auth.Principal, []items.Item, bool, bool) {
	p, q, ok := a.itemQuery(w, r, extra)
	if !ok {
		return p, nil, false, false
	}
	q.Limit = limit
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "limit must be a positive number")
			return p, nil, false, false
		}
		q.Limit = n
	}
	list, truncated, err := items.As(p).List(r.Context(), a.pool, q)
	if err != nil {
		a.failQuery(w, r, err)
		return p, nil, false, false
	}
	return p, list, truncated, true
}

// itemQuery resolves the space (path key or space parameter, else all
// spaces) and the q parameter. On failure it has written the response.
func (a *api) itemQuery(w http.ResponseWriter, r *http.Request, extra string) (auth.Principal, items.Query, bool) {
	q := items.Query{Text: r.URL.Query().Get("q"), Extra: extra}
	if r.PathValue("key") != "" || r.URL.Query().Get("space") != "" {
		if r.PathValue("key") == "" {
			r.SetPathValue("key", r.URL.Query().Get("space"))
		}
		p, sp, _, ok := a.loadSpace(w, r, authz.ViewSpace)
		q.SpaceID = sp.ID
		return p, q, ok
	}
	p, ok := requireUser(w, r)
	return p, q, ok
}

// failQuery writes a query that does not parse as 400 invalid_query.
func (a *api) failQuery(w http.ResponseWriter, r *http.Request, err error) {
	if items.IsQueryError(err) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_query", err.Error())
		return
	}
	a.fail(w, r, err)
}

func (a *api) handleCreateItem(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.EditContent)
	if !ok {
		return
	}
	var body items.New
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var it items.Item
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		it, err = items.As(p).Create(r.Context(), tx, s.ID, body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, it)
}

// openItem opens the item in the {item} path value (a key such as
// ISMS-12) for the caller. Items the caller cannot view are reported as
// not found. Changes go through the returned items.Opened, which checks
// that the caller may edit.
func (a *api) openItem(w http.ResponseWriter, r *http.Request) (auth.Principal, items.Opened, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, items.Opened{}, false
	}
	o, err := items.As(p).Open(r.Context(), a.pool, r.PathValue("item"))
	if err != nil {
		a.fail(w, r, err)
		return p, o, false
	}
	return p, o, true
}

// loadItem is openItem for handlers outside the item core: it also
// requires the caller's space role to allow action.
func (a *api) loadItem(w http.ResponseWriter, r *http.Request, action authz.Action) (auth.Principal, items.Item, authz.Role, bool) {
	p, o, ok := a.openItem(w, r)
	if !ok {
		return p, o.Item, o.Role, false
	}
	if !o.Role.Allows(action) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "you cannot edit items in "+o.Item.SpaceKey)
		return p, o.Item, o.Role, false
	}
	return p, o.Item, o.Role, true
}

func (a *api) handleGetItem(w http.ResponseWriter, r *http.Request) {
	p, it, role, ok := a.loadItem(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	a.writeItem(w, r, p, it.ID, role)
}

func (a *api) writeItem(w http.ResponseWriter, r *http.Request, p auth.Principal, id string, role authz.Role) {
	v, err := views.Item(r.Context(), a.pool, p, id, role)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (a *api) handleUpdateItem(w http.ResponseWriter, r *http.Request) {
	p, o, ok := a.openItem(w, r)
	if !ok {
		return
	}
	var patch items.Patch
	if !httpx.DecodeJSON(w, r, &patch) {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		_, err := o.Update(r.Context(), tx, patch)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeItem(w, r, p, o.Item.ID, o.Role)
}

func (a *api) handleDeleteItem(w http.ResponseWriter, r *http.Request) {
	_, o, ok := a.openItem(w, r)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error { return o.Delete(r.Context(), tx) }); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleTransitionItem moves an item to a status and, optionally, between
// two neighbours in the target column (board drag and drop).
func (a *api) handleTransitionItem(w http.ResponseWriter, r *http.Request) {
	p, o, ok := a.openItem(w, r)
	if !ok {
		return
	}
	var body struct {
		Status string `json:"status"`
		After  string `json:"after"`
		Before string `json:"before"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if body.Status != "" {
			if _, err := o.Move(r.Context(), tx, body.Status); err != nil {
				return err
			}
		}
		return o.Rank(r.Context(), tx, body.After, body.Before)
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeItem(w, r, p, o.Item.ID, o.Role)
}

func (a *api) handleItemHistory(w http.ResponseWriter, r *http.Request) {
	_, o, ok := a.openItem(w, r)
	if !ok {
		return
	}
	list, err := o.History(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"history": nonNil(list)})
}

func (a *api) handleListComments(w http.ResponseWriter, r *http.Request) {
	_, it, _, ok := a.loadItem(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	list, err := items.Comments(r.Context(), a.pool, it.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"comments": nonNil(list)})
}

type commentBody struct {
	Body json.RawMessage `json:"body"`
}

func (a *api) handleAddComment(w http.ResponseWriter, r *http.Request) {
	_, o, ok := a.openItem(w, r)
	if !ok {
		return
	}
	var body commentBody
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var c items.Comment
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		c, err = o.Comment(r.Context(), tx, body.Body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, c)
}

// mayChangeComment allows the author, or a space admin for deletes.
func (a *api) mayChangeComment(w http.ResponseWriter, r *http.Request, p auth.Principal, it items.Item, role authz.Role, adminOK bool) bool {
	author, err := items.CommentAuthor(r.Context(), a.pool, it.ID, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return false
	}
	if author == p.User.ID || (adminOK && role.Allows(authz.AdminSpace)) {
		return true
	}
	httpx.WriteError(w, http.StatusForbidden, "forbidden", "only the author can change this comment")
	return false
}

func (a *api) handleUpdateComment(w http.ResponseWriter, r *http.Request) {
	p, it, role, ok := a.loadItem(w, r, authz.EditContent)
	if !ok {
		return
	}
	var body commentBody
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if !a.mayChangeComment(w, r, p, it, role, false) {
		return
	}
	var c items.Comment
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		c, err = items.UpdateComment(r.Context(), tx, it, r.PathValue("id"), body.Body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (a *api) handleDeleteComment(w http.ResponseWriter, r *http.Request) {
	p, it, role, ok := a.loadItem(w, r, authz.EditContent)
	if !ok {
		return
	}
	if !a.mayChangeComment(w, r, p, it, role, true) {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return items.DeleteComment(r.Context(), tx, it, r.PathValue("id"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleAddLink(w http.ResponseWriter, r *http.Request) {
	p, o, ok := a.openItem(w, r)
	if !ok {
		return
	}
	var body struct {
		Type   string `json:"type"`
		Target string `json:"target"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		_, err := o.Link(r.Context(), tx, body.Type, body.Target)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeItem(w, r, p, o.Item.ID, o.Role)
}

func (a *api) handleRemoveLink(w http.ResponseWriter, r *http.Request) {
	p, o, ok := a.openItem(w, r)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return o.Unlink(r.Context(), tx, r.PathValue("id"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeItem(w, r, p, o.Item.ID, o.Role)
}
