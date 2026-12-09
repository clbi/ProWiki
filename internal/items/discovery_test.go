package items_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/spacetypes"
)

func TestScoringModels(t *testing.T) {
	cases := []struct {
		s    items.Scoring
		v    map[string]any
		want *float64
	}{
		{items.Scoring{Model: "rice", Inputs: map[string]string{"reach": "r", "impact": "i", "confidence": "c", "effort": "e"}},
			map[string]any{"r": 1000.0, "i": 2.0, "c": 80.0, "e": 4.0}, ptr(400)},
		{items.Scoring{Model: "rice", Inputs: map[string]string{"reach": "r", "impact": "i", "confidence": "c", "effort": "e"}},
			map[string]any{"r": 1000.0, "i": 2.0, "c": 80.0, "e": 0.0}, nil},
		{items.Scoring{Model: "ice", Inputs: map[string]string{"impact": "i", "confidence": "c", "ease": "e"}},
			map[string]any{"i": 8.0, "c": 5.0, "e": 3}, ptr(120)},
		{items.Scoring{Model: "value_effort", Inputs: map[string]string{"value": "v", "effort": "e"}},
			map[string]any{"v": 10.0, "e": 3.0}, ptr(3.33)},
		{items.Scoring{Model: "weighted", Criteria: []items.Criterion{{Field: "a", Weight: 2}, {Field: "b", Weight: -1}}},
			map[string]any{"a": 5.0, "b": 3.0}, ptr(7)},
		{items.Scoring{Model: "weighted", Criteria: []items.Criterion{{Field: "a", Weight: 2}}}, map[string]any{}, nil},
	}
	for i, c := range cases {
		got := c.s.Score(c.v)
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("case %d: got %v want %v", i, deref(got), deref(c.want))
		}
	}
}

func ptr(f float64) *float64 { return &f }

func deref(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}

func TestDiscoveryFlow(t *testing.T) {
	pool, s, u := setup(t, "ideas")
	prod, err := spaces.Create(ctx, pool, u.ID, spaces.New{Key: "PROD", Name: "Product", Type: "product"})
	if err != nil {
		t.Fatal(err)
	}
	if err := spacetypes.SeedItems(ctx, pool, prod); err != nil {
		t.Fatal(err)
	}
	idea, err := items.Create(ctx, pool, s.ID, u.ID, items.New{Type: "idea", Title: "Pay with Swish",
		Fields: map[string]json.RawMessage{"reach": json.RawMessage(`500`), "impact": json.RawMessage(`2`),
			"confidence": json.RawMessage(`50`), "effort": json.RawMessage(`5`)}})
	if err != nil || idea.StatusName != "New" || idea.Score == nil || *idea.Score != 100 {
		t.Fatalf("create idea: %v %+v", err, idea)
	}
	// Changing an input recalculates the score.
	idea, err = items.Update(ctx, pool, idea.ID, items.Patch{"fields": json.RawMessage(`{"effort":2}`)})
	if err != nil || *idea.Score != 250 {
		t.Fatalf("rescore: %v %v", err, deref(idea.Score))
	}
	// Approval needs the screening answered.
	if _, err := items.Move(ctx, pool, idea.ID, "Approved", authz.RoleEditor); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("approve unscreened: %v", err)
	}
	// Promotion needs approval.
	if _, err := items.Promote(ctx, pool, idea.ID, prod.ID, "epic", authz.RoleEditor); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("promote new idea: %v", err)
	}
	// "Yes" to personal data creates a linked DPIA task; "no" creates nothing.
	idea, err = items.Update(ctx, pool, idea.ID, items.Patch{"fields": json.RawMessage(
		`{"personal_data":true,"security_impact":false,"regulatory_scope":false}`)})
	if err != nil {
		t.Fatal(err)
	}
	links, err := items.Links(ctx, pool, idea.ID, "true", nil)
	if err != nil || len(links) != 1 || links[0].ItemTitle != "DPIA: Pay with Swish" {
		t.Fatalf("follow-up: %v %+v", err, links)
	}
	// Saving again does not create another.
	if _, err := items.Update(ctx, pool, idea.ID, items.Patch{"fields": json.RawMessage(`{"personal_data":true,"reach":600}`)}); err != nil {
		t.Fatal(err)
	}
	if links, _ = items.Links(ctx, pool, idea.ID, "true", nil); len(links) != 1 {
		t.Fatalf("follow-up created twice: %+v", links)
	}
	if _, err := items.Move(ctx, pool, idea.ID, "Approved", authz.RoleEditor); err != nil {
		t.Fatal(err)
	}
	// An ideas space has no epics: the epic goes to a product space.
	if _, err := items.Promote(ctx, pool, idea.ID, "", "epic", authz.RoleEditor); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("promote within the ideas space: %v", err)
	}
	epic, err := items.Promote(ctx, pool, idea.ID, prod.ID, "epic", authz.RoleEditor)
	if err != nil || epic.TypeKey != "epic" || epic.Title != "Pay with Swish" || epic.SpaceID != prod.ID {
		t.Fatalf("promote: %v %+v", err, epic)
	}
	idea, _ = items.Get(ctx, pool, idea.ID)
	if idea.StatusName != "Promoted" || idea.PromotedToKey == nil || *idea.PromotedToKey != epic.Key {
		t.Fatalf("idea after promote: %+v", idea)
	}
	// The epic implements the idea and keeps the idea's DPIA link.
	links, _ = items.Links(ctx, pool, epic.ID, "true", nil)
	var implements, dpia bool
	for _, l := range links {
		implements = implements || (l.Type == "implements" && l.ItemKey == idea.Key)
		dpia = dpia || l.ItemTitle == "DPIA: Pay with Swish"
	}
	if !implements || !dpia {
		t.Fatalf("epic links: %+v", links)
	}
	if _, err := items.Promote(ctx, pool, idea.ID, prod.ID, "epic", authz.RoleEditor); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("promote twice: %v", err)
	}
}

func TestScoringValidation(t *testing.T) {
	pool, s, _ := setup(t, "ideas")
	typ, err := items.GetType(ctx, pool, s.ID, "idea")
	if err != nil {
		t.Fatal(err)
	}
	// Scoring must point at number or rating fields.
	typ.Scoring = &items.Scoring{Model: "value_effort", Inputs: map[string]string{"value": "personal_data", "effort": "effort"}}
	if _, err := items.UpdateType(ctx, pool, s.ID, "idea", typ); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("bad input: %v", err)
	}
	// A follow-up type must exist.
	typ.Scoring = nil
	typ.Fields[4].CreatesType = "nope"
	if _, err := items.UpdateType(ctx, pool, s.ID, "idea", typ); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("bad follow-up type: %v", err)
	}
	if err := items.SeedDiscovery(ctx, pool, s.ID); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("seed twice: %v", err)
	}
}
