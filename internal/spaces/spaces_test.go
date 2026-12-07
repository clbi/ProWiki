package spaces_test

import (
	"context"
	"errors"
	"testing"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/testdb"
)

var ctx = audit.WithActor(context.Background(), audit.SystemActor)

func TestCreateValidation(t *testing.T) {
	pool := testdb.New(t)
	u, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: "a", Email: "a@x.se"}, identity.LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := spaces.Create(ctx, pool, u.ID, spaces.New{Key: " pay ", Name: "Payments"})
	if err != nil {
		t.Fatal(err)
	}
	if s.Key != "PAY" || s.Type != "general" {
		t.Fatalf("got %+v", s)
	}
	for _, n := range []spaces.New{
		{Key: "P", Name: "x"},
		{Key: "1AB", Name: "x"},
		{Key: "TOOLONGKEY1", Name: "x"},
		{Key: "OK", Name: ""},
		{Key: "OK", Name: "x", Type: "weird"},
	} {
		if _, err := spaces.Create(ctx, pool, u.ID, n); !errors.Is(err, identity.ErrInvalid) {
			t.Errorf("%+v: got %v", n, err)
		}
	}
	if _, err := spaces.Create(ctx, pool, u.ID, spaces.New{Key: "PAY", Name: "Again"}); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("duplicate key: %v", err)
	}
}

func TestLastAdminIsProtected(t *testing.T) {
	pool := testdb.New(t)
	a, _ := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: "a", Email: "a@x.se"}, identity.LoginOptions{})
	b, _ := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: "b", Email: "b@x.se"}, identity.LoginOptions{})
	s, err := spaces.Create(ctx, pool, a.ID, spaces.New{Key: "PAY", Name: "Payments"})
	if err != nil {
		t.Fatal(err)
	}
	if err := spaces.RemoveMember(ctx, pool, s.ID, "user", a.ID); !errors.Is(err, spaces.ErrLastAdmin) {
		t.Fatalf("remove last admin: %v", err)
	}
	if err := spaces.SetMember(ctx, pool, s.ID, "user", a.ID, authz.RoleEditor); !errors.Is(err, spaces.ErrLastAdmin) {
		t.Fatalf("demote last admin: %v", err)
	}
	if err := spaces.SetMember(ctx, pool, s.ID, "user", b.ID, authz.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := spaces.SetMember(ctx, pool, s.ID, "user", a.ID, authz.RoleViewer); err != nil {
		t.Fatalf("demote with another admin: %v", err)
	}
	if err := spaces.SetMember(ctx, pool, s.ID, "user", "00000000-0000-0000-0000-000000000000", authz.RoleViewer); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("unknown user: %v", err)
	}
	members, err := spaces.Members(ctx, pool, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 2 {
		t.Fatalf("members: %+v", members)
	}
}
