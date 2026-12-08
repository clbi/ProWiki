package server

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/mstemplates"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/spacetypes"
)

func (a *api) spaceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/spaces", a.handleListSpaces)
	mux.HandleFunc("POST /api/v1/spaces", a.handleCreateSpace)
	mux.HandleFunc("GET /api/v1/space-templates", a.handleSpaceTemplates)
	mux.HandleFunc("GET /api/v1/space-types", a.handleSpaceTypes)
	mux.HandleFunc("GET /api/v1/spaces/{key}", a.handleGetSpace)
	mux.HandleFunc("PATCH /api/v1/spaces/{key}", a.handleUpdateSpace)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}", a.handleDeleteSpace)
	mux.HandleFunc("GET /api/v1/archived-spaces", a.handleListArchivedSpaces)
	mux.HandleFunc("POST /api/v1/spaces/{key}/archive", a.handleArchiveSpace)
	mux.HandleFunc("POST /api/v1/spaces/{key}/unarchive", a.handleUnarchiveSpace)
	mux.HandleFunc("GET /api/v1/spaces/{key}/contents", a.handleSpaceContents)
	mux.HandleFunc("GET /api/v1/spaces/{key}/members", a.handleListMembers)
	mux.HandleFunc("PUT /api/v1/spaces/{key}/members", a.handleSetMember)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/members/{type}/{id}", a.handleRemoveMember)
	mux.HandleFunc("GET /api/v1/spaces/{key}/denied-groups", a.handleListDeniedGroups)
	mux.HandleFunc("PUT /api/v1/spaces/{key}/denied-groups/{id}", a.handleDenyGroup)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/denied-groups/{id}", a.handleAllowGroup)
}

type spaceView struct {
	spaces.Space
	// MyRole is at most viewer while the space is archived.
	MyRole authz.Role `json:"myRole"`
	// CanArchive is true for space admins and global admins, who may
	// archive and restore the space even while it is read-only.
	CanArchive bool `json:"canArchive"`
	// CanDelete is true for superadmins, who may delete the space for good.
	CanDelete bool `json:"canDelete"`
}

// view adds what the caller may do with the space.
func (a *api) view(r *http.Request, p auth.Principal, s spaces.Space, role authz.Role) (spaceView, error) {
	v := spaceView{Space: s, MyRole: role, CanDelete: p.User.IsSuperadmin() && !p.ReadOnly}
	member, _, err := authz.MemberRole(r.Context(), a.pool, p, s.ID)
	v.CanArchive = err == nil && member == authz.RoleAdmin && !p.ReadOnly
	return v, err
}

func (a *api) writeSpace(w http.ResponseWriter, r *http.Request, status int, p auth.Principal, s spaces.Space, role authz.Role) {
	v, err := a.view(r, p, s, role)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, status, v)
}

// loadSpace finds a space by key and checks that the caller may do action.
// It writes the error response and returns false on failure.
func (a *api) loadSpace(w http.ResponseWriter, r *http.Request, action authz.Action) (auth.Principal, spaces.Space, authz.Role, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, spaces.Space{}, authz.RoleNone, false
	}
	s, err := spaces.GetByKey(r.Context(), a.pool, r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return p, s, authz.RoleNone, false
	}
	role, err := authz.SpaceRole(r.Context(), a.pool, p, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return p, s, role, false
	}
	if !role.Allows(authz.ViewSpace) {
		a.fail(w, r, authz.ErrForbidden) // 404: do not reveal the space
		return p, s, role, false
	}
	if !role.Allows(action) {
		if s.ArchivedAt != nil {
			httpx.WriteError(w, http.StatusForbidden, "archived", s.Key+" is archived and read-only; restore it to make changes")
			return p, s, role, false
		}
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "you do not have permission to do this in "+s.Key)
		return p, s, role, false
	}
	return p, s, role, true
}

func (a *api) handleListSpaces(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	filter, args := authz.SpaceFilter(p, "s", 0)
	list, err := spaces.List(r.Context(), a.pool, filter, args)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"spaces":    nonNil(list),
		"canCreate": authz.CanCreateSpace(p, a.sys.Current().MembersCanCreateSpaces),
	})
}

func (a *api) handleCreateSpace(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !authz.CanCreateSpace(p, a.sys.Current().MembersCanCreateSpaces) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "you cannot create spaces")
		return
	}
	var body struct {
		spaces.New
		// Template is a management system template key (G-11).
		Template string `json:"template"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if err := spacetypes.Allowed(body.Type, a.sys.Current().DisabledSpaceTypes, p.User.IsSuperadmin()); err != nil {
		a.fail(w, r, err)
		return
	}
	var s spaces.Space
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		s, err = spacetypes.Create(r.Context(), tx, p.User.ID, body.New, body.Template, time.Now())
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeSpace(w, r, http.StatusCreated, p, s, authz.RoleAdmin)
}

func (a *api) handleGetSpace(w http.ResponseWriter, r *http.Request) {
	p, s, role, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	a.writeSpace(w, r, http.StatusOK, p, s, role)
}

func (a *api) handleUpdateSpace(w http.ResponseWriter, r *http.Request) {
	p, s, role, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	var body spaces.Update
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		s, err = spaces.Apply(r.Context(), tx, s, body)
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeSpace(w, r, http.StatusOK, p, s, role)
}

func (a *api) handleListMembers(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	members, err := spaces.Members(r.Context(), a.pool, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"members": nonNil(members)})
}

func (a *api) handleSetMember(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	var body struct {
		PrincipalType string `json:"principalType"`
		PrincipalID   string `json:"principalId"`
		Role          string `json:"role"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	role, err := authz.ParseRole(body.Role)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	err = db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return spaces.SetMember(r.Context(), tx, s.ID, body.PrincipalType, body.PrincipalID, role)
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleRemoveMember(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return spaces.RemoveMember(r.Context(), tx, s.ID, r.PathValue("type"), r.PathValue("id"))
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleListDeniedGroups lists the groups denied the space. Only space
// admins see it, so denied members learn nothing from it.
func (a *api) handleListDeniedGroups(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	groups, err := spaces.DeniedGroups(r.Context(), a.pool, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"groups": nonNil(groups)})
}

func (a *api) handleDenyGroup(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return spaces.DenyGroup(r.Context(), tx, p, s.ID, r.PathValue("id"))
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleAllowGroup(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return spaces.AllowGroup(r.Context(), tx, s.ID, r.PathValue("id"))
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSpaceTypes lists the space types the caller may create.
func (a *api) handleSpaceTypes(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"types": spacetypes.Offered(a.sys.Current().DisabledSpaceTypes, p.User.IsSuperadmin())})
}

// handleSpaceTemplates lists the management system templates a new space
// can start from (G-11).
func (a *api) handleSpaceTemplates(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireUser(w, r); !ok {
		return
	}
	list, err := mstemplates.Library()
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"templates": list})
}

// loadArchiveSpace loads the space in the path for archiving or restoring
// it, which space admins and global admins may do even while it is
// read-only.
func (a *api) loadArchiveSpace(w http.ResponseWriter, r *http.Request) (auth.Principal, spaces.Space, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, spaces.Space{}, false
	}
	s, err := spaces.GetByKey(r.Context(), a.pool, r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return p, s, false
	}
	member, _, err := authz.MemberRole(r.Context(), a.pool, p, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return p, s, false
	}
	if !member.Allows(authz.ViewSpace) {
		a.fail(w, r, authz.ErrForbidden)
		return p, s, false
	}
	if member != authz.RoleAdmin || p.ReadOnly {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "only space admins can archive or restore "+s.Key)
		return p, s, false
	}
	return p, s, true
}

func (a *api) handleArchiveSpace(w http.ResponseWriter, r *http.Request) {
	a.setArchived(w, r, spaces.Archive)
}

func (a *api) handleUnarchiveSpace(w http.ResponseWriter, r *http.Request) {
	a.setArchived(w, r, spaces.Unarchive)
}

func (a *api) setArchived(w http.ResponseWriter, r *http.Request, change func(context.Context, identity.DB, spaces.Space) (spaces.Space, error)) {
	p, s, ok := a.loadArchiveSpace(w, r)
	if !ok {
		return
	}
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		s, err = change(r.Context(), tx, s)
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	role, err := authz.SpaceRole(r.Context(), a.pool, p, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeSpace(w, r, http.StatusOK, p, s, role)
}

// handleListArchivedSpaces lists the archived spaces the caller can see,
// so they can be opened read-only or restored.
func (a *api) handleListArchivedSpaces(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	filter, args := authz.SpaceFilter(p, "s", 0)
	list, err := spaces.ListArchived(r.Context(), a.pool, filter, args)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]spaceView, 0, len(list))
	for _, s := range list {
		role, err := authz.SpaceRole(r.Context(), a.pool, p, s.ID)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		v, err := a.view(r, p, s, role)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, v)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"spaces": out})
}

// loadDeleteSpace loads the space in the path for a superadmin, who alone
// may delete spaces.
func (a *api) loadDeleteSpace(w http.ResponseWriter, r *http.Request) (spaces.Space, bool) {
	p, ok := requireSuperadmin(w, r)
	if !ok {
		return spaces.Space{}, false
	}
	if p.ReadOnly {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "read-only tokens cannot delete spaces")
		return spaces.Space{}, false
	}
	s, err := spaces.GetByKey(r.Context(), a.pool, r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return s, false
	}
	return s, true
}

// handleSpaceContents counts what a space holds, for the delete dialog.
func (a *api) handleSpaceContents(w http.ResponseWriter, r *http.Request) {
	s, ok := a.loadDeleteSpace(w, r)
	if !ok {
		return
	}
	c, err := spaces.Count(r.Context(), a.pool, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

// handleDeleteSpace deletes a space and everything in it for good. The
// body must repeat the space key: {"confirm": "KEY"}.
func (a *api) handleDeleteSpace(w http.ResponseWriter, r *http.Request) {
	s, ok := a.loadDeleteSpace(w, r)
	if !ok {
		return
	}
	var body struct {
		Confirm string `json:"confirm"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var stored []attachments.Object
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		stored, err = spaces.Delete(r.Context(), tx, s, body.Confirm)
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.purge(r.Context(), "space delete", stored)
	w.WriteHeader(http.StatusNoContent)
}

// purge removes files kept outside Postgres whose rows a committed delete
// removed. Failures leave unreferenced objects behind and are logged.
func (a *api) purge(ctx context.Context, what string, stored []attachments.Object) {
	if len(stored) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer cancel()
	if failed := a.files().Purge(ctx, stored); failed > 0 {
		a.log.Warn(what+": some stored attachments were not removed", "failed", failed, "total", len(stored))
	}
}
