package server

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/items"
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

// riskView is a risk with what the caller may do with it.
type riskView struct {
	risks.Risk
	CanDecide  bool `json:"canDecide"`
	NeedsAdmin bool `json:"needsAdmin"`
}

func (a *api) loadRiskItem(w http.ResponseWriter, r *http.Request, action authz.Action) (items.Item, authz.Role, risks.Matrix, bool) {
	_, it, role, ok := a.loadItem(w, r, action)
	if !ok {
		return it, role, risks.Matrix{}, false
	}
	typ, err := items.GetType(r.Context(), a.pool, it.SpaceID, it.TypeID)
	if err != nil {
		a.fail(w, r, err)
		return it, role, risks.Matrix{}, false
	}
	if !typ.Risk {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "items of type "+typ.Name+" are not risks")
		return it, role, risks.Matrix{}, false
	}
	m, err := risks.GetMatrix(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return it, role, m, false
	}
	return it, role, m, true
}

func ref(it items.Item) risks.ItemRef {
	return risks.ItemRef{ID: it.ID, SpaceID: it.SpaceID, SpaceKey: it.SpaceKey, Key: it.Key, Title: it.Title}
}

func (a *api) riskView(r *http.Request, role authz.Role, m risks.Matrix, risk risks.Risk) riskView {
	p, _ := auth.PrincipalFrom(r.Context())
	needsAdmin := risks.NeedsAdmin(m, risk)
	can := risk.Acceptance.Status == "pending" && !p.ReadOnly &&
		(p.User.IsAdmin() || (!needsAdmin && role.Allows(authz.AdminSpace)))
	return riskView{Risk: risk, CanDecide: can, NeedsAdmin: needsAdmin}
}

func (a *api) handleGetRisk(w http.ResponseWriter, r *http.Request) {
	it, role, m, ok := a.loadRiskItem(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	risk, err := risks.Get(r.Context(), a.pool, m, it.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a.riskView(r, role, m, risk))
}

func (a *api) handleUpdateRisk(w http.ResponseWriter, r *http.Request) {
	it, role, m, ok := a.loadRiskItem(w, r, authz.EditContent)
	if !ok {
		return
	}
	p, _ := auth.PrincipalFrom(r.Context())
	var in risks.Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var risk risks.Risk
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		risk, err = risks.Update(r.Context(), tx, m, ref(it), p.User.ID, in)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a.riskView(r, role, m, risk))
}

func (a *api) handleDecideRisk(w http.ResponseWriter, r *http.Request) {
	it, role, m, ok := a.loadRiskItem(w, r, authz.ViewSpace)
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
	current, err := risks.Get(r.Context(), a.pool, m, it.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if v := a.riskView(r, role, m, current); !v.CanDecide {
		msg := "only space admins can decide on accepting this risk"
		if v.NeedsAdmin {
			msg = "this risk is above the risk appetite; an admin must decide"
		}
		if current.Acceptance.Status != "pending" {
			a.fail(w, r, risks.ErrNotPending)
			return
		}
		httpx.WriteError(w, http.StatusForbidden, "forbidden", msg)
		return
	}
	p, _ := auth.PrincipalFrom(r.Context())
	var risk risks.Risk
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		risk, err = risks.Decide(r.Context(), tx, m, ref(it), p.User.ID, *body.Approve, body.Note)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a.riskView(r, role, m, risk))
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
