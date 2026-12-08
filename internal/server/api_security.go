package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/security"
	"github.com/clbi/prowiki/internal/sysconfig"
)

// The security log (superadmins only): suspicious requests and uploads,
// sign-in failures, denied access and security-relevant admin changes.
func (a *api) securityRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/security/events", a.handleSecurityEvents)
	mux.HandleFunc("GET /api/v1/security/overview", a.handleSecurityOverview)
	mux.HandleFunc("POST /api/v1/security/blocks", a.handleBlockAddress)
	mux.HandleFunc("DELETE /api/v1/security/blocks/{ip}", a.handleUnblockAddress)
}

func (a *api) handleSecurityEvents(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSuperadmin(w, r); !ok {
		return
	}
	f, err := security.ParseFilter(r.URL.Query())
	if err != nil {
		a.securityFail(w, r, err)
		return
	}
	page, err := security.Events(r.Context(), a.pool, f)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	// Counts for the last 24 hours, by category and severity, unfiltered.
	summary, err := security.Last24h(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"events": page.Events, "nextBefore": page.NextBefore, "last24h": summary})
}

// securityFail answers a security.QueryError with 400.
func (a *api) securityFail(w http.ResponseWriter, r *http.Request, err error) {
	var qe security.QueryError
	if errors.As(err, &qe) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", qe.Message)
		return
	}
	a.fail(w, r, err)
}

type securityAlertSettings struct {
	Threshold     int               `json:"threshold"`
	WindowMinutes int               `json:"windowMinutes"`
	AutoBlock     bool              `json:"autoBlock"`
	BlockMinutes  int               `json:"blockMinutes"`
	Locked        map[string]string `json:"locked"`
}

// handleSecurityOverview serves the security view: events over time by
// category, the addresses with most suspicious events, active blocks and
// the alert settings.
func (a *api) handleSecurityOverview(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSuperadmin(w, r); !ok {
		return
	}
	o, err := security.OverviewOf(r.Context(), a.pool, r.URL.Query().Get("range"), time.Now())
	if err != nil {
		a.securityFail(w, r, err)
		return
	}
	v := a.sys.Current()
	settings := securityAlertSettings{Threshold: v.SecurityAlertThreshold, WindowMinutes: v.SecurityAlertWindowMinutes,
		AutoBlock: v.SecurityAutoBlock, BlockMinutes: v.SecurityBlockMinutes, Locked: map[string]string{}}
	for _, name := range []string{sysconfig.SecurityAlertThreshold, sysconfig.SecurityAlertWindow, sysconfig.SecurityAutoBlock, sysconfig.SecurityBlockMinutes} {
		if a.sys.Locked(name) {
			settings.Locked[name] = sysconfig.EnvVar(name)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"range": o.Range, "bucketMinutes": o.BucketMinutes, "buckets": o.Buckets,
		"topAddresses": o.TopAddresses, "blocks": o.Blocks, "alerts": settings})
}

func (a *api) handleBlockAddress(w http.ResponseWriter, r *http.Request) {
	p, ok := requireSystemWrite(w, r)
	if !ok {
		return
	}
	var body struct {
		IP      string `json:"ip"`
		Minutes int    `json:"minutes"`
		Reason  string `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if body.Minutes < 1 || body.Minutes > 60*24*365 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "minutes must be 1 to 525600")
		return
	}
	ip := strings.TrimSpace(body.IP)
	if ip == security.ClientIP(r) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "you cannot block your own address")
		return
	}
	var b security.Block
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		if b, err = security.SetBlock(r.Context(), tx, ip, body.Reason, time.Now().Add(time.Duration(body.Minutes)*time.Minute), false, &p.User.ID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "ip.block", ObjectType: "ip_block", ObjectID: b.IP, After: b})
	})
	if errors.Is(err, security.ErrInvalidIP) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "enter a public IPv4 or IPv6 address; private and loopback addresses cannot be blocked")
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.blocks.Invalidate()
	httpx.WriteJSON(w, http.StatusCreated, b)
}

func (a *api) handleUnblockAddress(w http.ResponseWriter, r *http.Request) {
	p, ok := requireSystemWrite(w, r)
	if !ok {
		return
	}
	ip := r.PathValue("ip")
	var found bool
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		if found, err = security.RemoveBlock(r.Context(), tx, ip, &p.User.ID); err != nil || !found {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "ip.unblock", ObjectType: "ip_block", ObjectID: ip})
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !found {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "this address is not blocked")
		return
	}
	a.blocks.Invalidate()
	w.WriteHeader(http.StatusNoContent)
}
