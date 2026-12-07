package server

import (
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/risks"
	"github.com/clbi/prowiki/internal/spaces"
)

// Risk matrix, risk assessment on items, acceptance approval and the
// organization-wide register (G-01..G-03).
func (a *api) riskRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/risk-matrix", a.handleGetRiskMatrix)
	mux.HandleFunc("PUT /api/v1/risk-matrix", a.handleSaveRiskMatrix)
	mux.HandleFunc("GET /api/v1/items/{item}/risk", a.handleGetRisk)
	mux.HandleFunc("PUT /api/v1/items/{item}/risk", a.handleUpdateRisk)
	mux.HandleFunc("PATCH /api/v1/items/{item}/risk", a.handlePatchRisk)
	mux.HandleFunc("POST /api/v1/items/{item}/risk/decision", a.handleDecideRisk)
	mux.HandleFunc("GET /api/v1/risks", a.handleRiskRegister)
}

func (a *api) handleGetRiskMatrix(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	m, err := risks.GetMatrix(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"matrix": m, "canEdit": p.User.IsAdmin()})
}

func (a *api) handleSaveRiskMatrix(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	var m risks.Matrix
	if !httpx.DecodeJSON(w, r, &m) {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		m, err = risks.SaveMatrix(r.Context(), tx, m, p.User.ID)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"matrix": m, "canEdit": true})
}

// openRisk opens the risk on the item in the {item} path value.
func (a *api) openRisk(w http.ResponseWriter, r *http.Request) (risks.Opened, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return risks.Opened{}, false
	}
	o, err := risks.Open(r.Context(), a.pool, p, r.PathValue("item"))
	if err != nil {
		a.fail(w, r, err)
		return o, false
	}
	return o, true
}

func (a *api) handleGetRisk(w http.ResponseWriter, r *http.Request) {
	o, ok := a.openRisk(w, r)
	if !ok {
		return
	}
	v, err := o.Get(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (a *api) handleUpdateRisk(w http.ResponseWriter, r *http.Request) {
	o, ok := a.openRisk(w, r)
	if !ok {
		return
	}
	var in risks.Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var v risks.View
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		v, err = o.Assess(r.Context(), tx, in)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// handlePatchRisk changes only the risk attributes in the body.
func (a *api) handlePatchRisk(w http.ResponseWriter, r *http.Request) {
	o, ok := a.openRisk(w, r)
	if !ok {
		return
	}
	var patch map[string]json.RawMessage
	if !httpx.DecodeJSON(w, r, &patch) {
		return
	}
	var v risks.View
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		v, err = o.Patch(r.Context(), tx, patch)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (a *api) handleDecideRisk(w http.ResponseWriter, r *http.Request) {
	o, ok := a.openRisk(w, r)
	if !ok {
		return
	}
	var body struct {
		Approve *bool  `json:"approve"`
		Note    string `json:"note"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if body.Approve == nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "approve must be true or false")
		return
	}
	var v risks.View
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		v, err = o.Decide(r.Context(), tx, *body.Approve, body.Note)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (a *api) handleRiskRegister(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	f := risks.Filter{Open: r.URL.Query().Get("open") != "false"}
	if key := r.URL.Query().Get("space"); key != "" {
		s, err := spaces.GetByKey(r.Context(), a.pool, key)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if _, err := authz.Require(r.Context(), a.pool, p, s.ID, authz.ViewSpace); err != nil {
			a.fail(w, r, err)
			return
		}
		f.SpaceID = s.ID
	}
	m, err := risks.GetMatrix(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	rows, err := risks.Register(r.Context(), a.pool, m, p, f)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"matrix": m, "risks": nonNil(rows), "heat": risks.Heat(m, rows)})
}
