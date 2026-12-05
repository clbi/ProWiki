package server

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/identity"
)

func (a *api) userRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/users", a.handleAdminListUsers)
	mux.HandleFunc("POST /api/v1/admin/users", a.handleAdminCreateUser)
	mux.HandleFunc("PATCH /api/v1/admin/users/{id}", a.handleAdminUpdateUser)
	mux.HandleFunc("POST /api/v1/admin/users/{id}/password-link", a.handleAdminPasswordLink)
	mux.HandleFunc("GET /api/v1/groups/{id}/members", a.handleGroupMembers)
	mux.HandleFunc("POST /api/v1/groups/{id}/members", a.handleAddGroupMember)
	mux.HandleFunc("DELETE /api/v1/groups/{id}/members/{user}", a.handleRemoveGroupMember)
}

func (a *api) handleGroupMembers(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	list, err := identity.GroupMembers(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"members": nonNil(list)})
}

func (a *api) handleAddGroupMember(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var body struct {
		UserID string `json:"userId"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return identity.AddGroupMember(r.Context(), tx, r.PathValue("id"), body.UserID)
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleRemoveGroupMember(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return identity.RemoveGroupMember(r.Context(), tx, r.PathValue("id"), r.PathValue("user"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	users, err := identity.ListUsers(r.Context(), a.pool, r.URL.Query().Get("q"), 500)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for i := range users {
		users[i].Providers = nonNil(users[i].Providers)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"users": nonNil(users), "localAccounts": a.sys.Current().LocalAccounts, "emailEnabled": a.emailEnabled()})
}

// passwordLink is returned when an admin invites a user or resets a password.
// The link is always returned so the admin can pass it on when email is off.
type passwordLink struct {
	Link      string `json:"link"`
	Purpose   string `json:"purpose"`
	EmailSent bool   `json:"emailSent"`
}

func (a *api) handleAdminCreateUser(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	if !a.requireLocalAccounts(w) {
		return
	}
	var body struct {
		Email       string `json:"email"`
		DisplayName string `json:"displayName"`
		GlobalRole  string `json:"globalRole"`
		SendEmail   *bool  `json:"sendEmail"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if body.GlobalRole == identity.RoleSuperadmin && !p.User.IsSuperadmin() {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "only a superadmin can grant the superadmin role")
		return
	}
	var u identity.User
	var token string
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		u, err = identity.CreateUser(r.Context(), tx, identity.NewUser{Email: body.Email, DisplayName: body.DisplayName, GlobalRole: body.GlobalRole})
		if err != nil {
			return err
		}
		token, err = auth.CreatePasswordToken(r.Context(), tx, u.ID, auth.PurposeInvite, &p.User.ID)
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	link := a.sendPasswordLink(r.Context(), u, token, auth.PurposeInvite, body.SendEmail == nil || *body.SendEmail)
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"user": u, "invite": link})
}

func (a *api) handleAdminUpdateUser(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	var body struct {
		DisplayName *string `json:"displayName"`
		GlobalRole  *string `json:"globalRole"`
		Status      *string `json:"status"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	if id == p.User.ID && ((body.GlobalRole != nil && *body.GlobalRole != p.User.GlobalRole) || (body.Status != nil && *body.Status != "active")) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "you cannot change your own role or disable yourself")
		return
	}
	if !a.canManageUser(w, r, p, id) {
		return
	}
	if body.GlobalRole != nil && *body.GlobalRole == identity.RoleSuperadmin && !p.User.IsSuperadmin() {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "only a superadmin can grant the superadmin role")
		return
	}
	var u identity.User
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		u, err = identity.UpdateUser(r.Context(), tx, id, identity.UserPatch{DisplayName: body.DisplayName, GlobalRole: body.GlobalRole, Status: body.Status})
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"user": u})
}

// handleAdminPasswordLink makes a new invite (user has no password yet) or
// reset link for a user.
func (a *api) handleAdminPasswordLink(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	if !a.requireLocalAccounts(w) {
		return
	}
	var body struct {
		SendEmail *bool `json:"sendEmail"`
	}
	if r.ContentLength != 0 && !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if !a.canManageUser(w, r, p, r.PathValue("id")) {
		return
	}
	var u identity.User
	var token, purpose string
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		if u, err = identity.GetUser(r.Context(), tx, r.PathValue("id")); err != nil {
			return err
		}
		if u.Status != "active" {
			return fmt.Errorf("%w: enable the user first", identity.ErrInvalid)
		}
		has, err := auth.HasPassword(r.Context(), tx, u.ID)
		if err != nil {
			return err
		}
		purpose = auth.PurposeReset
		if !has {
			purpose = auth.PurposeInvite
		}
		token, err = auth.CreatePasswordToken(r.Context(), tx, u.ID, purpose, &p.User.ID)
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a.sendPasswordLink(r.Context(), u, token, purpose, body.SendEmail == nil || *body.SendEmail))
}

// canManageUser writes 403 and returns false when an admin who is not a
// superadmin tries to change a superadmin, or set their password, which
// would let them take over the account.
func (a *api) canManageUser(w http.ResponseWriter, r *http.Request, p auth.Principal, id string) bool {
	if p.User.IsSuperadmin() {
		return true
	}
	u, err := identity.GetUser(r.Context(), a.pool, id)
	if err != nil {
		a.fail(w, r, err)
		return false
	}
	if u.IsSuperadmin() {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "only a superadmin can change a superadmin")
		return false
	}
	return true
}

func (a *api) requireLocalAccounts(w http.ResponseWriter) bool {
	if !a.sys.Current().LocalAccounts {
		httpx.WriteError(w, http.StatusNotFound, "local_accounts_disabled", "password sign-in is turned off; a superadmin can turn it on under System settings")
		return false
	}
	return true
}

func (a *api) sendPasswordLink(ctx context.Context, u identity.User, token, purpose string, send bool) passwordLink {
	out := passwordLink{Link: auth.PasswordLink(a.baseURL, token), Purpose: purpose}
	if send && a.emailEnabled() && a.mailer != nil {
		subject, body := auth.PasswordEmail(purpose, out.Link)
		if err := a.mailer.Send(ctx, u.Email, subject, body); err != nil {
			a.log.WarnContext(ctx, "could not email password link", "user", u.ID, "error", err)
		} else {
			out.EmailSent = true
		}
	}
	return out
}
