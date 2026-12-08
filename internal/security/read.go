package security

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// The read side of the security log: the filtered event list, the
// 24-hour summary and the overview (timeline, noisiest addresses, blocks).

// Suspicious is the SQL condition for events that count toward an alert:
// attacks, odd uploads and failed or refused sign-ins and tokens. Denied
// requests of signed-in users, admin changes and successful sign-ins do not.
const Suspicious = `(category IN ('attack', 'upload') OR (category = 'auth' AND severity <> 'info')) AND event NOT IN ('security.alert')`

// QueryError is a filter or range the caller got wrong.
type QueryError struct{ Message string }

func (e QueryError) Error() string { return e.Message }

// Actor is the user an event is about.
type Actor struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
}

// Entry is one logged event as the security log shows it.
type Entry struct {
	ID         int64           `json:"id"`
	OccurredAt time.Time       `json:"occurredAt"`
	Category   string          `json:"category"`
	Event      string          `json:"event"`
	Severity   string          `json:"severity"`
	Message    string          `json:"message"`
	Actor      *Actor          `json:"actor"`
	ActorType  string          `json:"actorType"`
	IP         string          `json:"ip"`
	UserAgent  string          `json:"userAgent"`
	Method     string          `json:"method"`
	Path       string          `json:"path"`
	RequestID  string          `json:"requestId"`
	Details    json.RawMessage `json:"details"`
}

// Filter narrows the event list. Zero fields do not filter.
type Filter struct {
	Category string
	Severity Severity // this or worse
	IP       string
	ActorID  string
	Text     string // matched against event, message, path, address, user and details
	From, To time.Time
	Before   int64 // page: events older than this id
	Limit    int   // 1 to 200, default 50
}

// ParseFilter reads a Filter from query parameters: category, severity, ip,
// actor, q, from, to (RFC 3339), before and limit.
func ParseFilter(q url.Values) (Filter, error) {
	f := Filter{Category: q.Get("category"), Severity: Severity(q.Get("severity")), IP: strings.TrimSpace(q.Get("ip")),
		ActorID: q.Get("actor"), Text: strings.TrimSpace(q.Get("q")), Limit: 50}
	if f.Category != "" && !ValidCategory(f.Category) {
		return f, QueryError{"unknown category"}
	}
	if f.Severity != "" && Rank(f.Severity) < 0 {
		return f, QueryError{"severity must be info, low, medium or high"}
	}
	if f.ActorID != "" {
		var id pgtype.UUID
		if id.Scan(f.ActorID) != nil {
			return f, QueryError{"actor must be a user id"}
		}
	}
	for name, t := range map[string]*time.Time{"from": &f.From, "to": &f.To} {
		if v := q.Get(name); v != "" {
			var err error
			if *t, err = time.Parse(time.RFC3339, v); err != nil {
				return f, QueryError{name + " must be an RFC 3339 time"}
			}
		}
	}
	if v := q.Get("before"); v != "" {
		var err error
		if f.Before, err = strconv.ParseInt(v, 10, 64); err != nil {
			return f, QueryError{"before must be an event id"}
		}
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			return f, QueryError{"limit must be 1 to 200"}
		}
		f.Limit = n
	}
	return f, nil
}

// Page is one page of events, newest first. NextBefore is set when older
// events remain.
type Page struct {
	Events     []Entry `json:"events"`
	NextBefore *int64  `json:"nextBefore"`
}

// Events lists the events matching f, newest first.
func Events(ctx context.Context, db DB, f Filter) (Page, error) {
	var where []string
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if f.Category != "" {
		where = append(where, "e.category = "+arg(f.Category))
	}
	if f.Severity != "" {
		where = append(where, "e.severity = ANY("+arg(AtLeast(f.Severity))+")")
	}
	if f.IP != "" {
		where = append(where, "e.ip = "+arg(f.IP))
	}
	if f.ActorID != "" {
		where = append(where, "e.actor_id = "+arg(f.ActorID))
	}
	if f.Text != "" {
		p := arg("%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(f.Text) + "%")
		where = append(where, "(e.event ILIKE "+p+" OR e.message ILIKE "+p+" OR e.path ILIKE "+p+" OR e.ip ILIKE "+p+
			" OR u.email ILIKE "+p+" OR u.display_name ILIKE "+p+" OR e.details::text ILIKE "+p+")")
	}
	if !f.From.IsZero() {
		where = append(where, "e.occurred_at >= "+arg(f.From))
	}
	if !f.To.IsZero() {
		where = append(where, "e.occurred_at < "+arg(f.To))
	}
	if f.Before != 0 {
		where = append(where, "e.id < "+arg(f.Before))
	}
	limit := f.Limit
	if limit < 1 || limit > 200 {
		limit = 50
	}
	cond := ""
	if len(where) > 0 {
		cond = "WHERE " + strings.Join(where, " AND ")
	}
	rows, err := db.Query(ctx, `
		SELECT e.id, e.occurred_at, e.category, e.event, e.severity, e.message, e.actor_id, coalesce(u.display_name, ''), coalesce(u.email, ''),
		       e.actor_type, e.ip, e.user_agent, e.method, e.path, e.request_id, e.details
		FROM security_events e LEFT JOIN users u ON u.id = e.actor_id
		`+cond+`
		ORDER BY e.id DESC LIMIT `+strconv.Itoa(limit+1), args...)
	if err != nil {
		return Page{}, err
	}
	events, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Entry, error) {
		var e Entry
		var actorID *string
		var name, email string
		err := row.Scan(&e.ID, &e.OccurredAt, &e.Category, &e.Event, &e.Severity, &e.Message, &actorID, &name, &email,
			&e.ActorType, &e.IP, &e.UserAgent, &e.Method, &e.Path, &e.RequestID, &e.Details)
		if actorID != nil {
			e.Actor = &Actor{ID: *actorID, DisplayName: name, Email: email}
		}
		return e, err
	})
	if err != nil {
		return Page{}, err
	}
	p := Page{Events: events}
	if p.Events == nil {
		p.Events = []Entry{}
	}
	if len(p.Events) > limit {
		p.Events = p.Events[:limit]
		p.NextBefore = &p.Events[limit-1].ID
	}
	return p, nil
}

// Last24h counts the events of the last 24 hours by category and severity.
// Every category is present, even with no events.
func Last24h(ctx context.Context, db DB) (map[string]map[string]int, error) {
	summary := map[string]map[string]int{}
	for _, c := range Categories {
		summary[string(c)] = map[string]int{}
	}
	rows, err := db.Query(ctx, `
		SELECT category, severity, count(*) FROM security_events
		WHERE occurred_at > now() - interval '24 hours' GROUP BY category, severity`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c, s string
		var n int
		if err := rows.Scan(&c, &s, &n); err != nil {
			return nil, err
		}
		if summary[c] != nil {
			summary[c][s] = n
		}
	}
	return summary, rows.Err()
}

// Ranges are the overview's time ranges: how far back and the width of
// each bar.
var Ranges = map[string]struct{ Span, Bucket time.Duration }{
	"24h": {24 * time.Hour, time.Hour},
	"7d":  {7 * 24 * time.Hour, 6 * time.Hour},
	"30d": {30 * 24 * time.Hour, 24 * time.Hour},
}

// Bucket is one bar of the timeline: event counts by category.
type Bucket struct {
	Start  time.Time      `json:"start"`
	Counts map[string]int `json:"counts"`
}

// Address is one of the addresses with most suspicious events.
type Address struct {
	IP       string    `json:"ip"`
	Count    int       `json:"count"`
	LastSeen time.Time `json:"lastSeen"`
	Events   []string  `json:"events"`
	Blocked  bool      `json:"blocked"`
}

// Overview is the security view for a range.
type Overview struct {
	Range         string    `json:"range"`
	BucketMinutes int       `json:"bucketMinutes"`
	Buckets       []Bucket  `json:"buckets"`
	TopAddresses  []Address `json:"topAddresses"`
	Blocks        []Block   `json:"blocks"`
}

// OverviewOf builds the overview for a range name ("" is 24h) as of now:
// events over time by category, the ten addresses with most suspicious
// events and the active blocks.
func OverviewOf(ctx context.Context, db DB, name string, now time.Time) (Overview, error) {
	if name == "" {
		name = "24h"
	}
	rg, ok := Ranges[name]
	if !ok {
		return Overview{}, QueryError{"range must be 24h, 7d or 30d"}
	}
	// Bars are aligned to the bucket width; the last one is the current one.
	end := now.UTC().Truncate(rg.Bucket).Add(rg.Bucket)
	start := end.Add(-rg.Span)
	n := int(rg.Span / rg.Bucket)
	o := Overview{Range: name, BucketMinutes: int(rg.Bucket.Minutes()), Buckets: make([]Bucket, n)}
	for i := range o.Buckets {
		o.Buckets[i] = Bucket{Start: start.Add(time.Duration(i) * rg.Bucket), Counts: map[string]int{}}
	}
	rows, err := db.Query(ctx, `
		SELECT floor(extract(epoch FROM occurred_at - $1) / $2)::int, category, count(*)
		FROM security_events WHERE occurred_at >= $1 AND occurred_at < $3
		GROUP BY 1, 2`, start, rg.Bucket.Seconds(), end)
	if err != nil {
		return o, err
	}
	for rows.Next() {
		var i, c int
		var cat string
		if err := rows.Scan(&i, &cat, &c); err != nil {
			rows.Close()
			return o, err
		}
		if i >= 0 && i < n {
			o.Buckets[i].Counts[cat] = c
		}
	}
	if err := rows.Err(); err != nil {
		return o, err
	}

	if o.Blocks, err = ActiveBlocks(ctx, db); err != nil {
		return o, err
	}
	blocked := map[string]bool{}
	for _, b := range o.Blocks {
		blocked[b.IP] = true
	}
	arows, err := db.Query(ctx, `
		SELECT ip, count(*), max(occurred_at), array_agg(DISTINCT event ORDER BY event)
		FROM security_events WHERE occurred_at >= $1 AND ip <> '' AND `+Suspicious+`
		GROUP BY ip ORDER BY count(*) DESC, max(occurred_at) DESC LIMIT 10`, start)
	if err != nil {
		return o, err
	}
	o.TopAddresses, err = pgx.CollectRows(arows, func(row pgx.CollectableRow) (Address, error) {
		var s Address
		err := row.Scan(&s.IP, &s.Count, &s.LastSeen, &s.Events)
		s.Blocked = blocked[s.IP]
		return s, err
	})
	if o.TopAddresses == nil {
		o.TopAddresses = []Address{}
	}
	if o.Blocks == nil {
		o.Blocks = []Block{}
	}
	return o, err
}
