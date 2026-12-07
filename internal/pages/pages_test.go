package pages_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/pages"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/testdb"
)

var ctx = audit.WithActor(context.Background(), audit.SystemActor)

func doc(text string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{
		map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": text}}},
	}})
	return b
}

type fixture struct {
	pool  *pgxpool.Pool
	space spaces.Space
	owner identity.User
}

func setup(t *testing.T) fixture {
	pool := testdb.New(t)
	owner := newUser(t, pool, "owner@x.se")
	s, err := spaces.Create(ctx, pool, owner.ID, spaces.New{Key: "ISMS", Name: "ISMS"})
	if err != nil {
		t.Fatal(err)
	}
	return fixture{pool, s, owner}
}

func newUser(t *testing.T, pool *pgxpool.Pool, email string) identity.User {
	u, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: email, Email: email}, identity.LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func (f fixture) page(t *testing.T, title string, parent *string) pages.Page {
	p, err := pages.Create(ctx, f.pool, f.space.ID, f.owner.ID, pages.New{Title: title, ParentID: parent, Body: doc(title + " body")})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestVersionsAndConflicts(t *testing.T) {
	f := setup(t)
	p := f.page(t, "Policy", nil)
	if p.Version != 1 || p.BodyText != "Policy body" {
		t.Fatalf("created: %+v", p)
	}
	p2, err := pages.Update(ctx, f.pool, p.ID, f.owner.ID, pages.Edit{Title: "Policy v2", Body: doc("new"), BaseVersion: 1})
	if err != nil || p2.Version != 2 {
		t.Fatalf("update: %+v %v", p2, err)
	}
	// A second editor still on version 1 gets a conflict.
	if _, err := pages.Update(ctx, f.pool, p.ID, f.owner.ID, pages.Edit{Title: "Stale", BaseVersion: 1}); !errors.Is(err, pages.ErrVersionConflict) {
		t.Fatalf("stale update: %v", err)
	}
	p3, err := pages.Restore(ctx, f.pool, p.ID, 1, f.owner.ID)
	if err != nil || p3.Version != 3 || p3.Title != "Policy" {
		t.Fatalf("restore: %+v %v", p3, err)
	}
	vs, err := pages.Versions(ctx, f.pool, p.ID)
	if err != nil || len(vs) != 3 || vs[0].Version != 3 {
		t.Fatalf("versions: %+v %v", vs, err)
	}
	v2, err := pages.GetVersion(ctx, f.pool, p.ID, 2)
	if err != nil || v2.Text != "new" {
		t.Fatalf("version 2: %+v %v", v2, err)
	}
}

func TestMoveAndDelete(t *testing.T) {
	f := setup(t)
	a := f.page(t, "A", nil)
	b := f.page(t, "B", nil)
	c := f.page(t, "C", &a.ID)
	d := f.page(t, "D", &c.ID)

	if err := pages.Move(ctx, f.pool, a.ID, &d.ID, 0); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("move under descendant: %v", err)
	}
	if err := pages.Move(ctx, f.pool, b.ID, &a.ID, 0); err != nil {
		t.Fatal(err)
	}
	tree, err := pages.Tree(ctx, f.pool, auth.Principal{User: f.owner}, f.space.ID, authz.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	order := map[string]int{}
	for _, n := range tree {
		order[n.Title] = n.Position
	}
	if order["B"] != 0 || order["C"] != 1 {
		t.Fatalf("positions after move: %+v", order)
	}

	if err := pages.Delete(ctx, f.pool, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pages.Get(ctx, f.pool, d.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("descendant should be deleted: %v", err)
	}
	crumbs, err := pages.Ancestors(ctx, f.pool, b.ID)
	if err != nil || len(crumbs) != 1 || crumbs[0].Title != "A" {
		t.Fatalf("ancestors: %+v %v", crumbs, err)
	}
}

// TestRestrictionMatrix checks inherited view and edit restrictions for
// each kind of principal, through PageAccessFor and through Tree.
func TestRestrictionMatrix(t *testing.T) {
	f := setup(t)
	editorInGroup := newUser(t, f.pool, "in-group@x.se")
	editorOutside := newUser(t, f.pool, "outside@x.se")
	viewer := newUser(t, f.pool, "viewer@x.se")
	hr, err := identity.CreateGroup(ctx, f.pool, "HR", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []identity.User{editorInGroup, editorOutside} {
		if err := spaces.SetMember(ctx, f.pool, f.space.ID, "user", u.ID, authz.RoleEditor); err != nil {
			t.Fatal(err)
		}
	}
	if err := spaces.SetMember(ctx, f.pool, f.space.ID, "user", viewer.ID, authz.RoleViewer); err != nil {
		t.Fatal(err)
	}

	open := f.page(t, "Open", nil)
	secret := f.page(t, "Secret", nil)             // view restricted to HR
	child := f.page(t, "Secret child", &secret.ID) // inherits
	locked := f.page(t, "Locked", nil)             // edit restricted to HR, view open
	if err := pages.SetRestrictions(ctx, f.pool, secret.ID, pages.Restrictions{View: []pages.Principal{{Type: "group", ID: hr.ID}}}); err != nil {
		t.Fatal(err)
	}
	if err := pages.SetRestrictions(ctx, f.pool, locked.ID, pages.Restrictions{Edit: []pages.Principal{{Type: "group", ID: hr.ID}}}); err != nil {
		t.Fatal(err)
	}

	type want struct{ view, edit bool }
	principals := []struct {
		name  string
		p     auth.Principal
		pages map[string]want
	}{
		{"space admin bypasses", auth.Principal{User: f.owner}, map[string]want{
			"Open": {true, true}, "Secret": {true, true}, "Secret child": {true, true}, "Locked": {true, true}}},
		{"editor in HR", auth.Principal{User: editorInGroup, GroupIDs: []string{hr.ID}}, map[string]want{
			"Open": {true, true}, "Secret": {true, true}, "Secret child": {true, true}, "Locked": {true, true}}},
		{"editor outside HR", auth.Principal{User: editorOutside}, map[string]want{
			"Open": {true, true}, "Secret": {false, false}, "Secret child": {false, false}, "Locked": {true, false}}},
		{"viewer", auth.Principal{User: viewer}, map[string]want{
			"Open": {true, false}, "Secret": {false, false}, "Secret child": {false, false}, "Locked": {true, false}}},
		{"read-only token of HR editor", auth.Principal{User: editorInGroup, GroupIDs: []string{hr.ID}, ReadOnly: true}, map[string]want{
			"Open": {true, false}, "Secret": {true, false}, "Secret child": {true, false}, "Locked": {true, false}}},
	}
	ids := map[string]string{"Open": open.ID, "Secret": secret.ID, "Secret child": child.ID, "Locked": locked.ID}

	for _, pr := range principals {
		t.Run(pr.name, func(t *testing.T) {
			for title, w := range pr.pages {
				a, err := authz.PageAccessFor(ctx, f.pool, pr.p, ids[title])
				if err != nil {
					t.Fatal(err)
				}
				if a.CanView != w.view || a.CanEdit != w.edit {
					t.Errorf("%s: view=%v edit=%v, want view=%v edit=%v", title, a.CanView, a.CanEdit, w.view, w.edit)
				}
			}
			role, err := authz.SpaceRole(ctx, f.pool, pr.p, f.space.ID)
			if err != nil {
				t.Fatal(err)
			}
			tree, err := pages.Tree(ctx, f.pool, pr.p, f.space.ID, role)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]bool{}
			for _, n := range tree {
				got[n.Title] = true
				if n.CanEdit != pr.pages[n.Title].edit {
					t.Errorf("tree %s: canEdit=%v", n.Title, n.CanEdit)
				}
			}
			for title, w := range pr.pages {
				if got[title] != w.view {
					t.Errorf("tree contains %s = %v, want %v", title, got[title], w.view)
				}
			}
		})
	}

	// Deleting the only principal in a restriction must not open the page.
	if _, err := f.pool.Exec(ctx, `DELETE FROM groups WHERE id = $1`, hr.ID); err != nil {
		t.Fatal(err)
	}
	a, err := authz.PageAccessFor(ctx, f.pool, auth.Principal{User: editorOutside}, secret.ID)
	if err != nil || a.CanView {
		t.Fatalf("after group deletion: %+v %v", a, err)
	}
}
