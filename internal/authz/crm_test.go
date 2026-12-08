package authz_test

import (
	"errors"
	"testing"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/testdb"
)

// TestCRMMatrix is the CRM permission matrix: each space role against each
// action.
func TestCRMMatrix(t *testing.T) {
	actions := []authz.CRMAction{authz.CRMView, authz.CRMEdit, authz.CRMDelete, authz.CRMPipeline, authz.CRMErase}
	want := map[authz.Role][]bool{
		authz.RoleNone:   {false, false, false, false, false},
		authz.RoleViewer: {true, false, false, false, false},
		authz.RoleEditor: {true, true, false, false, false},
		authz.RoleAdmin:  {true, true, true, true, true},
	}
	for role, row := range want {
		for i, a := range actions {
			if got := authz.CRMAllows(role, a); got != row[i] {
				t.Errorf("role %v action %d: got %v, want %v", role, a, got, row[i])
			}
		}
		if authz.CRMAllows(role, 0) {
			t.Errorf("role %v allows the zero action", role)
		}
	}
	if err := authz.RequireCRM(authz.RoleNone, authz.CRMView); !errors.Is(err, authz.ErrForbidden) {
		t.Fatalf("no role: %v", err)
	}
	if err := authz.RequireCRM(authz.RoleViewer, authz.CRMEdit); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("viewer edits: %v", err)
	}
	if err := authz.RequireCRM(authz.RoleEditor, authz.CRMEdit); err != nil {
		t.Fatalf("editor edits: %v", err)
	}
}

// BestCRMRole is the highest role in any active CRM space; other space
// types and archived CRM spaces do not count.
func TestBestCRMRole(t *testing.T) {
	pool := testdb.New(t)
	user := func(sub string) auth.Principal {
		t.Helper()
		u, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: sub, Email: sub + "@x.se"}, identity.LoginOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return auth.Principal{User: u}
	}
	p := user("seller")
	space := func(key, typ, role string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO spaces (key, name, type) VALUES ($1, $1, $2) RETURNING id`, key, typ).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO space_members (space_id, principal_type, principal_id, role) VALUES ($1, 'user', $2, $3)`, id, p.User.ID, role); err != nil {
			t.Fatal(err)
		}
		return id
	}
	check := func(want authz.Role) {
		t.Helper()
		if got, err := authz.BestCRMRole(ctx, pool, p); err != nil || got != want {
			t.Fatalf("BestCRMRole: %v %v, want %v", got, err, want)
		}
	}
	space("PROD", "product", "admin")
	check(authz.RoleNone)
	space("SALES", "crm", "viewer")
	check(authz.RoleViewer)
	north := space("NORTH", "crm", "admin")
	check(authz.RoleAdmin)
	if _, err := pool.Exec(ctx, `UPDATE spaces SET archived_at = now() WHERE id = $1`, north); err != nil {
		t.Fatal(err)
	}
	check(authz.RoleViewer)

	// A group grant counts, a denied group wins over it, and a read-only
	// token stays at viewer.
	var group string
	if err := pool.QueryRow(ctx, `INSERT INTO groups (name) VALUES ('Sellers') RETURNING id`).Scan(&group); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO group_members (group_id, user_id, source) VALUES ($1, $2, 'local')`, group, p.User.ID); err != nil {
		t.Fatal(err)
	}
	south := space("SOUTH", "crm", "viewer")
	if _, err := pool.Exec(ctx, `INSERT INTO space_members (space_id, principal_type, principal_id, role) VALUES ($1, 'group', $2, 'editor')`, south, group); err != nil {
		t.Fatal(err)
	}
	p.GroupIDs = []string{group}
	check(authz.RoleEditor)
	p.ReadOnly = true
	check(authz.RoleViewer)
	p.ReadOnly = false
	if _, err := pool.Exec(ctx, `INSERT INTO space_denied_groups (space_id, group_id) VALUES ($1, $2)`, south, group); err != nil {
		t.Fatal(err)
	}
	check(authz.RoleViewer)

	// Global admins are admins of every active CRM space, member or not.
	admin := user("boss")
	admin.User.GlobalRole = identity.RoleAdmin
	if got, err := authz.BestCRMRole(ctx, pool, admin); err != nil || got != authz.RoleAdmin {
		t.Fatalf("global admin: %v %v", got, err)
	}
	if got, err := authz.BestCRMRole(ctx, pool, auth.Principal{}); err != nil || got != authz.RoleNone {
		t.Fatalf("without a user: %v %v", got, err)
	}
}
