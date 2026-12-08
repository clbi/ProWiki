package authz_test

import (
	"errors"
	"testing"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/notify"
	"github.com/clbi/prowiki/internal/pages"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/testdb"
)

// TestDeniedGroup checks that a group denied a space wins over every
// grant, in SpaceRole, list filters, page visibility and notifications,
// while global admins keep access.
func TestDeniedGroup(t *testing.T) {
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
	root := user("root@x.se", true)
	owner := user("owner@x.se", false)
	direct := user("direct@x.se", false)   // direct editor, also in Contractors
	viaGroup := user("group@x.se", false)  // editor through Staff, also in Contractors
	staffOnly := user("staff@x.se", false) // only in Staff

	staff, err := identity.CreateGroup(ctx, pool, "Staff", "")
	if err != nil {
		t.Fatal(err)
	}
	contractors, err := identity.CreateGroup(ctx, pool, "Contractors", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []struct{ g, u string }{
		{staff.ID, viaGroup.ID}, {staff.ID, staffOnly.ID},
		{contractors.ID, direct.ID}, {contractors.ID, viaGroup.ID}, {contractors.ID, root.ID},
	} {
		if err := identity.AddGroupMember(ctx, pool, m.g, m.u); err != nil {
			t.Fatal(err)
		}
	}
	space, err := spaces.Create(ctx, pool, owner.ID, spaces.New{Key: "SEC", Name: "Security", Type: "product"})
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range []struct {
		typ, id string
		role    authz.Role
	}{
		{"user", direct.ID, authz.RoleEditor},
		{"group", staff.ID, authz.RoleEditor},
		{"group", contractors.ID, authz.RoleViewer}, // the deny wins over this too
	} {
		if err := spaces.SetMember(ctx, pool, space.ID, g.typ, g.id, g.role); err != nil {
			t.Fatal(err)
		}
	}
	page, err := pages.Create(ctx, pool, space.ID, owner.ID, pages.New{Title: "Runbook"})
	if err != nil {
		t.Fatal(err)
	}

	principals := map[string]auth.Principal{
		"root":      {User: root, GroupIDs: []string{contractors.ID}},
		"owner":     {User: owner},
		"direct":    {User: direct, GroupIDs: []string{contractors.ID}},
		"viaGroup":  {User: viaGroup, GroupIDs: []string{staff.ID, contractors.ID}},
		"staffOnly": {User: staffOnly, GroupIDs: []string{staff.ID}},
	}
	ownerP := principals["owner"]
	open := func(p auth.Principal, spaceID string) (spaces.Opened, error) {
		return spaces.As(p).OpenID(ctx, pool, spaceID)
	}
	denyAs := func(_ *testing.T, p auth.Principal, spaceID, groupID string) error {
		o, err := open(p, spaceID)
		if err != nil {
			return err
		}
		return o.DenyGroup(ctx, pool, groupID)
	}
	allowAs := func(_ *testing.T, p auth.Principal, spaceID, groupID string) error {
		o, err := open(p, spaceID)
		if err != nil {
			return err
		}
		return o.AllowGroup(ctx, pool, groupID)
	}

	if err := denyAs(t, principals["direct"], space.ID, contractors.ID); err == nil {
		t.Fatal("a member must not deny a group they belong to")
	}
	if err := denyAs(t, ownerP, space.ID, contractors.ID); err != nil {
		t.Fatal(err)
	}
	if err := denyAs(t, ownerP, space.ID, contractors.ID); err != nil {
		t.Fatalf("denying twice: %v", err)
	}
	denied, err := spaces.DeniedGroups(ctx, pool, space.ID)
	if err != nil || len(denied) != 1 || denied[0].Name != "Contractors" {
		t.Fatalf("DeniedGroups = %+v, %v", denied, err)
	}

	want := map[string]authz.Role{
		"root": authz.RoleAdmin, "owner": authz.RoleAdmin,
		"direct": authz.RoleNone, "viaGroup": authz.RoleNone, "staffOnly": authz.RoleEditor,
	}
	for name, p := range principals {
		t.Run(name, func(t *testing.T) {
			got, err := authz.SpaceRole(ctx, pool, p, space.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got != want[name] {
				t.Fatalf("SpaceRole = %v, want %v", got, want[name])
			}
			filter, args := authz.SpaceFilter(p, "s", 0)
			list, err := spaces.List(ctx, pool, filter, args)
			if err != nil {
				t.Fatal(err)
			}
			if sees := len(list) == 1; sees != (want[name] > authz.RoleNone) {
				t.Errorf("space listed = %v", sees)
			}
			acc, err := authz.PageAccessFor(ctx, pool, p, page.ID)
			if err != nil {
				t.Fatal(err)
			}
			vis, err := authz.VisiblePages(ctx, pool, p, []string{page.ID})
			if err != nil {
				t.Fatal(err)
			}
			if acc.CanView != (want[name] > authz.RoleNone) || vis[page.ID] != acc.CanView {
				t.Errorf("page: CanView = %v, visible = %v", acc.CanView, vis[page.ID])
			}
		})
	}

	reached, err := notify.SendTo(ctx, pool, notify.Target{PageID: page.ID, SpaceID: space.ID, Title: "Runbook", Link: "/x"},
		notify.KindMention, owner.ID, "", []string{root.ID, direct.ID, viaGroup.ID, staffOnly.ID})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, id := range reached {
		got[id] = true
	}
	if !got[root.ID] || !got[staffOnly.ID] || got[direct.ID] || got[viaGroup.ID] {
		t.Errorf("notified %v; want root and staffOnly only", reached)
	}

	if err := allowAs(t, ownerP, space.ID, contractors.ID); err != nil {
		t.Fatal(err)
	}
	if r, _ := authz.SpaceRole(ctx, pool, principals["direct"], space.ID); r != authz.RoleEditor {
		t.Errorf("after allow: SpaceRole = %v, want editor", r)
	}
	if err := allowAs(t, ownerP, space.ID, contractors.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("allowing again: %v, want not found", err)
	}
}
