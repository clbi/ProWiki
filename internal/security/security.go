// Package security writes the security log: suspicious requests, odd file
// uploads, failed sign-ins, denied access and security-relevant admin
// changes. Superadmins browse it at /settings/security.
//
// The log records what happened and where it came from, never secrets:
// request bodies, passwords, tokens and query values of sensitive
// parameters are not stored, and matched input is kept as a short excerpt.
// Suspicious input is logged, not blocked.
package security

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
)

// Category groups events in the log.
type Category string

const (
	CategoryAttack Category = "attack" // attack patterns in requests and input
	CategoryAuth   Category = "auth"   // sign-ins and credentials
	CategoryUpload Category = "upload" // suspicious file uploads
	CategoryAccess Category = "access" // denied requests
	CategoryAdmin  Category = "admin"  // users, roles, permissions, tokens, settings
)

// Categories are all categories, as the security_events CHECK lists them.
var Categories = []Category{CategoryAttack, CategoryAuth, CategoryUpload, CategoryAccess, CategoryAdmin}

// ValidCategory reports whether c names a category.
func ValidCategory(c string) bool { return slices.Contains(Categories, Category(c)) }

// Severity says how much attention an event needs.
type Severity string

const (
	SeverityInfo   Severity = "info"
	SeverityLow    Severity = "low"
	SeverityMedium Severity = "medium"
	SeverityHigh   Severity = "high"
)

// Severities are all severities, lowest first.
var Severities = []Severity{SeverityInfo, SeverityLow, SeverityMedium, SeverityHigh}

// AtLeast lists the severities at or above s.
func AtLeast(s Severity) []string {
	var out []string
	for _, sev := range Severities {
		if Rank(sev) >= Rank(s) {
			out = append(out, string(sev))
		}
	}
	return out
}

var severityRank = map[Severity]int{SeverityInfo: 0, SeverityLow: 1, SeverityMedium: 2, SeverityHigh: 3}

// Rank orders severities from info (0) to high (3); unknown values rank -1.
func Rank(s Severity) int {
	if r, ok := severityRank[s]; ok {
		return r
	}
	return -1
}

// Event is one security log entry. Request fields left empty are filled in
// from the request stored in the context.
type Event struct {
	Category  Category
	Event     string // e.g. "input.xss", "auth.login_failed", "user.role_change"
	Severity  Severity
	Message   string
	ActorID   *string
	ActorType string
	Details   map[string]any
	// IP overrides the client address of the request in the context, for
	// events about an address logged outside its requests.
	IP string
}

// Request describes the HTTP request an event came from.
type Request struct {
	IP        string
	UserAgent string
	Method    string
	Path      string
	RequestID string
}

type requestKey struct{}

// WithRequest stores where a request came from, for events logged while
// handling it.
func WithRequest(ctx context.Context, r Request) context.Context {
	return context.WithValue(ctx, requestKey{}, r)
}

// RequestFrom returns the request stored in ctx.
func RequestFrom(ctx context.Context) (Request, bool) {
	r, ok := ctx.Value(requestKey{}).(Request)
	return r, ok
}

// NewRequest describes r. Path excludes the query string, which can hold
// credentials.
func NewRequest(r *http.Request, requestID string) Request {
	return Request{
		IP:        ClientIP(r),
		UserAgent: Truncate(r.UserAgent(), 300),
		Method:    Truncate(r.Method, 16),
		Path:      Truncate(r.URL.Path, 500),
		RequestID: Truncate(requestID, 128),
	}
}

// OnFly reports whether ProWiki runs on Fly.io, whose proxy sets
// Fly-Client-IP. Elsewhere that header comes from the client and is
// ignored, so nobody can pick the address that gets logged or blocked.
var OnFly = os.Getenv("FLY_APP_NAME") != ""

// ProxyHops is how many proxies with public addresses append to
// X-Forwarded-For in front of the private proxy ProWiki sees, plus one: 1
// (the default) for a single proxy such as Caddy, an AWS ALB or Azure
// Container Apps, 2 when a CDN such as Azure Front Door sits in front of
// it. Set with PROWIKI_TRUSTED_PROXY_HOPS.
var ProxyHops = proxyHops(os.Getenv("PROWIKI_TRUSTED_PROXY_HOPS"))

func proxyHops(v string) int {
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 1 && n <= 10 {
		return n
	}
	return 1
}

// ClientIP returns the address of the client. Behind a reverse proxy on a
// private or loopback address it reads X-Forwarded-For from the right,
// where the proxies append: it skips entries on private or loopback
// addresses (proxies inside the same network), then ProxyHops-1 public
// proxies, and trusts the entry after that. On Fly.io it trusts the
// proxy's Fly-Client-IP. A client connecting directly cannot spoof its
// address with these headers, and entries the client wrote itself are left
// of the ones the proxies added, so they are never reached.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil || !(ip.IsPrivate() || ip.IsLoopback()) {
		return host
	}
	if OnFly {
		if v := strings.TrimSpace(r.Header.Get("Fly-Client-IP")); net.ParseIP(v) != nil {
			return v
		}
	}
	if v := forwardedFor(r.Header.Values("X-Forwarded-For"), ProxyHops); v != "" {
		return v
	}
	return host
}

// forwardedFor picks the client from X-Forwarded-For as ClientIP
// describes, or "" when the header does not name one.
func forwardedFor(headers []string, hops int) string {
	var parts []string
	for _, h := range headers {
		parts = append(parts, strings.Split(h, ",")...)
	}
	skip := hops - 1
	for i := len(parts) - 1; i >= 0; i-- {
		ip := net.ParseIP(strings.TrimSpace(parts[i]))
		if ip == nil {
			return ""
		}
		if ip.IsPrivate() || ip.IsLoopback() {
			if i == 0 {
				return ip.String() // only internal addresses: a client on the private network
			}
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		return ip.String()
	}
	return ""
}

// LogRequest writes an event about the request r. It never fails the
// request: a write error is logged. The event outlives a cancelled request.
func LogRequest(r *http.Request, db Execer, log *slog.Logger, ev Event) {
	ctx := context.WithoutCancel(r.Context())
	if err := Log(ctx, db, ev); err != nil && log != nil {
		log.ErrorContext(ctx, "write security log", "error", err)
	}
}

// Execer is satisfied by pgx.Tx, *pgxpool.Pool and *pgx.Conn.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Log writes ev. Events other than admin changes are throttled per client
// address so a flood of probes or sign-in attempts cannot fill the table.
func Log(ctx context.Context, db Execer, ev Event) error {
	if ev.Event == "" || Rank(ev.Severity) < 0 {
		return fmt.Errorf("security: event and a valid severity are required")
	}
	req, _ := RequestFrom(ctx)
	if ev.IP != "" {
		req.IP = Truncate(ev.IP, 64)
	}
	if ev.Category != CategoryAdmin {
		switch defaultThrottle.allow(req.IP, time.Now()) {
		case throttleDrop:
			return nil
		case throttleFirstDrop:
			ev = Event{Category: ev.Category, Event: "security.throttled", Severity: SeverityMedium,
				Message: fmt.Sprintf("More than %d suspicious requests a minute from this address; further ones are not logged this minute", throttleLimit),
				ActorID: ev.ActorID, ActorType: ev.ActorType}
		}
	}
	details := ev.Details
	if details == nil {
		details = map[string]any{}
	}
	detailsJSON, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("security: details: %w", err)
	}
	_, err = db.Exec(ctx, `
		INSERT INTO security_events (category, event, severity, message, actor_id, actor_type, ip, user_agent, method, path, request_id, details)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		string(ev.Category), Truncate(ev.Event, 100), string(ev.Severity), Truncate(ev.Message, 500), ev.ActorID, ev.ActorType,
		req.IP, req.UserAgent, req.Method, req.Path, req.RequestID, detailsJSON)
	if err != nil {
		return fmt.Errorf("security: insert: %w", err)
	}
	return nil
}

// Prune deletes events older than keep.
func Prune(ctx context.Context, db Execer, keep time.Duration) error {
	_, err := db.Exec(ctx, `DELETE FROM security_events WHERE occurred_at < now() - make_interval(secs => $1)`, keep.Seconds())
	return err
}

// Truncate shortens s to at most n bytes without splitting a character and
// replaces control characters, so log values stay readable.
func Truncate(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "?"))
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

const throttleLimit = 30

type throttleResult int

const (
	throttleAllow throttleResult = iota
	throttleFirstDrop
	throttleDrop
)

type throttle struct {
	mu     sync.Mutex
	minute int64
	counts map[string]int
}

var defaultThrottle = &throttle{}

func (t *throttle) allow(ip string, now time.Time) throttleResult {
	t.mu.Lock()
	defer t.mu.Unlock()
	m := now.Unix() / 60
	if m != t.minute || t.counts == nil {
		t.minute, t.counts = m, map[string]int{}
	}
	t.counts[ip]++
	switch n := t.counts[ip]; {
	case n <= throttleLimit:
		return throttleAllow
	case n == throttleLimit+1:
		return throttleFirstDrop
	default:
		return throttleDrop
	}
}
