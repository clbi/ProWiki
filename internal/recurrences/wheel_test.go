package recurrences_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/recurrences"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/spacetypes"
	"github.com/clbi/prowiki/internal/testdb"
)

// Contract dates on the wheel come from custom fields, so they follow the
// same field restrictions as the item itself.
func TestWheelHidesRestrictedContractDates(t *testing.T) {
	ctx := audit.WithActor(context.Background(), audit.SystemActor)
	pool := testdb.New(t)
	login := func(sub string) identity.User {
		t.Helper()
		u, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: sub, Email: sub + "@x.se"}, identity.LoginOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	owner, viewerUser := login("owner"), login("viewer")
	s, err := spaces.Create(ctx, pool, owner.ID, spaces.New{Key: "LEGAL", Name: "Legal", Type: "contracts"})
	if err != nil {
		t.Fatal(err)
	}
	if err := spacetypes.SeedItems(ctx, pool, s); err != nil {
		t.Fatal(err)
	}
	if err := spaces.SetMember(ctx, pool, s.ID, "user", viewerUser.ID, authz.RoleViewer); err != nil {
		t.Fatal(err)
	}
	viewer := auth.Principal{User: viewerUser}
	fields := map[string]json.RawMessage{"counterparty": json.RawMessage(`"Acme"`), "end_date": json.RawMessage(`"2030-12-31"`),
		"notice_months": json.RawMessage(`3`)}
	if _, err := items.Create(ctx, pool, s.ID, owner.ID, items.New{Type: "contract", Title: "Hosting", Fields: fields}); err != nil {
		t.Fatal(err)
	}
	var groupID string
	if err := pool.QueryRow(ctx, `INSERT INTO groups (name) VALUES ('legal') RETURNING id`).Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	restrict := func(key string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE field_definitions f SET restricted_groups = ARRAY[$2::uuid] FROM item_types t
			WHERE t.id = f.item_type_id AND t.space_id = $1 AND t.key = 'contract' AND f.key = $3`, s.ID, groupID, key); err != nil {
			t.Fatal(err)
		}
	}
	kinds := func(p auth.Principal) []string {
		t.Helper()
		events, err := recurrences.Wheel(ctx, pool, p, "", 2030)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range events {
			out = append(out, e.Kind)
		}
		slices.Sort(out)
		return out
	}
	both := []string{"contract_end", "contract_notice"}
	if got := kinds(viewer); !slices.Equal(got, both) {
		t.Fatalf("unrestricted: %v", got)
	}
	restrict("notice_months")
	if got := kinds(viewer); !slices.Equal(got, []string{"contract_end"}) {
		t.Fatalf("notice period hidden: %v", got)
	}
	restrict("end_date")
	if got := kinds(viewer); len(got) != 0 {
		t.Fatalf("end date hidden: %v", got)
	}
	if got := kinds(auth.Principal{User: owner}); !slices.Equal(got, both) {
		t.Fatalf("space admin: %v", got)
	}
}
