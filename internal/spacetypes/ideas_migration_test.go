package spacetypes_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/testdb"
)

// Migration 00046 moves ideas from product spaces into one ideas space,
// keeping their old keys as aliases and their members.
func TestIdeasMigration(t *testing.T) {
	ctx := audit.WithActor(context.Background(), audit.SystemActor)
	pool, schema := testdb.Empty(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := db.MigrateTo(ctx, pool, schema, 45, log); err != nil {
		t.Fatal(err)
	}
	owner, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: "o", Email: "o@x.se"}, identity.LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: "v", Email: "v@x.se"}, identity.LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Product spaces as they were before 00046: with the Idea type.
	product := func(key string) spaces.Space {
		s, err := spaces.Create(ctx, pool, owner.ID, spaces.New{Key: key, Name: key, Type: "product"})
		if err != nil {
			t.Fatal(err)
		}
		if err := items.SeedKit(ctx, pool, s.ID, items.ProductKit()); err != nil {
			t.Fatal(err)
		}
		if err := items.SeedDiscovery(ctx, pool, s.ID); err != nil {
			t.Fatal(err)
		}
		return s
	}
	a, b, empty := product("PA"), product("PB"), product("PC")
	if _, err := pool.Exec(ctx, `INSERT INTO space_members (space_id, principal_type, principal_id, role) VALUES ($1, 'user', $2, 'viewer'), ($3, 'user', $2, 'editor')`,
		a.ID, viewer.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	story, err := items.Create(ctx, pool, a.ID, owner.ID, items.New{Type: "story", Title: "A story"})
	if err != nil {
		t.Fatal(err)
	}
	ideaA, err := items.Create(ctx, pool, a.ID, owner.ID, items.New{Type: "idea", Title: "Swish",
		Fields: map[string]json.RawMessage{"reach": json.RawMessage(`10`), "impact": json.RawMessage(`1`), "confidence": json.RawMessage(`100`), "effort": json.RawMessage(`1`)}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := items.Move(ctx, pool, ideaA.ID, "Evaluating", authz.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	ideaA2, err := items.Create(ctx, pool, a.ID, owner.ID, items.New{Type: "idea", Title: "Klarna"})
	if err != nil {
		t.Fatal(err)
	}
	ideaB, err := items.Create(ctx, pool, b.ID, owner.ID, items.New{Type: "idea", Title: "Apple Pay"})
	if err != nil {
		t.Fatal(err)
	}

	if err := db.Migrate(ctx, pool, schema, log); err != nil {
		t.Fatal(err)
	}

	var ideas spaces.Space
	if err := pool.QueryRow(ctx, `SELECT id, key, type FROM spaces WHERE type = 'ideas'`).Scan(&ideas.ID, &ideas.Key, &ideas.Type); err != nil {
		t.Fatal(err)
	}
	if ideas.Key != "IDEAS" {
		t.Fatalf("ideas space key %q", ideas.Key)
	}
	got, err := items.GetByKey(ctx, pool, ideaA.Key)
	if err != nil || got.ID != ideaA.ID || got.SpaceID != ideas.ID || got.Key != "IDEAS-1" || got.StatusName != "Evaluating" ||
		got.Score == nil || *got.Score != 10 || got.TypeKey != "idea" {
		t.Fatalf("moved idea by old key: %v %+v", err, got)
	}
	for _, x := range []items.Item{ideaA2, ideaB} {
		got, err := items.GetByKey(ctx, pool, x.Key)
		if err != nil || got.ID != x.ID || got.SpaceID != ideas.ID || got.StatusName != "New" {
			t.Fatalf("moved %s: %v %+v", x.Key, err, got)
		}
	}
	if got, err := items.GetByKey(ctx, pool, story.Key); err != nil || got.SpaceID != a.ID {
		t.Fatalf("story stays: %v %+v", err, got)
	}
	// New ideas continue the numbering; screening still creates tasks.
	n, err := items.Create(ctx, pool, ideas.ID, owner.ID, items.New{Type: "idea", Title: "New one",
		Fields: map[string]json.RawMessage{"personal_data": json.RawMessage(`true`)}})
	if err != nil || n.Key != "IDEAS-4" {
		t.Fatalf("new idea: %v %+v", err, n)
	}
	if links, err := items.Links(ctx, pool, n.ID, "true", nil); err != nil || len(links) != 1 {
		t.Fatalf("screening task: %v %+v", err, links)
	}
	// Members of the source spaces, highest role.
	var role string
	if err := pool.QueryRow(ctx, `SELECT role FROM space_members WHERE space_id = $1 AND principal_id = $2`, ideas.ID, viewer.ID).Scan(&role); err != nil || role != "editor" {
		t.Fatalf("viewer's role: %v %q", err, role)
	}
	// Product spaces no longer have an Idea type or Discovery workflow.
	for _, s := range []spaces.Space{a, b, empty} {
		if _, err := items.GetType(ctx, pool, s.ID, "idea"); err == nil {
			t.Errorf("%s still has an idea type", s.Key)
		}
		var n int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM workflows WHERE space_id = $1`, s.ID).Scan(&n)
		if n != 1 {
			t.Errorf("%s has %d workflows", s.Key, n)
		}
	}
}
