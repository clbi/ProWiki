package items_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/notify"
	"github.com/clbi/prowiki/internal/outbound"
	"github.com/clbi/prowiki/internal/spaces"
)

// Every kind of item write goes through the change pipeline, so hooks,
// webhooks, notifications and the audit log see all of them, deletes and
// comments included.
func TestChangePipeline(t *testing.T) {
	pool, s, u := setup(t, "management-system")
	var kinds []string
	items.OnChange(func(_ context.Context, _ identity.DB, c items.ItemChange) error {
		if c.Item.SpaceID == s.ID {
			kinds = append(kinds, c.Kind)
		}
		return nil
	})
	sub, err := outbound.Create(ctx, pool, s.ID, u.ID, outbound.Input{Name: "all", URL: "https://example.com/hook", Events: outbound.Events})
	if err != nil {
		t.Fatal(err)
	}
	watcher, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: "w", Email: "w@x.se"}, identity.LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := spaces.SetMember(ctx, pool, s.ID, "user", watcher.ID, authz.RoleViewer); err != nil {
		t.Fatal(err)
	}

	it, err := items.Create(ctx, pool, s.ID, u.ID, items.New{Type: "nonconformity", Title: "Missing log review"})
	if err != nil {
		t.Fatal(err)
	}
	if err := items.Watch(ctx, pool, it, watcher.ID); err != nil {
		t.Fatal(err)
	}
	if it, err = items.Update(ctx, pool, it.ID, items.Patch{"title": json.RawMessage(`"Missing log reviews"`)}); err != nil {
		t.Fatal(err)
	}
	if it, err = items.Move(ctx, pool, it.ID, "Review", authz.RoleEditor); err != nil {
		t.Fatal(err)
	}
	if _, err := items.AddComment(ctx, pool, it, u.ID, json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Looks fixed"}]}]}`)); err != nil {
		t.Fatal(err)
	}
	// An update that changes nothing records nothing.
	if _, err := items.Update(ctx, pool, it.ID, items.Patch{"title": json.RawMessage(`"Missing log reviews"`)}); err != nil {
		t.Fatal(err)
	}
	if err := items.Delete(ctx, pool, it.ID); err != nil {
		t.Fatal(err)
	}

	want := []string{items.ChangeCreated, items.ChangeUpdated, items.ChangeTransitioned, items.ChangeCommented, items.ChangeDeleted}
	if !slices.Equal(kinds, want) {
		t.Fatalf("hook saw %v, want %v", kinds, want)
	}

	sends, err := outbound.Sends(ctx, pool, sub.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	var events []string
	for _, x := range sends {
		events = append(events, x.Event)
	}
	slices.Sort(events)
	if w := []string{"item.commented", "item.created", "item.deleted", "item.transitioned", "item.updated"}; !slices.Equal(events, w) {
		t.Fatalf("webhooks %v, want %v", events, w)
	}

	ns, _, err := notify.List(ctx, pool, watcher.ID, false, 20)
	if err != nil {
		t.Fatal(err)
	}
	var bodies []string
	for _, n := range ns {
		bodies = append(bodies, n.Body)
	}
	for _, b := range []string{"moved it from Open to Review", "deleted it"} {
		if !slices.Contains(bodies, b) {
			t.Errorf("watcher notifications %q lack %q", bodies, b)
		}
	}

	var actions []string
	rows, err := pool.Query(ctx, `SELECT action FROM audit_log WHERE space_id = $1 AND (action LIKE 'item.%' OR action = 'comment.create') ORDER BY occurred_at`, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		actions = append(actions, a)
	}
	if w := []string{"item.create", "item.update", "item.transition", "comment.create", "item.delete"}; !slices.Equal(actions, w) {
		t.Fatalf("audit %v, want %v", actions, w)
	}
}
