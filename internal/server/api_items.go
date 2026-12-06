package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/controls"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/query"
	"github.com/clbi/prowiki/internal/risks"
	"github.com/clbi/prowiki/internal/support"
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

const (
	defaultItemLimit = 200
	maxItemLimit     = 1000
)

// handleQueryItems runs a query over the items the caller can see, in one
// space (/spaces/{key}/items) or all spaces (/items).
func (a *api) handleQueryItems(w http.ResponseWriter, r *http.Request) {
	_, list, truncated, ok := a.queryItems(w, r, "", defaultItemLimit)
	if !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": nonNil(list), "truncated": truncated})
}

// queryItems runs the q parameter over the items the caller can see, in the
// space named by the path or the space parameter, or in all spaces. extra is
// an SQL condition on i (items) that takes no arguments.
func (a *api) queryItems(w http.ResponseWriter, r *http.Request, extra string, limit int) (auth.Principal, []items.Item, bool, bool) {
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "limit must be a positive number")
			return auth.Principal{}, nil, false, false
		}
		limit = min(n, maxItemLimit)
	}
	sc, ok := a.itemScope(w, r, extra)
	if !ok {
		return sc.p, nil, false, false
	}
	order := sc.orderBy
	if order == "" {
		order = "i.updated_at DESC"
	}
	rows, err := a.pool.Query(r.Context(), items.SelectSQL(false)+" WHERE "+sc.where+" ORDER BY "+order+
		", i.id LIMIT "+strconv.Itoa(limit+1), sc.args...)
	if err != nil {
		a.fail(w, r, err)
		return sc.p, nil, false, false
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (items.Item, error) { return items.ScanItem(r) })
	if err != nil {
		a.fail(w, r, err)
		return sc.p, nil, false, false
	}
	truncated := len(list) > limit
	if truncated {
		list = list[:limit]
	}
	stripHidden(sc.hidden, list)
	return sc.p, list, truncated, true
}

// itemScope is the compiled q parameter together with the permission
// filter: where selects exactly the items the caller may see that match.
type itemScope struct {
	p       auth.Principal
	where   string // SQL condition on the aliases of items.SelectSQL
	args    []any
	orderBy string // from ORDER BY in the query; may be empty
	hidden  map[string]map[string]bool
}

// itemScope resolves the space (path key or space parameter, else all
// spaces), the caller and the q parameter. On failure it has written the
// response.
func (a *api) itemScope(w http.ResponseWriter, r *http.Request, extra string) (itemScope, bool) {
	var sc itemScope
	var spaceID string
	if r.PathValue("key") != "" || r.URL.Query().Get("space") != "" {
		if r.PathValue("key") == "" {
			r.SetPathValue("key", r.URL.Query().Get("space"))
		}
		pr, sp, _, ok := a.loadSpace(w, r, authz.ViewSpace)
		if !ok {
			return sc, false
		}
		sc.p, spaceID = pr, sp.ID
	} else {
		var ok bool
		if sc.p, ok = requireUser(w, r); !ok {
			return sc, false
		}
	}
	filter, args := authz.ItemFilter(sc.p, "i", "s", 0)
	where := "i.deleted_at IS NULL AND " + filter
	if spaceID == "" {
		where += " AND " + authz.ActiveSpace("s")
	} else {
		args = append(args, spaceID)
		where += fmt.Sprintf(" AND i.space_id = $%d", len(args))
	}
	if extra != "" {
		where += " AND (" + extra + ")"
	}
	hidden, err := authz.HiddenFields(r.Context(), a.pool, sc.p)
	if err != nil {
		a.fail(w, r, err)
		return sc, false
	}
	q, err := query.Compile(r.URL.Query().Get("q"), query.Env{UserID: sc.p.User.ID, Now: time.Now(), ArgOffset: len(args), HiddenFields: byFieldKey(hidden)})
	if err != nil {
		var qe *query.Error
		if errors.As(err, &qe) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_query", qe.Error())
			return sc, false
		}
		a.fail(w, r, err)
		return sc, false
	}
	sc.where = where + " AND (" + q.Where + ")"
	sc.args = append(args, q.Args...)
	sc.orderBy = q.OrderBy
	sc.hidden = hidden
	return sc, true
}

// byFieldKey turns authz.HiddenFields (type id to field keys) into field key
// to type ids, as query.Env wants it.
func byFieldKey(hidden map[string]map[string]bool) map[string][]string {
	out := map[string][]string{}
	for typeID, keys := range hidden {
		for k := range keys {
			out[k] = append(out[k], typeID)
		}
	}
	return out
}

// stripHidden removes custom field values the caller may not see.
func stripHidden(hidden map[string]map[string]bool, list []items.Item) {
	for i := range list {
		keys := hidden[list[i].TypeID]
		if len(keys) == 0 || len(list[i].Fields) == 0 {
			continue
		}
		kept := map[string]any{}
		for k, v := range list[i].Fields {
			if !keys[k] {
				kept[k] = v
			}
		}
		list[i].Fields = kept
	}
}

// checkFieldAccess rejects changes to custom fields hidden from the caller.
func checkFieldAccess(hidden map[string]map[string]bool, typeID string, fields map[string]json.RawMessage) error {
	for k := range fields {
		if hidden[typeID][k] {
			return fmt.Errorf("%w: you cannot change the field %q", identity.ErrInvalid, k)
		}
	}
	return nil
}

func (a *api) handleCreateItem(w http.ResponseWriter, r *http.Request) {
	p, s, role, ok := a.loadSpace(w, r, authz.EditContent)
	if !ok {
		return
	}
	var body items.New
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if body.Type != "" {
		typ, err := items.GetType(r.Context(), a.pool, s.ID, body.Type)
		if err == nil {
			var allowed bool
			if allowed, err = authz.CanUseType(r.Context(), a.pool, p, role, typ.ID); err == nil && !allowed {
				err = fmt.Errorf("%w: you cannot create %s items in this space", identity.ErrInvalid, typ.Name)
			}
		}
		if err == nil {
			var hidden map[string]map[string]bool
			if hidden, err = authz.HiddenFields(r.Context(), a.pool, p); err == nil {
				err = checkFieldAccess(hidden, typ.ID, body.Fields)
			}
		}
		if err != nil && !errors.Is(err, identity.ErrNotFound) {
			a.fail(w, r, err)
			return
		}
	}
	var it items.Item
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		it, err = items.Create(r.Context(), tx, s.ID, p.User.ID, body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, it)
}

// loadItem finds the item in the {item} path value (a key such as ISMS-12)
// and checks the caller's role in its space. Items the caller cannot view
// are reported as not found.
func (a *api) loadItem(w http.ResponseWriter, r *http.Request, action authz.Action) (auth.Principal, items.Item, authz.Role, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, items.Item{}, authz.RoleNone, false
	}
	it, err := items.GetByKey(r.Context(), a.pool, r.PathValue("item"))
	if err != nil {
		a.fail(w, r, err)
		return p, it, authz.RoleNone, false
	}
	role, err := authz.SpaceRole(r.Context(), a.pool, p, it.SpaceID)
	if err != nil {
		a.fail(w, r, err)
		return p, it, role, false
	}
	if !role.Allows(authz.ViewSpace) {
		a.fail(w, r, authz.ErrForbidden)
		return p, it, role, false
	}
	if visible, err := authz.CanViewItem(r.Context(), a.pool, p, it.ID); err != nil || !visible {
		if err == nil {
			err = authz.ErrForbidden
		}
		a.fail(w, r, err)
		return p, it, role, false
	}
	if !role.Allows(action) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "you cannot edit items in "+it.SpaceKey)
		return p, it, role, false
	}
	return p, it, role, true
}

type nextStatus struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Label    string `json:"label"`
}

type itemView struct {
	Item        items.Item     `json:"item"`
	Type        items.ItemType `json:"type"`
	Statuses    []items.Status `json:"statuses"`
	Transitions []nextStatus   `json:"transitions"`
	Children    []items.Item   `json:"children"`
	Links       []items.Link   `json:"links"`
	CanEdit     bool           `json:"canEdit"`
	MyRole      authz.Role     `json:"myRole"`
	// Users referred to by user-type custom fields, by id.
	FieldUsers map[string]*items.UserRef `json:"fieldUsers"`
	// Links to GitLab branches, merge requests, commits and pipelines.
	ExternalLinks []items.ExternalLink `json:"externalLinks"`
	// Whether the caller watches the item, and how many users do.
	Watching bool `json:"watching"`
	Watchers int  `json:"watchers"`
	// Risk assessment, for items of risk types.
	Risk *riskView `json:"risk,omitempty"`
	// Controls linked to the item (mitigating a risk, or with the item as evidence).
	Controls []controls.ControlRef `json:"controls"`
	// Restricted is set when the item or its type is limited to some users and groups.
	Restricted bool `json:"restricted"`
	// Support is set for support tickets: the item shows its email conversation.
	Support bool `json:"support"`
}

func (a *api) handleGetItem(w http.ResponseWriter, r *http.Request) {
	p, it, role, ok := a.loadItem(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	a.writeItem(w, r, p, it.ID, role)
}

func (a *api) writeItem(w http.ResponseWriter, r *http.Request, p auth.Principal, id string, role authz.Role) {
	ctx := r.Context()
	it, err := items.Get(ctx, a.pool, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	typ, err := items.GetType(ctx, a.pool, it.SpaceID, it.TypeID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	wf, err := items.GetWorkflow(ctx, a.pool, typ.WorkflowID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	next := []nextStatus{}
	for _, s := range wf.Statuses {
		if s.ID == it.StatusID {
			continue
		}
		if t, ok := wf.Allowed(it.StatusName, s.Name); ok {
			label := t.Name
			if label == "" {
				label = s.Name
			}
			next = append(next, nextStatus{ID: s.ID, Name: s.Name, Category: s.Category, Label: label})
		}
	}
	childFilter, childArgs := authz.ItemFilter(p, "i", "s", 1)
	children, err := items.Children(ctx, a.pool, it.ID, childFilter, childArgs)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	filter, args := authz.ItemFilter(p, "o", "s", 1)
	links, err := items.Links(ctx, a.pool, it.ID, filter, args)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	fieldUsers, err := items.FieldUsers(ctx, a.pool, typ, it)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	external, err := items.ExternalLinks(ctx, a.pool, it.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	watching, watchers, err := items.Watching(ctx, a.pool, it, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var risk *riskView
	if typ.Risk {
		m, err := risks.GetMatrix(ctx, a.pool)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		rk, err := risks.Get(ctx, a.pool, m, it.ID)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		v := a.riskView(r, role, m, rk)
		risk = &v
	}
	ctrlFilter, ctrlArgs := authz.SpaceFilter(p, "s", 0)
	linkedControls, err := controls.ForItem(ctx, a.pool, it.ID, ctrlFilter, ctrlArgs)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	hidden, err := authz.HiddenFields(ctx, a.pool, p)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var restricted bool
	if err := a.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM item_restrictions WHERE item_id = $1 OR type_id = $2)`, it.ID, it.TypeID).Scan(&restricted); err != nil {
		a.fail(w, r, err)
		return
	}
	isSupport, err := support.IsSupportItem(ctx, a.pool, it)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	one := []items.Item{it}
	stripHidden(hidden, one)
	it = one[0]
	stripHidden(hidden, children)
	if keys := hidden[typ.ID]; len(keys) > 0 {
		defs := []items.FieldDef{}
		for _, f := range typ.Fields {
			if !keys[f.Key] {
				defs = append(defs, f)
			}
		}
		typ.Fields = defs
		if fieldUsers, err = items.FieldUsers(ctx, a.pool, typ, it); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	httpx.WriteJSON(w, http.StatusOK, itemView{
		Watching: watching, Watchers: watchers, Risk: risk, Controls: nonNil(linkedControls), Restricted: restricted, Support: isSupport,
		Item: it, Type: typ, Statuses: wf.Statuses, Transitions: next,
		Children: nonNil(children), Links: nonNil(links),
		CanEdit: role.Allows(authz.EditContent), MyRole: role, FieldUsers: fieldUsers, ExternalLinks: nonNil(external),
	})
}

func (a *api) handleUpdateItem(w http.ResponseWriter, r *http.Request) {
	p, it, role, ok := a.loadItem(w, r, authz.EditContent)
	if !ok {
		return
	}
	var patch items.Patch
	if !httpx.DecodeJSON(w, r, &patch) {
		return
	}
	if raw, ok := patch["fields"]; ok {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		hidden, err := authz.HiddenFields(r.Context(), a.pool, p)
		if err == nil {
			err = checkFieldAccess(hidden, it.TypeID, fields)
		}
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		_, err := items.Update(r.Context(), tx, it.ID, patch)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeItem(w, r, p, it.ID, role)
}

func (a *api) handleDeleteItem(w http.ResponseWriter, r *http.Request) {
	_, it, _, ok := a.loadItem(w, r, authz.EditContent)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error { return items.Delete(r.Context(), tx, it.ID) }); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleTransitionItem moves an item to a status and, optionally, between
// two neighbours in the target column (board drag and drop).
func (a *api) handleTransitionItem(w http.ResponseWriter, r *http.Request) {
	p, it, role, ok := a.loadItem(w, r, authz.EditContent)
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
			if _, err := items.Move(r.Context(), tx, it.ID, body.Status, role); err != nil {
				return err
			}
		}
		return items.Rank(r.Context(), tx, it.ID, body.After, body.Before)
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeItem(w, r, p, it.ID, role)
}

func (a *api) handleItemHistory(w http.ResponseWriter, r *http.Request) {
	p, it, _, ok := a.loadItem(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	list, err := items.History(r.Context(), a.pool, it.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	hidden, err := authz.HiddenFields(r.Context(), a.pool, p)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if keys := hidden[it.TypeID]; len(keys) > 0 {
		kept := list[:0]
		for _, h := range list {
			changes := h.Changes[:0]
			for _, c := range h.Changes {
				if k, ok := strings.CutPrefix(c.Field, "fields."); !ok || !keys[k] {
					changes = append(changes, c)
				}
			}
			if h.Changes = changes; len(changes) > 0 {
				kept = append(kept, h)
			}
		}
		list = kept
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
	p, it, _, ok := a.loadItem(w, r, authz.EditContent)
	if !ok {
		return
	}
	var body commentBody
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var c items.Comment
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		c, err = items.AddComment(r.Context(), tx, it, p.User.ID, body.Body)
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
	p, it, role, ok := a.loadItem(w, r, authz.EditContent)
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
	target, err := items.GetByKey(r.Context(), a.pool, body.Target)
	if err == nil {
		var trole authz.Role
		if trole, err = authz.SpaceRole(r.Context(), a.pool, p, target.SpaceID); err == nil && !trole.Allows(authz.ViewSpace) {
			err = identity.ErrNotFound
		}
		if err == nil {
			if ok, verr := authz.CanViewItem(r.Context(), a.pool, p, target.ID); verr != nil || !ok {
				err = verr
				if err == nil {
					err = identity.ErrNotFound
				}
			}
		}
	}
	if errors.Is(err, identity.ErrNotFound) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "item "+body.Target+" not found")
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		_, err := items.AddLink(r.Context(), tx, it, target, body.Type, p.User.ID)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeItem(w, r, p, it.ID, role)
}

func (a *api) handleRemoveLink(w http.ResponseWriter, r *http.Request) {
	p, it, role, ok := a.loadItem(w, r, authz.EditContent)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return items.RemoveLink(r.Context(), tx, it, r.PathValue("id"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeItem(w, r, p, it.ID, role)
}
