package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/security"
)

// The security log (superadmins only): suspicious requests and uploads,
// sign-in failures, denied access and security-relevant admin changes.
func (a *api) securityRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/security/events", a.handleSecurityEvents)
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
