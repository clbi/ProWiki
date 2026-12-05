package server

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/contracts"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/mstemplates"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/support"
	"github.com/clbi/prowiki/internal/vendors"
)

func (a *api) spaceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/spaces", a.handleListSpaces)
	mux.HandleFunc("POST /api/v1/spaces", a.handleCreateSpace)
	mux.HandleFunc("GET /api/v1/space-templates", a.handleSpaceTemplates)
	mux.HandleFunc("GET /api/v1/spaces/{key}", a.handleGetSpace)
	mux.HandleFunc("PATCH /api/v1/spaces/{key}", a.handleUpdateSpace)
	mux.HandleFunc("GET /api/v1/spaces/{key}/members", a.handleListMembers)
	mux.HandleFunc("PUT /api/v1/spaces/{key}/members", a.handleSetMember)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/members/{type}/{id}", a.handleRemoveMember)
}

type spaceView struct {
	spaces.Space
	MyRole authz.Role `json:"myRole"`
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
	var tmpl *mstemplates.Template
	if body.Template != "" {
		if body.Type != "management-system" {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "templates are for management system spaces")
			return
		}
		t, err := mstemplates.Get(body.Template)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		tmpl = &t
	}
	var s spaces.Space
	err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		var err error
		if s, err = spaces.Create(r.Context(), tx, p.User.ID, body.New); err != nil {
			return err
		}
		if err := items.SeedDefaults(r.Context(), tx, s.ID, s.Type); err != nil {
			return err
		}
		if s.Type == "support" {
			if err := support.SeedSpace(r.Context(), tx, s.ID, s.Key, p.User.ID); err != nil {
				return err
			}
		}
		if s.Type == "contracts" {
			if err := contracts.SeedSpace(r.Context(), tx, s.ID, s.Key, p.User.ID, time.Now().UTC()); err != nil {
				return err
			}
		}
		if s.Type == vendors.SpaceType {
			if err := vendors.SeedSpace(r.Context(), tx, s.ID, s.Key, p.User.ID, time.Now()); err != nil {
				return err
			}
		}
		if tmpl != nil {
			return mstemplates.Apply(r.Context(), tx, *tmpl, s.ID, s.Key, p.User.ID, time.Now())
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, spaceView{Space: s, MyRole: authz.RoleAdmin})
}

func (a *api) handleGetSpace(w http.ResponseWriter, r *http.Request) {
	_, s, role, ok := a.loadSpace(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, spaceView{Space: s, MyRole: role})
}

func (a *api) handleUpdateSpace(w http.ResponseWriter, r *http.Request) {
	_, s, role, ok := a.loadSpace(w, r, authz.AdminSpace)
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
	httpx.WriteJSON(w, http.StatusOK, spaceView{Space: s, MyRole: role})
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
