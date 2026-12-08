package auth

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/security"
)

// Mailer sends plain-text email. notify.Mailer satisfies it.
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// SetMailer lets the service email password reset links. Without one, or
// with emailEnabled false, users cannot reset their own password and an
// admin hands out the link instead.
func (s *Service) SetMailer(m Mailer, emailEnabled bool) {
	s.mailer = m
	s.emailEnabled = emailEnabled && m != nil
}

// LocalAccounts reports whether email and password sign-in is enabled.
func (s *Service) LocalAccounts() bool { return s.localOn() }

func (s *Service) localRoutes(mux *http.ServeMux) {
	// Registered always, since a superadmin can turn local accounts on and
	// off at runtime; they answer 404 while it is off.
	on := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !s.localOn() {
				httpx.WriteError(w, http.StatusNotFound, "local_accounts_disabled", "password sign-in is turned off")
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("POST /auth/password/login", on(s.handlePasswordLogin))
	mux.HandleFunc("GET /auth/password/token", on(s.handlePasswordToken))
	mux.HandleFunc("POST /auth/password/set", on(s.handleSetPassword))
	mux.HandleFunc("POST /auth/password/forgot", on(s.handleForgotPassword))
	mux.HandleFunc("POST /auth/password/change", on(s.handleChangePassword))
}

// requireJSON blocks cross-site form posts to the anonymous endpoints: a
// browser only sends application/json cross-site after a CORS preflight.
func requireJSON(w http.ResponseWriter, r *http.Request) bool {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "application/json" {
		httpx.WriteError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "send application/json")
		return false
	}
	return true
}

func (s *Service) handlePasswordLogin(w http.ResponseWriter, r *http.Request) {
	if !requireJSON(w, r) {
		return
	}
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	ctx := r.Context()
	ip := clientIP(r)
	attempt := map[string]any{"email": loggedEmail(body.Email), "method": "password"}
	if err := checkRateLimit(ctx, s.pool, body.Email, ip); err != nil {
		if errors.Is(err, ErrRateLimited) {
			s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.rate_limited", Severity: security.SeverityMedium,
				Message: security.Describe("auth.rate_limited"), Details: attempt})
		}
		s.passwordError(w, r, err)
		return
	}
	if len(body.Password) > 4*MaxPasswordLength {
		s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.login_failed", Severity: security.SeverityMedium,
			Message: "Failed sign-in with an oversized password", Details: attempt})
		s.passwordError(w, r, ErrInvalidCredentials)
		return
	}
	u, err := CheckPassword(ctx, s.pool, body.Email, body.Password)
	if errors.Is(err, ErrInvalidCredentials) {
		if err := recordFailure(ctx, s.pool, "email:"+strings.ToLower(strings.TrimSpace(body.Email)), "ip:"+ip); err != nil {
			s.log.ErrorContext(ctx, "record sign-in failure", "error", err)
		}
		s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.login_failed", Severity: security.SeverityLow,
			Message: "Failed sign-in: wrong email or password", Details: attempt})
	}
	if errors.Is(err, identity.ErrDisabled) {
		s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.disabled_account", Severity: security.SeverityMedium,
			Message: security.Describe("auth.disabled_account"), Details: attempt})
	}
	if err != nil {
		s.passwordError(w, r, err)
		return
	}
	if err := clearFailures(ctx, s.pool, u.Email); err != nil {
		s.log.ErrorContext(ctx, "clear sign-in failures", "error", err)
	}
	s.startSession(w, r, u)
}

// startSession signs u in and answers 204 with the session cookie.
func (s *Service) startSession(w http.ResponseWriter, r *http.Request, u identity.User) {
	ctx := r.Context()
	token, err := CreateSession(ctx, s.pool, u.ID, s.sessionTTL(), r.UserAgent(), clientIP(r))
	if err == nil {
		_, err = s.pool.Exec(ctx, `UPDATE users SET last_login_at = now() WHERE id = $1`, u.ID)
	}
	if err != nil {
		s.passwordError(w, r, err)
		return
	}
	s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.login", Severity: security.SeverityInfo,
		Message: "Signed in with a password", ActorID: &u.ID, ActorType: "user", Details: map[string]any{"method": "password"}})
	s.setCookie(w, token)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handlePasswordToken(w http.ResponseWriter, r *http.Request) {
	t, err := LookupPasswordToken(r.Context(), s.pool, r.URL.Query().Get("token"))
	if err != nil {
		s.passwordError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"email": t.User.Email, "displayName": t.User.DisplayName, "purpose": t.Purpose})
}

func (s *Service) handleSetPassword(w http.ResponseWriter, r *http.Request) {
	if !requireJSON(w, r) {
		return
	}
	var body struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var u identity.User
	err := db.WithTx(r.Context(), s.pool, func(tx pgx.Tx) error {
		var err error
		u, err = SetPasswordWithToken(r.Context(), tx, body.Token, body.Password)
		return err
	})
	if errors.Is(err, ErrTokenInvalid) {
		s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.login_failed", Severity: security.SeverityLow,
			Message: "Invalid or expired set-password link used"})
	}
	if err != nil {
		s.passwordError(w, r, err)
		return
	}
	s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.password_set", Severity: security.SeverityInfo,
		Message: security.Describe("auth.password_set"), ActorID: &u.ID, ActorType: "user"})
	s.startSession(w, r, u)
}

func (s *Service) handleForgotPassword(w http.ResponseWriter, r *http.Request) {
	if !requireJSON(w, r) {
		return
	}
	var body struct {
		Email string `json:"email"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if !s.emailOn() {
		httpx.WriteError(w, http.StatusNotFound, "email_disabled", "email is not configured; ask an administrator for a reset link")
		return
	}
	ctx := r.Context()
	ip := clientIP(r)
	if err := checkRateLimit(ctx, s.pool, body.Email, ip); err != nil {
		if errors.Is(err, ErrRateLimited) {
			s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.rate_limited", Severity: security.SeverityMedium,
				Message: "Password reset blocked after repeated requests", Details: map[string]any{"email": loggedEmail(body.Email)}})
		}
		s.passwordError(w, r, err)
		return
	}
	s.logSecurity(r, security.Event{Category: security.CategoryAuth, Event: "auth.password_reset_request", Severity: security.SeverityInfo,
		Message: security.Describe("auth.password_reset_request"), Details: map[string]any{"email": loggedEmail(body.Email)}})
	// Each request counts as a failure so the endpoint cannot be used to
	// flood an inbox. The answer is the same whether or not the user exists.
	if err := recordFailure(ctx, s.pool, "email:"+strings.ToLower(strings.TrimSpace(body.Email)), "ip:"+ip); err != nil {
		s.passwordError(w, r, err)
		return
	}
	if err := s.sendReset(ctx, body.Email); err != nil {
		s.log.ErrorContext(ctx, "send password reset", "error", err)
	}
	w.WriteHeader(http.StatusNoContent)
}

// sendReset emails a reset link to an active user who has a password or no
// identity provider login. Users who only sign in through an identity
// provider cannot add a password this way, so the provider's policies stay
// in force.
func (s *Service) sendReset(ctx context.Context, email string) error {
	var userID, addr string
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.email FROM users u
		WHERE lower(u.email) = lower($1) AND u.status = 'active'
		  AND (u.password_hash IS NOT NULL OR NOT EXISTS (SELECT 1 FROM user_identities i WHERE i.user_id = u.id))`,
		strings.TrimSpace(email)).Scan(&userID, &addr)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	token, err := CreatePasswordToken(ctx, s.pool, userID, PurposeReset, nil)
	if err != nil {
		return err
	}
	subject, text := PasswordEmail(PurposeReset, PasswordLink(s.baseURL, token))
	return s.mailer.Send(ctx, addr, subject, text)
}

func (s *Service) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	p, ok := PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated", "sign in first")
		return
	}
	c, err := r.Cookie(SessionCookie)
	if p.TokenID != "" || err != nil {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "change your password from a browser session")
		return
	}
	var body struct {
		Current  string `json:"current"`
		Password string `json:"password"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	err = db.WithTx(r.Context(), s.pool, func(tx pgx.Tx) error {
		return ChangePassword(r.Context(), tx, p.User, body.Current, body.Password, c.Value)
	})
	if err != nil {
		s.passwordError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) passwordError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrInvalidCredentials):
		httpx.WriteError(w, http.StatusUnauthorized, "invalid_credentials", err.Error())
	case errors.Is(err, ErrRateLimited):
		w.Header().Set("Retry-After", fmt.Sprint(int(failureWindow.Seconds())))
		httpx.WriteError(w, http.StatusTooManyRequests, "rate_limited", err.Error())
	case errors.Is(err, identity.ErrDisabled):
		httpx.WriteError(w, http.StatusForbidden, "disabled", "this account is disabled")
	case errors.Is(err, ErrTokenInvalid):
		httpx.WriteError(w, http.StatusGone, "invalid_token", err.Error())
	case errors.Is(err, identity.ErrInvalid):
		httpx.WriteError(w, http.StatusBadRequest, "invalid", strings.TrimPrefix(err.Error(), identity.ErrInvalid.Error()+": "))
	default:
		s.log.ErrorContext(r.Context(), "password sign-in failed", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "internal server error")
	}
}

// BootstrapAdmin makes sure the bootstrap admin can sign in with a local
// account: it creates the user if needed and, while the user has no
// password, returns a one-time link to set one. It returns "" when there is
// nothing to do.
func (s *Service) BootstrapAdmin(ctx context.Context) (string, error) {
	email := s.opts.BootstrapAdminEmail
	if !s.localOn() || email == "" {
		return "", nil
	}
	var link string
	ctx = audit.WithActor(ctx, audit.SystemActor)
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var userID string
		var hash *string
		var federated bool
		err := tx.QueryRow(ctx, `
			SELECT id, password_hash, EXISTS (SELECT 1 FROM user_identities i WHERE i.user_id = users.id)
			FROM users WHERE lower(email) = lower($1)`, email).Scan(&userID, &hash, &federated)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			u, err := identity.CreateUser(ctx, tx, identity.NewUser{Email: email, DisplayName: email, GlobalRole: identity.RoleSuperadmin})
			if err != nil {
				return err
			}
			userID = u.ID
		case err != nil:
			return err
		default:
			// The bootstrap admin is always a superadmin, so a lost role
			// can be restored by restarting with the address set.
			if _, err := tx.Exec(ctx, `UPDATE users SET global_role = 'superadmin', updated_at = now()
				WHERE id = $1 AND global_role <> 'superadmin'`, userID); err != nil {
				return err
			}
			if hash != nil || federated {
				return nil // can already sign in
			}
		}
		token, err := createPasswordToken(ctx, tx, userID, PurposeInvite, 24*time.Hour, nil)
		if err != nil {
			return err
		}
		link = PasswordLink(s.baseURL, token)
		return nil
	})
	return link, err
}

// loggedEmail is a typed email address as the security log keeps it.
func loggedEmail(email string) string {
	return security.Truncate(strings.TrimSpace(email), 200)
}
