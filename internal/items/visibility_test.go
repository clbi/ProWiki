package items_test

import (
	"slices"
	"testing"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/spaces"
)

// Visible is the one item visibility check behind every list, search,
// count and export, so it is tested as SQL against real rows.
func TestVisible(t *testing.T) {
	pool, s, u := setup(t, "management-system")
	person := func(sub string, role authz.Role) auth.Principal {
		t.Helper()
		usr, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: sub, Email: sub + "@x.se"}, identity.LoginOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if role != authz.RoleNone {
			if err := spaces.SetMember(ctx, pool, s.ID, "user", usr.ID, role); err != nil {
				t.Fatal(err)
			}
		}
		return auth.Principal{User: usr}
	}
	viewer, outsider := person("viewer", authz.RoleViewer), person("outsider", authz.RoleNone)
	owner := auth.Principal{User: u}

	var groupID string
	if err := pool.QueryRow(ctx, `INSERT INTO groups (name) VALUES ('auditors') RETURNING id`).Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	// Tasks are restricted to auditors; severity on nonconformities too.
	if _, err := pool.Exec(ctx, `INSERT INTO item_restrictions (type_id, principal_type, principal_id)
		SELECT id, 'group', $2 FROM item_types WHERE space_id = $1 AND key = 'task'`, s.ID, groupID); err != nil {
		t.Fatal(err)
	}
	var ncType string
	if err := pool.QueryRow(ctx, `UPDATE field_definitions f SET restricted_groups = ARRAY[$2::uuid] FROM item_types t
		WHERE t.id = f.item_type_id AND t.space_id = $1 AND t.key = 'nonconformity' AND f.key = 'severity' RETURNING t.id`, s.ID, groupID).Scan(&ncType); err != nil {
		t.Fatal(err)
	}
	create := func(typ, title string) items.Item {
		t.Helper()
		it, err := items.Create(ctx, pool, s.ID, u.ID, items.New{Type: typ, Title: title})
		if err != nil {
			t.Fatal(err)
		}
		return it
	}
	create("nonconformity", "Open")
	create("task", "Restricted")
	gone := create("nonconformity", "Deleted")
	if _, err := pool.Exec(ctx, `UPDATE items SET deleted_at = now() WHERE id = $1`, gone.ID); err != nil {
		t.Fatal(err)
	}

	titles := func(p auth.Principal, sc items.Scope) []string {
		t.Helper()
		sc.ArgOffset = 1
		cond, args := items.As(p).Visible(sc)
		rows, err := pool.Query(ctx, `SELECT i.title FROM items i JOIN spaces s ON s.id = i.space_id WHERE i.title <> $1 AND `+cond+` ORDER BY i.title`,
			append([]any{""}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var x string
			if err := rows.Scan(&x); err != nil {
				t.Fatal(err)
			}
			out = append(out, x)
		}
		return out
	}
	check := func(name string, got, want []string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Fatalf("%s: got %v, want %v", name, got, want)
		}
	}
	check("owner", titles(owner, items.Scope{}), []string{"Open", "Restricted"})
	check("viewer", titles(viewer, items.Scope{}), []string{"Open"})
	check("outsider", titles(outsider, items.Scope{}), nil)
	check("viewer by key", titles(viewer, items.Scope{SpaceKey: " isms "}), []string{"Open"})
	check("viewer other space", titles(viewer, items.Scope{SpaceKey: "NOPE"}), nil)

	// Archived spaces drop out of cross-space lists, but stay reachable by
	// space and from an opened item.
	if _, err := pool.Exec(ctx, `UPDATE spaces SET archived_at = now() WHERE id = $1`, s.ID); err != nil {
		t.Fatal(err)
	}
	check("archived", titles(viewer, items.Scope{}), nil)
	check("archived by id", titles(viewer, items.Scope{SpaceID: s.ID}), []string{"Open"})
	check("archived related", titles(viewer, items.Scope{IncludeArchived: true}), []string{"Open"})

	hidden, err := items.As(viewer).HiddenByField(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(hidden["severity"], []string{ncType}) {
		t.Fatalf("viewer hidden fields: %v", hidden)
	}
	if hidden, err := items.As(owner).HiddenByField(ctx, pool); err != nil || len(hidden) != 0 {
		t.Fatalf("owner hidden fields: %v %v", hidden, err)
	}
}
