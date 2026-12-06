package server

import (
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/recurrences"
	"github.com/clbi/prowiki/internal/spaces"
)

// Recurring work and the annual wheel (G-07, G-08). Editors manage a
// space's recurrences; the wheel shows what the caller can see.
func (a *api) recurrenceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/spaces/{key}/recurrences", a.handleListRecurrences)
	mux.HandleFunc("POST /api/v1/spaces/{key}/recurrences", a.handleCreateRecurrence)
	mux.HandleFunc("PUT /api/v1/recurrences/{id}", a.handleUpdateRecurrence)
	mux.HandleFunc("DELETE /api/v1/recurrences/{id}", a.handleDeleteRecurrence)
	mux.HandleFunc("POST /api/v1/recurrences/{id}/run", a.handleRunRecurrence)
	mux.HandleFunc("POST /api/v1/schedule-preview", a.handleSchedulePreview)
	mux.HandleFunc("GET /api/v1/wheel", a.handleWheel)
}

func today() time.Time { return time.Now().UTC() }

func (a *api) handleListRecurrences(w http.ResponseWriter, r *http.Request) {
	_, s, role, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	list, err := recurrences.List(r.Context(), a.pool, s.ID, today())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"recurrences": nonNil(list), "canEdit": role.Allows(authz.EditContent)})
}

func (a *api) handleCreateRecurrence(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.EditContent)
	if !ok {
		return
	}
	var in recurrences.Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var rec recurrences.Recurrence
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		rec, err = recurrences.Create(r.Context(), tx, s.ID, p.User.ID, in, today())
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	if rec.Active {
		if _, err := recurrences.RunNow(r.Context(), a.pool, rec, today()); err != nil {
			a.log.WarnContext(r.Context(), "recurrence run failed", "error", err)
		}
	}
	httpx.WriteJSON(w, http.StatusCreated, rec)
}

func (a *api) loadRecurrence(w http.ResponseWriter, r *http.Request, action authz.Action) (auth.Principal, recurrences.Recurrence, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, recurrences.Recurrence{}, false
	}
	rec, err := recurrences.Get(r.Context(), a.pool, r.PathValue("id"), today())
	if err != nil {
		a.fail(w, r, err)
		return p, rec, false
	}
	role, err := authz.SpaceRole(r.Context(), a.pool, p, rec.SpaceID)
	if err != nil {
		a.fail(w, r, err)
		return p, rec, false
	}
	if !role.Allows(authz.ViewSpace) {
		a.fail(w, r, authz.ErrForbidden)
		return p, rec, false
	}
	if !role.Allows(action) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "you do not have permission to change recurring work in "+rec.SpaceKey)
		return p, rec, false
	}
	return p, rec, true
}

func (a *api) handleUpdateRecurrence(w http.ResponseWriter, r *http.Request) {
	_, rec, ok := a.loadRecurrence(w, r, authz.EditContent)
	if !ok {
		return
	}
	var in recurrences.Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		rec, err = recurrences.Update(r.Context(), tx, rec, in, today())
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rec)
}

func (a *api) handleDeleteRecurrence(w http.ResponseWriter, r *http.Request) {
	_, rec, ok := a.loadRecurrence(w, r, authz.EditContent)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error { return recurrences.Delete(r.Context(), tx, rec) }); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleRunRecurrence(w http.ResponseWriter, r *http.Request) {
	_, rec, ok := a.loadRecurrence(w, r, authz.EditContent)
	if !ok {
		return
	}
	n, err := recurrences.RunNow(r.Context(), a.pool, rec, today())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"created": n})
}

func (a *api) handleSchedulePreview(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireUser(w, r); !ok {
		return
	}
	var body struct {
		RRule     string `json:"rrule"`
		StartDate string `json:"startDate"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	rule, err := recurrences.ParseRule(body.RRule)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}
	start, err := time.Parse(time.DateOnly, body.StartDate)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "start date must be a date like 2027-01-01")
		return
	}
	from := today()
	if start.After(from) {
		from = start
	}
	dates := []string{}
	for _, t := range rule.Between(start, from, from.AddDate(10, 0, 0), 6) {
		dates = append(dates, t.Format(time.DateOnly))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"rrule": rule.String(), "dates": dates})
}

func (a *api) handleWheel(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	year := today().Year()
	if y := r.URL.Query().Get("year"); y != "" {
		n, err := strconv.Atoi(y)
		if err != nil || n < 2000 || n > 2200 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "year must be between 2000 and 2200")
			return
		}
		year = n
	}
	spaceID := ""
	if key := r.URL.Query().Get("space"); key != "" {
		s, err := spaces.GetByKey(r.Context(), a.pool, key)
		if err == nil {
			_, err = authz.Require(r.Context(), a.pool, p, s.ID, authz.ViewSpace)
		}
		if err != nil {
			a.fail(w, r, err)
			return
		}
		spaceID = s.ID
	}
	cond, args := authz.SpaceFilter(p, "s", 0)
	itemCond, _ := authz.ItemFilter(p, "i", "s", 0) // same arguments as cond
	if spaceID == "" {
		cond += " AND " + authz.ActiveSpace("s")
		itemCond += " AND " + authz.ActiveSpace("s")
	}
	events, err := recurrences.Wheel(r.Context(), a.pool, cond, itemCond, args, spaceID, year)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var pageIDs []string
	for _, e := range events {
		if e.PageID != nil {
			pageIDs = append(pageIDs, *e.PageID)
		}
	}
	visible, err := authz.VisiblePages(r.Context(), a.pool, p, pageIDs)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	kept := events[:0]
	for _, e := range events {
		if e.PageID == nil || visible[*e.PageID] {
			kept = append(kept, e)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"year": year, "events": nonNil(kept)})
}
