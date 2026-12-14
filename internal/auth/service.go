package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/security"
	"github.com/clbi/prowiki/internal/sysconfig"
)

const (
	// SessionCookie holds the browser session token.
	SessionCookie = "prowiki_session"
	// CSRFHeader must be sent on state-changing requests that use the session cookie.
	CSRFHeader = "X-ProWiki-CSRF"

	loginStateTTL = 10 * time.Minute
)

// Service authenticates requests and serves the /auth endpoints.
type Service struct {
	pool      *pgxpool.Pool
	log       *slog.Logger
	providers map[string]*provider
	provMu    sync.Mutex // guards providers when they come from sys
	order     []string
	opts      identity.LoginOptions
	ttl       time.Duration
	secure    bool
	devLogin  bool
	baseURL   string

	local        bool
	mailer       Mailer
	emailEnabled bool

	groups GroupResolver
	// sys, when set, gives the session length and default role in effect.
	sys *sysconfig.Store

	entraKeys entraKeys
}

// SetSystem makes the service follow system settings changed in the app.
func (s *Service) SetSystem(sys *sysconfig.Store) { s.sys = sys }

func (s *Service) sessionTTL() time.Duration {
	if s.sys != nil {
		return s.sys.Current().SessionTTL()
	}
	return s.ttl
}

func (s *Service) loginOptions() identity.LoginOptions {
	o := s.opts
	if s.sys != nil {
		o.DefaultRole = s.sys.Current().DefaultRole
	}
	return o
}

func (s *Service) localOn() bool {
	if s.sys != nil {
		return s.sys.Current().LocalAccounts
	}
	return s.local
}

// providerList returns the identity providers in display order.
func (s *Service) providerList() []config.OIDCProvider {
	if s.sys == nil {
		out := make([]config.OIDCProvider, 0, len(s.order))
		for _, id := range s.order {
			out = append(out, s.providers[id].cfg)
		}
		return out
	}
	list := s.sys.Current().Providers
	out := make([]config.OIDCProvider, 0, len(list))
	for _, p := range list {
		out = append(out, p.OIDCProvider)
	}
	return out
}

// provider returns the identity provider with the id. With system settings,
// providers change at runtime; one whose settings changed is set up again.
func (s *Service) provider(id string) (*provider, bool) {
	if s.sys == nil {
		p, ok := s.providers[id]
		return p, ok
	}
	c, ok := s.sys.Current().Provider(id)
	if !ok {
		return nil, false
	}
	s.provMu.Lock()
	defer s.provMu.Unlock()
	p, ok := s.providers[id]
	if !ok || !reflect.DeepEqual(p.cfg, c.OIDCProvider) {
		p = &provider{cfg: c.OIDCProvider, redirectURL: s.baseURL + "/auth/callback/" + id}
		s.providers[id] = p
	}
	return p, true
}

func (s *Service) emailOn() bool {
	if s.sys != nil {
		return s.mailer != nil && s.sys.Current().EmailEnabled()
	}
	return s.emailEnabled
}

// GroupResolver looks up a user's groups when the ID token could not carry
// them all (Entra group overage). Microsoft Graph implements it.
type GroupResolver interface {
	Enabled(provider string) bool
	UserGroups(ctx context.Context, provider, subject string) ([]string, error)
}

// SetGroupResolver sets the resolver used on group overage.
func (s *Service) SetGroupResolver(g GroupResolver) { s.groups = g }

// NewService creates the auth service from configuration.
func NewService(cfg config.Config, pool *pgxpool.Pool, log *slog.Logger) *Service {
	s := &Service{
		pool:      pool,
		log:       log,
		providers: map[string]*provider{},
		opts:      identity.LoginOptions{BootstrapAdminEmail: cfg.BootstrapAdminEmail, DefaultRole: cfg.DefaultRole},
		ttl:       cfg.SessionTTL,
		secure:    cfg.SecureCookies(),
		devLogin:  cfg.DevMode,
		baseURL:   cfg.BaseURL,
		local:     cfg.LocalAccounts,
	}
	for _, p := range cfg.OIDCProviders {
		s.providers[p.ID] = &provider{cfg: p, redirectURL: cfg.BaseURL + "/auth/callback/" + p.ID}
		s.order = append(s.order, p.ID)
	}
	return s
}

// Routes registers the /auth endpoints on mux.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /auth/providers", s.handleProviders)
	mux.HandleFunc("GET /auth/login/{provider}", s.handleLogin)
	mux.HandleFunc("GET /auth/callback/{provider}", s.handleCallback)
	mux.HandleFunc("POST /auth/logout", s.handleLogout)
	if s.devLogin {
		mux.HandleFunc("POST /auth/dev-login", s.handleDevLogin)
	}
	s.localRoutes(mux)
}

// Middleware authenticates the request from a bearer token or the session
// cookie and stores the Principal and audit actor in the context. Anonymous
// requests pass through; handlers decide whether they need a user.
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		var p Principal
		var actor audit.Actor

		if h := r.Header.Get("Authorization"); h != "" {
			secret, ok := strings.CutPrefix(h, "Bearer ")
			if !ok {
				s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.invalid_token", Severity: security.SeverityLow,
					Message: "Request with an Authorization header that is not a bearer token"})
				httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated", "use a bearer token")
				return
			}
			secret = strings.TrimSpace(secret)
			if r.URL.Path == "/mcp" && looksLikeJWT(secret) {
				u, write, err := s.verifyEntraToken(ctx, secret)
				if err != nil {
					var refused errEntraRefused
					if errors.As(err, &refused) {
						s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.invalid_token", Severity: security.SeverityLow,
							Message: "Entra access token refused on the MCP server", Details: map[string]any{"reason": refused.reason}})
						err = ErrUnauthenticated
					}
					s.authFailed(w, r, err)
					return
				}
				p = Principal{User: u, Entra: true, ReadOnly: !write}
				actor = audit.Actor{ID: &p.User.ID, Type: audit.ActorAPI, Source: audit.SourceAPI}
				goto authenticated
			}
			u, t, err := LookupToken(ctx, s.pool, secret)
			if err != nil {
				if errors.Is(err, ErrUnauthenticated) {
					s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.invalid_token", Severity: security.SeverityLow,
						Message: security.Describe("auth.invalid_token")})
				}
				s.authFailed(w, r, err)
				return
			}
			// OAuth access tokens are issued for the MCP server only (RFC 8707).
			if t.OAuth && r.URL.Path != "/mcp" {
				s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.token_wrong_audience", Severity: security.SeverityLow,
					Message: security.Describe("auth.token_wrong_audience"), ActorID: &u.ID, ActorType: "api", Details: map[string]any{"tokenId": t.ID}})
				w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token", error_description="this token is only valid for /mcp"`)
				httpx.WriteError(w, http.StatusUnauthorized, "invalid_token", "this token is only valid for the MCP server")
				return
			}
			p = Principal{User: u, TokenID: t.ID, ReadOnly: t.ReadOnly}
			actor = audit.Actor{ID: &p.User.ID, Type: audit.ActorAPI, Source: audit.SourceAPI}
			// MCP sends every request as a POST; the MCP server offers
			// read-only tokens only the tools that do not change data.
			if p.ReadOnly && !safeMethod(r.Method) && r.URL.Path != "/mcp" {
				s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.read_only_token", Severity: security.SeverityLow,
					Message: security.Describe("auth.read_only_token"), ActorID: &u.ID, ActorType: "api", Details: map[string]any{"tokenId": t.ID}})
				httpx.WriteError(w, http.StatusForbidden, "read_only_token", "this token is read-only")
				return
			}
		} else if c, err := r.Cookie(SessionCookie); err == nil && c.Value != "" {
			u, err := LookupSession(ctx, s.pool, c.Value, s.sessionTTL())
			if errors.Is(err, ErrUnauthenticated) {
				s.clearCookie(w)
				next.ServeHTTP(w, r)
				return
			}
			if err != nil {
				s.authFailed(w, r, err)
				return
			}
			// Browsers cannot send custom headers cross-site without CORS
			// approval, so requiring one blocks CSRF on cookie-auth requests.
			if !safeMethod(r.Method) && r.Header.Get(CSRFHeader) == "" {
				s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.csrf", Severity: security.SeverityMedium,
					Message: security.Describe("auth.csrf"), ActorID: &u.ID, ActorType: "user"})
				httpx.WriteError(w, http.StatusForbidden, "csrf", "missing "+CSRFHeader+" header")
				return
			}
			p = Principal{User: u}
			actor = audit.Actor{ID: &p.User.ID, Type: audit.ActorUser, Source: audit.SourceUI}
		} else {
			next.ServeHTTP(w, r)
			return
		}

	authenticated:
		groups, err := identity.GroupIDs(ctx, s.pool, p.User.ID)
		if err != nil {
			s.authFailed(w, r, err)
			return
		}
		p.GroupIDs = groups
		ctx = WithPrincipal(audit.WithActor(ctx, actor), p)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Service) authFailed(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, ErrUnauthenticated) {
		if r.URL.Path == "/mcp" {
			w.Header().Set("WWW-Authenticate", MCPChallenge(s.baseURL, `error="invalid_token"`))
		}
		httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated", "invalid or expired credentials")
		return
	}
	s.log.ErrorContext(r.Context(), "authentication failed", "error", err)
	httpx.WriteError(w, http.StatusInternalServerError, "internal", "internal server error")
}

type providerInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

func (s *Service) handleProviders(w http.ResponseWriter, r *http.Request) {
	out := struct {
		Providers     []providerInfo `json:"providers"`
		DevLogin      bool           `json:"devLogin"`
		LocalLogin    bool           `json:"localLogin"`
		PasswordReset bool           `json:"passwordReset"`
	}{Providers: []providerInfo{}, DevLogin: s.devLogin, LocalLogin: s.localOn(), PasswordReset: s.localOn() && s.emailOn()}
	for _, c := range s.providerList() {
		out.Providers = append(out.Providers, providerInfo{ID: c.ID, Name: c.Name, Type: c.Type})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Service) handleLogin(w http.ResponseWriter, r *http.Request) {
	p, ok := s.provider(r.PathValue("provider"))
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "unknown identity provider")
		return
	}
	oauth, _, err := p.init(r.Context())
	if err != nil {
		s.log.ErrorContext(r.Context(), "identity provider unavailable", "provider", p.cfg.ID, "error", err)
		s.loginError(w, r, "provider_unavailable")
		return
	}
	state, nonce, verifier := randomToken(24), randomToken(24), oauth2.GenerateVerifier()
	_, err = s.pool.Exec(r.Context(), `
		INSERT INTO oidc_states (state, provider, nonce, verifier, redirect_to, expires_at)
		VALUES ($1, $2, $3, $4, $5, now() + $6::interval)`,
		state, p.cfg.ID, nonce, verifier, SafeRedirect(r.URL.Query().Get("redirect")), loginStateTTL.String())
	if err != nil {
		s.log.ErrorContext(r.Context(), "store login state", "error", err)
		s.loginError(w, r, "internal")
		return
	}
	http.Redirect(w, r, oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("nonce", nonce)), http.StatusFound)
}

func (s *Service) handleCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, ok := s.provider(r.PathValue("provider"))
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "unknown identity provider")
		return
	}
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		s.log.WarnContext(ctx, "identity provider returned an error", "provider", p.cfg.ID, "error", e, "description", q.Get("error_description"))
		s.loginError(w, r, "provider_error")
		return
	}

	var nonce, verifier, redirectTo string
	err := s.pool.QueryRow(ctx, `
		DELETE FROM oidc_states WHERE state = $1 AND provider = $2 AND expires_at > now()
		RETURNING nonce, verifier, redirect_to`, q.Get("state"), p.cfg.ID).Scan(&nonce, &verifier, &redirectTo)
	if errors.Is(err, pgx.ErrNoRows) {
		s.loginError(w, r, "expired")
		return
	}
	if err != nil {
		s.log.ErrorContext(ctx, "load login state", "error", err)
		s.loginError(w, r, "internal")
		return
	}

	oauth, verifierOIDC, err := p.init(ctx)
	if err != nil {
		s.loginError(w, r, "provider_unavailable")
		return
	}
	tok, err := oauth.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(verifier))
	if err != nil {
		s.log.WarnContext(ctx, "code exchange failed", "provider", p.cfg.ID, "error", err)
		s.loginError(w, r, "exchange_failed")
		return
	}
	rawID, _ := tok.Extra("id_token").(string)
	idTok, err := verifierOIDC.Verify(ctx, rawID)
	if err != nil || idTok.Nonce != nonce {
		s.log.WarnContext(ctx, "id token rejected", "provider", p.cfg.ID, "error", err)
		s.loginError(w, r, "invalid_token")
		return
	}
	login, overage, err := p.claims(idTok)
	if err != nil {
		s.log.WarnContext(ctx, "could not read token claims", "provider", p.cfg.ID, "error", err)
		s.loginError(w, r, "invalid_token")
		return
	}
	if overage {
		if s.groups != nil && s.groups.Enabled(p.cfg.ID) {
			groups, err := s.groups.UserGroups(ctx, p.cfg.ID, login.Subject)
			if err != nil {
				s.log.WarnContext(ctx, "could not read groups from Microsoft Graph", "provider", p.cfg.ID, "subject", login.Subject, "error", err)
			} else {
				login.Groups = groups
			}
		} else {
			s.log.WarnContext(ctx, errGroupOverage.Error(), "provider", p.cfg.ID, "subject", login.Subject)
		}
	}
	s.finishLogin(w, r, login, redirectTo)
}

// finishLogin provisions the user, starts a session and redirects.
func (s *Service) finishLogin(w http.ResponseWriter, r *http.Request, login identity.Login, redirectTo string) {
	ctx := audit.WithActor(r.Context(), audit.SystemActor)
	var token, userID string
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		u, err := identity.UpsertLogin(ctx, tx, login, s.loginOptions())
		if err != nil {
			return err
		}
		userID = u.ID
		token, err = CreateSession(ctx, tx, u.ID, s.sessionTTL(), r.UserAgent(), clientIP(r))
		return err
	})
	switch {
	case errors.Is(err, identity.ErrDisabled):
		s.loginError(w, r, "disabled")
		return
	case errors.Is(err, identity.ErrEmailUnverified):
		s.log.WarnContext(ctx, "sign-in refused: unverified email", "provider", login.Provider, "subject", login.Subject)
		s.loginError(w, r, "email_unverified")
		return
	case errors.Is(err, identity.ErrAccountLinked):
		s.log.WarnContext(ctx, "sign-in refused: email belongs to a user of another provider", "provider", login.Provider, "subject", login.Subject)
		s.loginError(w, r, "account_linked")
		return
	case err != nil:
		s.log.ErrorContext(ctx, "login failed", "provider", login.Provider, "error", err)
		s.loginError(w, r, "internal")
		return
	}
	s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.login", Severity: security.SeverityInfo,
		Message: "Signed in with single sign-on", ActorID: &userID, ActorType: "user", Details: map[string]any{"method": "sso", "provider": security.Truncate(login.Provider, 64)}})
	s.setCookie(w, token)
	http.Redirect(w, r, redirectTo, http.StatusFound)
}

func (s *Service) setCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int((7 * 24 * time.Hour).Seconds()), // server-side expiry is authoritative
	})
}

func (s *Service) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(SessionCookie); err == nil {
		if err := DeleteSession(r.Context(), s.pool, c.Value); err != nil {
			s.log.ErrorContext(r.Context(), "delete session", "error", err)
		}
	}
	s.clearCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// handleDevLogin signs in as any email. Only registered in dev mode.
func (s *Service) handleDevLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email  string   `json:"email"`
		Name   string   `json:"name"`
		Groups []string `json:"groups"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if !strings.Contains(body.Email, "@") {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "email is required")
		return
	}
	login := identity.Login{Provider: "dev", Subject: strings.ToLower(body.Email), Email: body.Email, EmailVerified: true, Name: body.Name, Groups: body.Groups}
	s.finishLogin(w, r, login, "/")
}

func (s *Service) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode})
}

// SafeRedirect returns path if it is a local path, otherwise "/".
func SafeRedirect(path string) string {
	if path == "" || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.Contains(path, "\\") {
		return "/"
	}
	u, err := url.Parse(path)
	if err != nil || u.IsAbs() || u.Host != "" {
		return "/"
	}
	return path
}

// loginError sends the browser back to the sign-in page with an error code
// and logs failures that are not ProWiki's own.
func (s *Service) loginError(w http.ResponseWriter, r *http.Request, code string) {
	sev := security.SeverityLow
	switch code {
	case "internal", "provider_unavailable":
		sev = ""
	case "invalid_token", "account_linked", "disabled":
		sev = security.SeverityMedium
	}
	if sev != "" {
		s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.sso_failed", Severity: sev,
			Message: "Single sign-on failed: " + strings.ReplaceAll(code, "_", " "),
			Details: map[string]any{"reason": code, "provider": security.Truncate(r.PathValue("provider"), 64)}})
	}
	redirectLoginError(w, r, code)
}

func redirectLoginError(w http.ResponseWriter, r *http.Request, code string) {
	http.Redirect(w, r, "/login?error="+url.QueryEscape(code), http.StatusFound)
}

// clientIP is the client's address, also behind Fly.io's proxy.
func clientIP(r *http.Request) string {
	return security.ClientIP(r)
}

// logSecurity writes a security event; failures are logged and never fail
// the request.
func (s *Service) logSecurity(r *http.Request, ev security.Event) {
	security.LogRequest(r, s.pool, s.log, ev)
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}
