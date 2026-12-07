package authz_test

import (
	"context"
	"testing"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/testdb"
)

var ctx = audit.WithActor(context.Background(), audit.SystemActor)

// TestPermissionMatrix is the permission test matrix from ADR 0004. Every
// principal kind is checked against every action, both through SpaceRole
// and through the SQL filter used by list queries.
func TestPermissionMatrix(t *testing.T) {
	pool := testdb.New(t)
	user := func(email string, admin bool) identity.User {
		opts := identity.LoginOptions{}
		if admin {
			opts.BootstrapAdminEmail = email
		}
		u, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: email, Email: email}, opts)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	globalAdmin := user("root@x.se", true)
	owner := user("owner@x.se", false)
	editorViaGroup := user("editor@x.se", false)
	viewer := user("viewer@x.se", false)
	outsider := user("outsider@x.se", false)
	guest := user("guest@x.se", false)
	if _, err := pool.Exec(ctx, `UPDATE users SET global_role = 'guest' WHERE id = $1`, guest.ID); err != nil {
		t.Fatal(err)
	}
	guest.GlobalRole = identity.RoleGuest

	editors, err := identity.CreateGroup(ctx, pool, "Editors", "")
	if err != nil {
		t.Fatal(err)
	}
	space, err := spaces.Create(ctx, pool, owner.ID, spaces.New{Key: "PAY", Name: "Payments", Type: "product"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := spaces.Create(ctx, pool, outsider.ID, spaces.New{Key: "HR", Name: "HR"})
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range []struct {
		typ, id string
		role    authz.Role
	}{
		{"group", editors.ID, authz.RoleEditor},
		{"user", viewer.ID, authz.RoleViewer},
		{"user", guest.ID, authz.RoleViewer},
	} {
		if err := spaces.SetMember(ctx, pool, space.ID, g.typ, g.id, g.role); err != nil {
			t.Fatal(err)
		}
	}

	type row struct {
		name      string
		p         auth.Principal
		role      authz.Role
		canCreate bool
	}
	rows := []row{
		{"global admin", auth.Principal{User: globalAdmin}, authz.RoleAdmin, true},
		{"space creator", auth.Principal{User: owner}, authz.RoleAdmin, true},
		{"editor via group", auth.Principal{User: editorViaGroup, GroupIDs: []string{editors.ID}}, authz.RoleEditor, true},
		{"editor without group", auth.Principal{User: editorViaGroup}, authz.RoleNone, true},
		{"direct viewer", auth.Principal{User: viewer}, authz.RoleViewer, true},
		{"member without grant", auth.Principal{User: outsider}, authz.RoleNone, true},
		{"guest with viewer grant", auth.Principal{User: guest}, authz.RoleViewer, false},
		{"read-only token of editor", auth.Principal{User: editorViaGroup, GroupIDs: []string{editors.ID}, ReadOnly: true}, authz.RoleViewer, false},
		{"read-only token of admin", auth.Principal{User: globalAdmin, ReadOnly: true}, authz.RoleAdmin, false},
	}
	actions := []struct {
		name string
		a    authz.Action
		min  authz.Role
	}{
		{"view", authz.ViewSpace, authz.RoleViewer},
		{"edit", authz.EditContent, authz.RoleEditor},
		{"admin", authz.AdminSpace, authz.RoleAdmin},
	}

	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			got, err := authz.SpaceRole(ctx, pool, r.p, space.ID)
			if err != nil {
				t.Fatal(err)
			}
			// Global admins keep admin in SpaceRole; read-only enforcement for
			// them happens in the auth middleware, which rejects writes.
			if got != r.role {
				t.Fatalf("SpaceRole = %v, want %v", got, r.role)
			}
			for _, a := range actions {
				_, err := authz.Require(ctx, pool, r.p, space.ID, a.a)
				if allowed := err == nil; allowed != (r.role >= a.min) {
					t.Errorf("%s: allowed=%v, want %v", a.name, allowed, r.role >= a.min)
				}
			}
			if got := authz.CanCreateSpace(r.p, true); got != r.canCreate {
				t.Errorf("CanCreateSpace = %v, want %v", got, r.canCreate)
			}

			filter, args := authz.SpaceFilter(r.p, "s", 0)
			list, err := spaces.List(ctx, pool, filter, args)
			if err != nil {
				t.Fatal(err)
			}
			seesPay, seesHR := false, false
			for _, s := range list {
				seesPay = seesPay || s.ID == space.ID
				seesHR = seesHR || s.ID == other.ID
			}
			if seesPay != (r.role >= authz.RoleViewer) {
				t.Errorf("list contains PAY = %v", seesPay)
			}
			// HR was created by the outsider, who is its admin.
			if seesHR != (r.p.User.IsAdmin() || r.p.User.ID == outsider.ID) {
				t.Errorf("list contains HR = %v", seesHR)
			}
		})
	}

	if authz.CanCreateSpace(auth.Principal{User: outsider}, false) {
		t.Error("members must not create spaces when the setting is off")
	}
}
