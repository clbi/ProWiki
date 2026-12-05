package server

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
)

// Reporting: members report incidents and the like without space access.
func (a *api) reportRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/reports/forms", a.handleReportForms)
	mux.HandleFunc("GET /api/v1/reports", a.handleMyReports)
	mux.HandleFunc("POST /api/v1/reports", a.handleCreateReport)
}

// requireReporter lets members and admins report; guests are outsiders.
func requireReporter(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := requireUser(w, r)
	if ok && p.User.GlobalRole == identity.RoleGuest {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "guests cannot file reports")
		return p, false
	}
	return p, ok
}

func (a *api) handleReportForms(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireReporter(w, r); !ok {
		return
	}
	list, err := items.ReportForms(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"forms": list})
}

func (a *api) handleMyReports(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	list, err := items.MyReports(r.Context(), a.pool, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"reports": nonNil(list)})
}

func (a *api) handleCreateReport(w http.ResponseWriter, r *http.Request) {
	p, ok := requireReporter(w, r)
	if !ok {
		return
	}
	if p.ReadOnly {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "read-only tokens cannot file reports")
		return
	}
	var body items.NewReport
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var out items.Report
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		out, err = items.CreateReport(r.Context(), tx, p.User.ID, body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}
