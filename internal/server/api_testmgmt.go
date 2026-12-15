package server

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/testmgmt"
)

// Test management: test case library, scripts, cycles, runs and coverage.
func (a *api) testRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/spaces/{key}/test-cases", a.handleTestCases)
	mux.HandleFunc("GET /api/v1/spaces/{key}/test-cycles", a.handleTestCycles)
	mux.HandleFunc("GET /api/v1/items/{item}/test-steps", a.handleTestSteps)
	mux.HandleFunc("PUT /api/v1/items/{item}/test-steps", a.handleSaveTestSteps)
	mux.HandleFunc("GET /api/v1/items/{item}/test-runs", a.handleTestRuns)
	mux.HandleFunc("POST /api/v1/items/{item}/test-runs", a.handleAddTestRuns)
	mux.HandleFunc("GET /api/v1/items/{item}/test-coverage", a.handleTestCoverage)
	mux.HandleFunc("PATCH /api/v1/test-runs/{id}", a.handleSaveTestRun)
	mux.HandleFunc("DELETE /api/v1/test-runs/{id}", a.handleRemoveTestRun)
	mux.HandleFunc("POST /api/v1/test-runs/{id}/defects", a.handleAddTestDefect)
	mux.HandleFunc("DELETE /api/v1/test-runs/{id}/defects/{defect}", a.handleRemoveTestDefect)
}

func (a *api) handleTestCases(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	list, err := testmgmt.As(p).Cases(r.Context(), a.pool, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"cases": nonNil(list)})
}

func (a *api) handleTestCycles(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	list, err := testmgmt.As(p).Cycles(r.Context(), a.pool, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"cycles": nonNil(list)})
}

func (a *api) handleTestSteps(w http.ResponseWriter, r *http.Request) {
	_, o, ok := a.openItem(w, r)
	if !ok {
		return
	}
	steps, err := testmgmt.Steps(r.Context(), a.pool, o.Item.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"steps": steps})
}

func (a *api) handleSaveTestSteps(w http.ResponseWriter, r *http.Request) {
	p, o, ok := a.openItem(w, r)
	if !ok {
		return
	}
	var body struct {
		Steps []testmgmt.Step `json:"steps"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var steps []testmgmt.Step
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		steps, err = testmgmt.As(p).SaveSteps(r.Context(), tx, o, body.Steps)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"steps": steps})
}

// handleTestRuns lists a cycle's runs, or a test case's execution history.
func (a *api) handleTestRuns(w http.ResponseWriter, r *http.Request) {
	p, o, ok := a.openItem(w, r)
	if !ok {
		return
	}
	c := testmgmt.As(p)
	var list []testmgmt.Run
	var err error
	if o.Item.TypeKey == items.TestCycleType {
		list, err = c.CycleRuns(r.Context(), a.pool, o)
	} else {
		list, err = c.CaseRuns(r.Context(), a.pool, o)
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"runs": nonNil(list)})
}

func (a *api) handleAddTestRuns(w http.ResponseWriter, r *http.Request) {
	p, o, ok := a.openItem(w, r)
	if !ok {
		return
	}
	var body struct {
		Cases []string `json:"cases"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	c := testmgmt.As(p)
	var added int
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		added, err = c.AddCases(r.Context(), tx, o, body.Cases)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	list, err := c.CycleRuns(r.Context(), a.pool, o)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"added": added, "runs": nonNil(list)})
}

func (a *api) handleTestCoverage(w http.ResponseWriter, r *http.Request) {
	p, o, ok := a.openItem(w, r)
	if !ok {
		return
	}
	list, err := testmgmt.As(p).Coverage(r.Context(), a.pool, o)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"cases": nonNil(list)})
}

// withRun decodes the request body into body (unless nil), opens the run
// in the path and runs fn on it in a transaction, then writes the run fn
// returns.
func (a *api) withRun(w http.ResponseWriter, r *http.Request, body any, fn func(tx pgx.Tx, o testmgmt.OpenedRun) (testmgmt.Run, error)) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	if body != nil && !httpx.DecodeJSON(w, r, body) {
		return
	}
	var run testmgmt.Run
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		o, err := testmgmt.As(p).OpenRun(r.Context(), tx, r.PathValue("id"))
		if err != nil {
			return err
		}
		run, err = fn(tx, o)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, run)
}

func (a *api) handleSaveTestRun(w http.ResponseWriter, r *http.Request) {
	var body testmgmt.Patch
	a.withRun(w, r, &body, func(tx pgx.Tx, o testmgmt.OpenedRun) (testmgmt.Run, error) {
		return o.Save(r.Context(), tx, body, time.Now())
	})
}

func (a *api) handleRemoveTestRun(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		o, err := testmgmt.As(p).OpenRun(r.Context(), tx, r.PathValue("id"))
		if err != nil {
			return err
		}
		return o.Remove(r.Context(), tx)
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleAddTestDefect links an existing item ({"key": ...}) or raises a new
// bug ({"title": ...}, title optional) as a defect of the run.
func (a *api) handleAddTestDefect(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key   string `json:"key"`
		Title string `json:"title"`
	}
	a.withRun(w, r, &body, func(tx pgx.Tx, o testmgmt.OpenedRun) (testmgmt.Run, error) {
		if body.Key != "" {
			return o.LinkDefect(r.Context(), tx, body.Key)
		}
		return o.RaiseDefect(r.Context(), tx, body.Title)
	})
}

func (a *api) handleRemoveTestDefect(w http.ResponseWriter, r *http.Request) {
	a.withRun(w, r, nil, func(tx pgx.Tx, o testmgmt.OpenedRun) (testmgmt.Run, error) {
		return o.UnlinkDefect(r.Context(), tx, r.PathValue("defect"))
	})
}
