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

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/security"
	"github.com/clbi/prowiki/internal/securityalert"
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

type securityEvent struct {
	ID         int64           `json:"id"`
	OccurredAt time.Time       `json:"occurredAt"`
	Category   string          `json:"category"`
	Event      string          `json:"event"`
	Severity   string          `json:"severity"`
	Message    string          `json:"message"`
	Actor      *items.UserRef  `json:"actor"`
	ActorType  string          `json:"actorType"`
	IP         string          `json:"ip"`
	UserAgent  string          `json:"userAgent"`
	Method     string          `json:"method"`
	Path       string          `json:"path"`
	RequestID  string          `json:"requestId"`
	Details    json.RawMessage `json:"details"`
}

var securityCategories = map[string]bool{"attack": true, "auth": true, "upload": true, "access": true, "admin": true}

func (a *api) handleSecurityEvents(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSuperadmin(w, r); !ok {
		return
	}
	q := r.URL.Query()
	var where []string
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if c := q.Get("category"); c != "" {
		if !securityCategories[c] {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "unknown category")
			return
		}
		where = append(where, "e.category = "+arg(c))
	}
	if s := q.Get("severity"); s != "" {
		rank := security.Rank(security.Severity(s))
		if rank < 0 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "severity must be info, low, medium or high")
			return
		}
		var allowed []string
		for _, sev := range []security.Severity{security.SeverityInfo, security.SeverityLow, security.SeverityMedium, security.SeverityHigh} {
			if security.Rank(sev) >= rank {
				allowed = append(allowed, string(sev))
			}
		}
		where = append(where, "e.severity = ANY("+arg(allowed)+")")
	}
	if ip := strings.TrimSpace(q.Get("ip")); ip != "" {
		where = append(where, "e.ip = "+arg(ip))
	}
	if u := q.Get("actor"); u != "" {
		if !validUUID(u) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "actor must be a user id")
			return
		}
		where = append(where, "e.actor_id = "+arg(u))
	}
	if text := strings.TrimSpace(q.Get("q")); text != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(text) + "%"
		p := arg(like)
		where = append(where, "(e.event ILIKE "+p+" OR e.message ILIKE "+p+" OR e.path ILIKE "+p+" OR e.ip ILIKE "+p+
			" OR u.email ILIKE "+p+" OR u.display_name ILIKE "+p+" OR e.details::text ILIKE "+p+")")
	}
	for _, f := range []struct{ name, op string }{{"from", ">="}, {"to", "<"}} {
		if v := q.Get(f.name); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				httpx.WriteError(w, http.StatusBadRequest, "invalid", f.name+" must be an RFC 3339 time")
				return
			}
			where = append(where, "e.occurred_at "+f.op+" "+arg(t))
		}
	}
	if v := q.Get("before"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "before must be an event id")
			return
		}
		where = append(where, "e.id < "+arg(id))
	}
	limit := 50
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "limit must be 1 to 200")
			return
		}
		limit = n
	}
	cond := ""
	if len(where) > 0 {
		cond = "WHERE " + strings.Join(where, " AND ")
	}
	ctx := r.Context()
	rows, err := a.pool.Query(ctx, `
		SELECT e.id, e.occurred_at, e.category, e.event, e.severity, e.message, e.actor_id, coalesce(u.display_name, ''), coalesce(u.email, ''),
		       e.actor_type, e.ip, e.user_agent, e.method, e.path, e.request_id, e.details
		FROM security_events e LEFT JOIN users u ON u.id = e.actor_id
		`+cond+`
		ORDER BY e.id DESC LIMIT `+strconv.Itoa(limit+1), args...)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	events, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (securityEvent, error) {
		var e securityEvent
		var actorID *string
		var name, email string
		err := row.Scan(&e.ID, &e.OccurredAt, &e.Category, &e.Event, &e.Severity, &e.Message, &actorID, &name, &email,
			&e.ActorType, &e.IP, &e.UserAgent, &e.Method, &e.Path, &e.RequestID, &e.Details)
		if actorID != nil {
			e.Actor = &items.UserRef{ID: *actorID, DisplayName: name, Email: email}
		}
		return e, err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var next *int64
	if len(events) > limit {
		events = events[:limit]
		next = &events[limit-1].ID
	}

	// Counts for the last 24 hours, by category and severity, unfiltered.
	summary := map[string]map[string]int{}
	for c := range securityCategories {
		summary[c] = map[string]int{}
	}
	srows, err := a.pool.Query(ctx, `
		SELECT category, severity, count(*) FROM security_events
		WHERE occurred_at > now() - interval '24 hours' GROUP BY category, severity`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for srows.Next() {
		var c, s string
		var n int
		if err := srows.Scan(&c, &s, &n); err != nil {
			srows.Close()
			a.fail(w, r, err)
			return
		}
		if summary[c] != nil {
			summary[c][s] = n
		}
	}
	if err := srows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"events": nonNil(events), "nextBefore": next, "last24h": summary})
}

func validUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if c != '-' {
				return false
			}
		case (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F'):
		default:
			return false
		}
	}
	return true
}

// Timeline ranges: how far back and the width of each bar.
var securityRanges = map[string]struct{ span, bucket time.Duration }{
	"24h": {24 * time.Hour, time.Hour},
	"7d":  {7 * 24 * time.Hour, 6 * time.Hour},
	"30d": {30 * 24 * time.Hour, 24 * time.Hour},
}

type securityBucket struct {
	Start  time.Time      `json:"start"`
	Counts map[string]int `json:"counts"`
}

type securityAddress struct {
	IP       string    `json:"ip"`
	Count    int       `json:"count"`
	LastSeen time.Time `json:"lastSeen"`
	Events   []string  `json:"events"`
	Blocked  bool      `json:"blocked"`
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
	name := r.URL.Query().Get("range")
	if name == "" {
		name = "24h"
	}
	rg, ok := securityRanges[name]
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "range must be 24h, 7d or 30d")
		return
	}
	ctx := r.Context()
	// Bars are aligned to the bucket width; the last one is the current one.
	end := time.Now().UTC().Truncate(rg.bucket).Add(rg.bucket)
	start := end.Add(-rg.span)
	n := int(rg.span / rg.bucket)
	buckets := make([]securityBucket, n)
	for i := range buckets {
		buckets[i] = securityBucket{Start: start.Add(time.Duration(i) * rg.bucket), Counts: map[string]int{}}
	}
	rows, err := a.pool.Query(ctx, `
		SELECT floor(extract(epoch FROM occurred_at - $1) / $2)::int, category, count(*)
		FROM security_events WHERE occurred_at >= $1 AND occurred_at < $3
		GROUP BY 1, 2`, start, rg.bucket.Seconds(), end)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for rows.Next() {
		var i, c int
		var cat string
		if err := rows.Scan(&i, &cat, &c); err != nil {
			rows.Close()
			a.fail(w, r, err)
			return
		}
		if i >= 0 && i < n {
			buckets[i].Counts[cat] = c
		}
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}

	blocks, err := security.ActiveBlocks(ctx, a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	blocked := map[string]bool{}
	for _, b := range blocks {
		blocked[b.IP] = true
	}
	arows, err := a.pool.Query(ctx, `
		SELECT ip, count(*), max(occurred_at), array_agg(DISTINCT event ORDER BY event)
		FROM security_events WHERE occurred_at >= $1 AND ip <> '' AND `+securityalert.Suspicious+`
		GROUP BY ip ORDER BY count(*) DESC, max(occurred_at) DESC LIMIT 10`, start)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	addresses, err := pgx.CollectRows(arows, func(row pgx.CollectableRow) (securityAddress, error) {
		var s securityAddress
		err := row.Scan(&s.IP, &s.Count, &s.LastSeen, &s.Events)
		s.Blocked = blocked[s.IP]
		return s, err
	})
	if err != nil {
		a.fail(w, r, err)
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
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"range": name, "bucketMinutes": int(rg.bucket.Minutes()), "buckets": buckets,
		"topAddresses": nonNil(addresses), "blocks": nonNil(blocks), "alerts": settings})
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
