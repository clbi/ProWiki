package server

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/security"
)

// securityRequest stores where each request came from, so security events
// logged while handling it carry the client address.
func securityRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := security.WithRequest(r.Context(), security.NewRequest(r, RequestID(r.Context())))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

var standardMethods = map[string]bool{
	http.MethodGet: true, http.MethodHead: true, http.MethodPost: true, http.MethodPut: true,
	http.MethodPatch: true, http.MethodDelete: true, http.MethodOptions: true,
}

const maxInspectBody = 1 << 20

// inspectRequests logs requests that look like attacks: path traversal,
// scanner probes, odd methods, script or SQL injection in the query or a
// JSON body, and malformed JSON. It also logs API requests denied for lack
// of permission. It logs only; handlers still validate and escape input.
func inspectRequests(pool *pgxpool.Pool, log *slog.Logger) middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var findings []security.Finding
			if !standardMethods[r.Method] {
				findings = append(findings, security.Finding{Event: "request.odd_method", Severity: security.SeverityLow, Where: "method",
					Excerpt: security.Truncate(r.Method, 20)})
			}
			rawPath, rawQuery, _ := strings.Cut(r.RequestURI, "?")
			if rawPath == "" || !strings.HasPrefix(rawPath, "/") {
				rawPath, rawQuery = r.URL.EscapedPath(), r.URL.RawQuery
			}
			findings = append(findings, security.InspectURL(rawPath, rawQuery)...)
			if inspectBody(r) {
				body, err := io.ReadAll(io.LimitReader(r.Body, maxInspectBody+1))
				if err == nil && len(body) <= maxInspectBody {
					findings = append(findings, security.InspectJSON(body)...)
				}
				r.Body = struct {
					io.Reader
					io.Closer
				}{io.MultiReader(bytes.NewReader(body), r.Body), r.Body}
			}
			rec := &statusRecorder{ResponseWriter: w}
			next.ServeHTTP(rec, r)

			ctx := context.WithoutCancel(r.Context())
			actor, _ := audit.ActorFrom(ctx)
			var ev security.Event
			switch {
			case len(findings) > 0:
				name, sev := security.Worst(findings)
				if len(findings) > 10 {
					findings = findings[:10]
				}
				ev = security.Event{Category: security.CategoryAttack, Event: name, Severity: sev, Message: security.Describe(name),
					Details: map[string]any{"findings": findings, "status": rec.status, "blocked": false}}
			case rec.status == http.StatusForbidden && strings.HasPrefix(r.URL.Path, "/api/"):
				ev = security.Event{Category: security.CategoryAccess, Event: "access.denied", Severity: security.SeverityLow,
					Message: security.Describe("access.denied")}
			default:
				return
			}
			ev.ActorID, ev.ActorType = actor.ID, string(actor.Type)
			if err := security.Log(ctx, pool, ev); err != nil {
				log.ErrorContext(ctx, "write security log", "error", err)
			}
		})
	}
}

// inspectBody reports whether r has a JSON body worth scanning. Incoming
// webhooks carry other systems' content and are skipped.
func inspectBody(r *http.Request) bool {
	if r.Body == nil || r.Body == http.NoBody || strings.HasPrefix(r.URL.Path, "/hooks/") {
		return false
	}
	if r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodPatch {
		return false
	}
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return mt == "application/json" || strings.HasSuffix(mt, "+json")
}

// logSecurity writes ev with the actor of the request; failures are logged
// and never fail the request.
func (a *api) logSecurity(r *http.Request, ev security.Event) {
	ctx := context.WithoutCancel(r.Context())
	if actor, ok := audit.ActorFrom(ctx); ok && ev.ActorID == nil {
		ev.ActorID, ev.ActorType = actor.ID, string(actor.Type)
	}
	if err := security.Log(ctx, a.pool, ev); err != nil {
		a.log.ErrorContext(ctx, "write security log", "error", err)
	}
}

// blockAddresses refuses requests from blocked client addresses. Signed-in
// superadmins pass, so they can always reach the security view to lift a
// block. It runs before inspection, so blocked requests are not logged.
func blockAddresses(list *security.Blocklist) middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if blockedIP(r, list) {
				if p, ok := auth.PrincipalFrom(r.Context()); !ok || !p.User.IsSuperadmin() {
					writeBlocked(w)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// blockBeforeAuth refuses requests from a blocked address before
// authentication looks at them, so a blocked address cannot keep guessing
// tokens or fill the security log with failed attempts. Only requests with
// a session cookie go on, because a signed-in superadmin passes the block;
// blockAddresses refuses everyone else once the session is known.
func blockBeforeAuth(list *security.Blocklist) middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if blockedIP(r, list) {
				if c, err := r.Cookie(auth.SessionCookie); err != nil || c.Value == "" || r.Header.Get("Authorization") != "" {
					writeBlocked(w)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func blockedIP(r *http.Request, list *security.Blocklist) bool {
	req, ok := security.RequestFrom(r.Context())
	return ok && req.IP != "" && list.Blocked(r.Context(), req.IP)
}

func writeBlocked(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusForbidden, "blocked", "requests from your address are blocked for now")
}
