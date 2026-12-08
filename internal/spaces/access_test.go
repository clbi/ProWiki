package spaces_test

import (
	"errors"
	"testing"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/testdb"
)

func TestAccess(t *testing.T) {
	pool := testdb.New(t)
	user := func(sub string, role string) auth.Principal {
		u, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: sub, Email: sub + "@x.se"}, identity.LoginOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if role != "" {
			if _, err := pool.Exec(ctx, `UPDATE users SET global_role = $2 WHERE id = $1`, u.ID, role); err != nil {
				t.Fatal(err)
			}
			u.GlobalRole = role
		}
		return auth.Principal{User: u}
	}
	admin := user("admin", "")
	editor := user("editor", "")
	outsider := user("outsider", "")
	super := user("super", identity.RoleSuperadmin)
	s, err := spaces.Create(ctx, pool, admin.User.ID, spaces.New{Key: "PAY", Name: "Payments"})
	if err != nil {
		t.Fatal(err)
	}
	if err := spaces.SetMember(ctx, pool, s.ID, "user", editor.User.ID, authz.RoleEditor); err != nil {
		t.Fatal(err)
	}

	if _, err := spaces.As(outsider).Open(ctx, pool, "pay"); !errors.Is(err, authz.ErrForbidden) {
		t.Fatalf("outsider open: %v", err)
	}
	if _, err := spaces.As(admin).Open(ctx, pool, "NOPE"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("missing space: %v", err)
	}

	ed, err := spaces.As(editor).Open(ctx, pool, "pay")
	if err != nil {
		t.Fatal(err)
	}
	if ed.Role != authz.RoleEditor || ed.CanArchive || ed.CanDelete {
		t.Fatalf("editor: %+v", ed)
	}
	if err := ed.Require(authz.EditContent); err != nil {
		t.Fatalf("editor edit: %v", err)
	}
	if err := ed.Require(authz.AdminSpace); !errors.Is(err, authz.ErrDenied) || errors.Is(err, spaces.ErrArchived) {
		t.Fatalf("editor admin: %v", err)
	}
	if _, err := ed.Archive(ctx, pool); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("editor archive: %v", err)
	}
	if _, err := ed.Delete(ctx, pool, "PAY"); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("editor delete: %v", err)
	}
	if err := ed.RequireCRM(authz.CRMView); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("CRM in a general space: %v", err)
	}

	ad, err := spaces.As(admin).Open(ctx, pool, "PAY")
	if err != nil {
		t.Fatal(err)
	}
	if !ad.CanArchive || ad.CanDelete {
		t.Fatalf("admin: %+v", ad)
	}
	ad, err = ad.Archive(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if ad.ArchivedAt == nil || ad.Role != authz.RoleViewer {
		t.Fatalf("archived as admin: %+v", ad)
	}

	ed, err = spaces.As(editor).Open(ctx, pool, "PAY")
	if err != nil {
		t.Fatal(err)
	}
	err = ed.Require(authz.EditContent)
	var ae spaces.ArchivedError
	if !errors.Is(err, spaces.ErrArchived) || !errors.Is(err, authz.ErrDenied) || !errors.As(err, &ae) || ae.Key != "PAY" {
		t.Fatalf("edit archived space: %v", err)
	}
	if err := ed.Require(authz.ViewSpace); err != nil {
		t.Fatalf("view archived space: %v", err)
	}

	ro := admin
	ro.ReadOnly = true
	roOpen, err := spaces.As(ro).Open(ctx, pool, "PAY")
	if err != nil {
		t.Fatal(err)
	}
	if roOpen.CanArchive {
		t.Fatal("read-only token may archive")
	}

	ad, err = ad.Unarchive(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if ad.Role != authz.RoleAdmin {
		t.Fatalf("restored admin role: %v", ad.Role)
	}

	sp, err := spaces.As(super).OpenID(ctx, pool, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !sp.CanDelete {
		t.Fatalf("superadmin: %+v", sp)
	}
	if _, err := sp.Contents(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.Delete(ctx, pool, "PAY"); err != nil {
		t.Fatal(err)
	}
}
