package items_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/spacetypes"
	"github.com/clbi/prowiki/internal/testdb"
	"github.com/clbi/prowiki/internal/vendors"
)

var ctx = audit.WithActor(context.Background(), audit.SystemActor)

func setup(t *testing.T, typ string) (*pgxpool.Pool, spaces.Space, identity.User) {
	pool := testdb.New(t)
	u, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: "a", Email: "a@x.se"}, identity.LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := spaces.Create(ctx, pool, u.ID, spaces.New{Key: "ISMS", Name: "ISMS", Type: typ})
	if err != nil {
		t.Fatal(err)
	}
	if err := spacetypes.SeedItems(ctx, pool, s); err != nil {
		t.Fatal(err)
	}
	return pool, s, u
}

func TestSeedAndRequiredFields(t *testing.T) {
	pool, s, u := setup(t, "management-system")
	it, err := items.Create(ctx, pool, s.ID, u.ID, items.New{Type: "nonconformity", Title: "Missing log review",
		Fields: map[string]json.RawMessage{"severity": json.RawMessage(`"Minor"`)}})
	if err != nil || it.Key != "ISMS-1" || it.StatusName != "Open" {
		t.Fatalf("create: %v %+v", err, it)
	}
	// Review → Closed is the only way to close, and only from Review.
	if _, err := items.Move(ctx, pool, it.ID, "Closed", authz.RoleAdmin); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("close from open: %v", err)
	}
	if _, err := items.Move(ctx, pool, it.ID, "Review", authz.RoleEditor); err != nil {
		t.Fatal(err)
	}
	it, err = items.Move(ctx, pool, it.ID, "Closed", authz.RoleEditor)
	if err != nil || it.StatusCategory != items.CategoryDone || it.ResolvedAt == nil {
		t.Fatalf("close: %v %+v", err, it)
	}
	// Clearing a required field is rejected.
	_, err = items.Update(ctx, pool, it.ID, items.Patch{"fields": json.RawMessage(`{"severity":null}`)})
	if !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("clear required: %v", err)
	}
}

// Required fields do not block creating an item with just a type and a
// title; they are enforced when the item moves to a done status.
func TestCreateWithoutRequiredFields(t *testing.T) {
	pool, s, u := setup(t, "management-system")
	it, err := items.Create(ctx, pool, s.ID, u.ID, items.New{Type: "nonconformity", Title: "Missing log review"})
	if err != nil {
		t.Fatalf("create without required field: %v", err)
	}
	if it.Fields["severity"] != nil {
		t.Fatalf("severity: %v", it.Fields["severity"])
	}
	// Other edits still work while a required field is empty.
	if it, err = items.Update(ctx, pool, it.ID, items.Patch{"title": json.RawMessage(`"Missing log reviews"`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := items.Move(ctx, pool, it.ID, "Review", authz.RoleEditor); err != nil {
		t.Fatalf("move to a status that is not done: %v", err)
	}
	if _, err := items.Move(ctx, pool, it.ID, "Closed", authz.RoleEditor); err == nil || !errors.Is(err, identity.ErrInvalid) ||
		!strings.Contains(err.Error(), "Severity") {
		t.Fatalf("close without severity: %v", err)
	}
	if _, err := items.Update(ctx, pool, it.ID, items.Patch{"fields": json.RawMessage(`{"severity":"Minor"}`)}); err != nil {
		t.Fatal(err)
	}
	it, err = items.Move(ctx, pool, it.ID, "Closed", authz.RoleEditor)
	if err != nil || it.StatusCategory != items.CategoryDone {
		t.Fatalf("close: %v %+v", err, it)
	}
	// Creating an item straight into a done status still needs its required fields.
	if _, err := items.Create(ctx, pool, s.ID, u.ID, items.New{Type: "nonconformity", Title: "Old", Status: "Closed"}); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("create closed without severity: %v", err)
	}
}

func TestWorkflowRenameAndTypeSwitch(t *testing.T) {
	pool, s, u := setup(t, "team")
	wfs, err := items.ListWorkflows(ctx, pool, s.ID)
	if err != nil || len(wfs) != 1 {
		t.Fatal(err, wfs)
	}
	wf := wfs[0]
	it, err := items.Create(ctx, pool, s.ID, u.ID, items.New{Type: "task", Title: "One", Status: "In progress"})
	if err != nil {
		t.Fatal(err)
	}
	// Swap the names of two statuses; items keep their status by id.
	wf.Statuses[0].Name, wf.Statuses[1].Name = wf.Statuses[1].Name, wf.Statuses[0].Name
	wf.Transitions = []items.Transition{{To: "To do"}, {To: "In progress"}, {To: "Done"}}
	if _, err := items.UpdateWorkflow(ctx, pool, wf.ID, wf); err != nil {
		t.Fatal(err)
	}
	it, _ = items.Get(ctx, pool, it.ID)
	if it.StatusName != "To do" {
		t.Fatalf("status after rename: %s", it.StatusName)
	}

	// Switching the type to a workflow without a matching status fails.
	other, err := items.CreateWorkflow(ctx, pool, s.ID, items.Workflow{Name: "Other",
		Statuses: []items.Status{{Name: "New", Category: "todo"}, {Name: "Done", Category: "done"}}})
	if err != nil {
		t.Fatal(err)
	}
	typ, _ := items.GetType(ctx, pool, s.ID, "task")
	typ.WorkflowID = other.ID
	if _, err := items.UpdateType(ctx, pool, s.ID, "task", typ); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("switch without match: %v", err)
	}
	other.Statuses = append(other.Statuses, items.Status{Name: "TO DO", Category: "todo"})
	if _, err := items.UpdateWorkflow(ctx, pool, other.ID, other); err != nil {
		t.Fatal(err)
	}
	if _, err := items.UpdateType(ctx, pool, s.ID, "task", typ); err != nil {
		t.Fatal(err)
	}
	it, _ = items.Get(ctx, pool, it.ID)
	if it.StatusName != "TO DO" {
		t.Fatalf("status after switch: %s", it.StatusName)
	}
	if err := items.DeleteWorkflow(ctx, pool, other.ID); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("delete used workflow: %v", err)
	}
}

func TestRank(t *testing.T) {
	pool, s, u := setup(t, "team")
	var ids []string
	for _, title := range []string{"a", "b", "c"} {
		it, err := items.Create(ctx, pool, s.ID, u.ID, items.New{Type: "task", Title: title})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, it.ID)
	}
	order := func() string {
		rows, _ := pool.Query(ctx, `SELECT title FROM items ORDER BY rank`)
		defer rows.Close()
		out := ""
		for rows.Next() {
			var s string
			_ = rows.Scan(&s)
			out += s
		}
		return out
	}
	// Move c between a and b many times to exhaust float precision and force renumbering.
	for i := 0; i < 60; i++ {
		if err := items.Rank(ctx, pool, ids[2], ids[0], ids[1]); err != nil {
			t.Fatal(err)
		}
		if err := items.Rank(ctx, pool, ids[1], ids[0], ids[2]); err != nil {
			t.Fatal(err)
		}
	}
	if got := order(); got != "abc" {
		t.Fatalf("order: %s", got)
	}
	if err := items.Rank(ctx, pool, ids[0], ids[2], ""); err != nil {
		t.Fatal(err)
	}
	if got := order(); got != "bca" {
		t.Fatalf("order after move to end: %s", got)
	}
}

// Creating an item straight into a later status needs the fields that the
// move into that status requires, so the workflow cannot be skipped.
func TestCreateInStatusNeedsTransitionFields(t *testing.T) {
	pool, s, u := setup(t, "vendors")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := vendors.SeedSpace(ctx, tx, s.ID, s.Key, u.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	vendor := func(fields string) map[string]json.RawMessage {
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(fields), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	_, err = items.Create(ctx, pool, s.ID, u.ID, items.New{Type: "vendor", Title: "Acme", Status: "Active",
		Fields: vendor(`{"services":"Hosting","criticality":"High"}`)})
	if !errors.Is(err, identity.ErrInvalid) || !strings.Contains(err.Error(), "Vendor owner") || !strings.Contains(err.Error(), "Last assessed") {
		t.Fatalf("create active without owner: %v", err)
	}
	it, err := items.Create(ctx, pool, s.ID, u.ID, items.New{Type: "vendor", Title: "Acme", Status: "Active",
		Fields: vendor(`{"services":"Hosting","criticality":"High","vendor_owner":"` + u.ID + `","last_assessed":"2026-01-10"}`)})
	if err != nil || it.StatusName != "Active" {
		t.Fatalf("create active: %v %+v", err, it)
	}
	// Statuses whose move needs nothing still work, as does the first status.
	if _, err := items.Create(ctx, pool, s.ID, u.ID, items.New{Type: "vendor", Title: "Beta", Status: "Due diligence"}); err != nil {
		t.Fatalf("create in due diligence: %v", err)
	}
	if _, err := items.Create(ctx, pool, s.ID, u.ID, items.New{Type: "vendor", Title: "Gamma"}); err != nil {
		t.Fatalf("create proposed: %v", err)
	}
}
