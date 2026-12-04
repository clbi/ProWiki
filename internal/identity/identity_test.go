package identity_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/testdb"
)

var ctx = audit.WithActor(context.Background(), audit.SystemActor)

func TestUpsertLoginCreatesAndLinks(t *testing.T) {
	pool := testdb.New(t)
	opts := identity.LoginOptions{DefaultRole: identity.RoleMember}

	u1, err := identity.UpsertLogin(ctx, pool, identity.Login{Provider: "entra", Subject: "s1", Email: "Ada@Example.com", Name: "Ada"}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if u1.GlobalRole != identity.RoleMember || u1.LastLoginAt == nil {
		t.Fatalf("unexpected user %+v", u1)
	}

	// Same email through another provider links to the same user.
	u2, err := identity.UpsertLogin(ctx, pool, identity.Login{Provider: "keycloak", Subject: "k1", Email: "ada@example.com", Name: "Ada L"}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if u2.ID != u1.ID || u2.DisplayName != "Ada L" {
		t.Fatalf("expected linked user, got %+v", u2)
	}

	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'user.create'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("want 1 user.create audit entry, got %d (%v)", n, err)
	}
}

func TestBootstrapAdmin(t *testing.T) {
	pool := testdb.New(t)
	l := identity.Login{Provider: "entra", Subject: "s1", Email: "boss@example.com"}

	u, err := identity.UpsertLogin(ctx, pool, l, identity.LoginOptions{})
	if err != nil || u.GlobalRole != identity.RoleMember {
		t.Fatalf("got %+v %v", u, err)
	}
	u, err = identity.UpsertLogin(ctx, pool, l, identity.LoginOptions{BootstrapAdminEmail: "BOSS@example.com"})
	if err != nil || !u.IsAdmin() {
		t.Fatalf("expected admin, got %+v %v", u, err)
	}
}

func TestDisabledUserCannotLogin(t *testing.T) {
	pool := testdb.New(t)
	l := identity.Login{Provider: "entra", Subject: "s1", Email: "x@example.com"}
	u, err := identity.UpsertLogin(ctx, pool, l, identity.LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET status = 'disabled' WHERE id = $1`, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := identity.UpsertLogin(ctx, pool, l, identity.LoginOptions{}); !errors.Is(err, identity.ErrDisabled) {
		t.Fatalf("got %v", err)
	}
}

func TestIdPGroupSync(t *testing.T) {
	pool := testdb.New(t)
	eng, err := identity.CreateGroup(ctx, pool, "Engineering", "")
	if err != nil {
		t.Fatal(err)
	}
	sec, err := identity.CreateGroup(ctx, pool, "Security", "")
	if err != nil {
		t.Fatal(err)
	}
	local, err := identity.CreateGroup(ctx, pool, "Local", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []identity.Mapping{
		{Provider: "entra", ExternalGroup: "g-eng", GroupID: eng.ID},
		{Provider: "entra", ExternalGroup: "g-sec", GroupID: sec.ID},
		{Provider: "keycloak", ExternalGroup: "g-eng", GroupID: sec.ID},
	} {
		if err := identity.CreateMapping(ctx, pool, m); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := identity.CreateGroup(ctx, pool, "engineering", ""); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("expected conflict for duplicate name, got %v", err)
	}

	login := identity.Login{Provider: "entra", Subject: "s1", Email: "dev@example.com", Groups: []string{"g-eng", "unknown"}}
	u, err := identity.UpsertLogin(ctx, pool, login, identity.LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO group_members (group_id, user_id, source) VALUES ($1, $2, 'local')`, local.ID, u.ID); err != nil {
		t.Fatal(err)
	}
	assertGroups(t, pool, u.ID, eng.ID, local.ID)

	// Next login with different IdP groups replaces IdP memberships but keeps local ones.
	login.Groups = []string{"g-sec"}
	if _, err := identity.UpsertLogin(ctx, pool, login, identity.LoginOptions{}); err != nil {
		t.Fatal(err)
	}
	assertGroups(t, pool, u.ID, sec.ID, local.ID)
}

func assertGroups(t *testing.T, db identity.DB, userID string, want ...string) {
	t.Helper()
	got, err := identity.GroupIDs(ctx, db, userID)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("groups = %v, want %v", got, want)
	}
}
