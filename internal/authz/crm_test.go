package authz_test

import (
	"errors"
	"testing"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/testdb"
)

// TestCRMMatrix is the CRM permission matrix: each role against each action.
func TestCRMMatrix(t *testing.T) {
	actions := []authz.CRMAction{authz.CRMView, authz.CRMEdit, authz.CRMDelete, authz.CRMPipeline}
	want := map[string][]bool{
		"":               {false, false, false, false},
		"nonsense":       {false, false, false, false},
		authz.CRMViewer:  {true, false, false, false},
		authz.CRMEditor:  {true, true, false, false},
		authz.CRMManager: {true, true, true, true},
	}
	for role, row := range want {
		for i, a := range actions {
			if got := authz.CRMAllows(role, a); got != row[i] {
				t.Errorf("role %q action %d: got %v, want %v", role, a, got, row[i])
			}
		}
		if authz.CRMAllows(role, 0) {
			t.Errorf("role %q allows the zero action", role)
		}
	}
	if authz.ValidCRMRole("") || authz.ValidCRMRole("admin") || !authz.ValidCRMRole(authz.CRMManager) {
		t.Fatal("ValidCRMRole")
	}
}

// RequireCRM reads the role from crm_access: admins get nothing without a
// grant, disabled users lose theirs, and denials say why.
func TestRequireCRM(t *testing.T) {
	pool := testdb.New(t)
	user := func(sub string) auth.Principal {
		t.Helper()
		u, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: sub, Email: sub + "@x.se"}, identity.LoginOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return auth.Principal{User: u}
	}
	admin, viewer := user("admin"), user("viewer")
	if _, err := pool.Exec(ctx, `UPDATE users SET global_role = 'superadmin' WHERE id = $1`, admin.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO crm_access (user_id, role, granted_by) VALUES ($1, 'viewer', $2)`, viewer.User.ID, admin.User.ID); err != nil {
		t.Fatal(err)
	}

	err := authz.RequireCRM(ctx, pool, admin, authz.CRMView)
	if !errors.Is(err, authz.ErrDenied) || err.Error() != "not allowed: CRM access required; a superadmin grants it" {
		t.Fatalf("superadmin without a grant: %v", err)
	}
	if err := authz.RequireCRM(ctx, pool, viewer, authz.CRMView); err != nil {
		t.Fatalf("viewer views: %v", err)
	}
	err = authz.RequireCRM(ctx, pool, viewer, authz.CRMEdit)
	if !errors.Is(err, authz.ErrDenied) || err.Error() != "not allowed: your CRM role does not allow this" {
		t.Fatalf("viewer edits: %v", err)
	}
	if role, err := authz.CRMRole(ctx, pool, viewer); err != nil || role != authz.CRMViewer {
		t.Fatalf("CRMRole: %q %v", role, err)
	}
	if role, err := authz.CRMRole(ctx, pool, auth.Principal{}); err != nil || role != "" {
		t.Fatalf("CRMRole without a user: %q %v", role, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET status = 'disabled' WHERE id = $1`, viewer.User.ID); err != nil {
		t.Fatal(err)
	}
	if err := authz.RequireCRM(ctx, pool, viewer, authz.CRMView); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("disabled viewer: %v", err)
	}
}
