package controls_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/controls"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/spacetypes"
	"github.com/clbi/prowiki/internal/testdb"
)

var ctx = audit.WithActor(context.Background(), audit.SystemActor)

func tx[T any](t *testing.T, pool *pgxpool.Pool, f func(pgx.Tx) (T, error)) (T, error) {
	t.Helper()
	var out T
	err := db.WithTx(ctx, pool, func(tx pgx.Tx) (err error) {
		out, err = f(tx)
		return err
	})
	return out, err
}

// Control rules and partial updates, tested on controls.Caller with no
// HTTP server in between.
func TestCallerControls(t *testing.T) {
	pool := testdb.New(t)
	person := func(sub string) auth.Principal {
		u, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: sub, Email: sub + "@x.se"}, identity.LoginOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return auth.Principal{User: u}
	}
	owner, editor, viewer, outsider := person("owner"), person("editor"), person("viewer"), person("outsider")
	s, err := spaces.Create(ctx, pool, owner.User.ID, spaces.New{Key: "ISMS", Name: "ISMS", Type: "management-system"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := spaces.Create(ctx, pool, owner.User.ID, spaces.New{Key: "HR", Name: "HR"})
	if err != nil {
		t.Fatal(err)
	}
	for _, sp := range []spaces.Space{s, other} {
		if err := spacetypes.SeedItems(ctx, pool, sp); err != nil {
			t.Fatal(err)
		}
	}
	for p, role := range map[*auth.Principal]authz.Role{&editor: authz.RoleEditor, &viewer: authz.RoleViewer} {
		if err := spaces.SetMember(ctx, pool, s.ID, "user", p.User.ID, role); err != nil {
			t.Fatal(err)
		}
	}
	f, err := controls.ParseYAML([]byte("key: pol\nname: Policy\nrequirements:\n  - {ref: P1, title: Passwords}\n  - {ref: P2, title: Backups}\n"))
	if err != nil {
		t.Fatal(err)
	}
	fw, err := tx(t, pool, func(tx pgx.Tx) (controls.Framework, error) {
		fw, _, err := controls.Import(ctx, tx, f, "import", owner.User.ID)
		return fw, err
	})
	if err != nil {
		t.Fatal(err)
	}
	reqs, err := controls.Requirements(ctx, pool, fw.ID)
	if err != nil {
		t.Fatal(err)
	}
	today := time.Now().UTC()

	if _, err := tx(t, pool, func(tx pgx.Tx) (controls.Control, error) {
		return controls.As(viewer).Create(ctx, tx, s.ID, controls.Input{Ref: "C1", Title: "Backups"}, today)
	}); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("viewer creates: %v", err)
	}
	c, err := tx(t, pool, func(tx pgx.Tx) (controls.Control, error) {
		return controls.As(editor).Create(ctx, tx, s.ID, controls.Input{Ref: "C1", Title: "Backups", Status: "planned",
			Evidence: "runbook", RequirementIDs: []string{reqs[0].ID}}, today)
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := controls.As(outsider).Open(ctx, pool, c.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("outsider opens: %v", err)
	}
	vo, err := controls.As(viewer).Open(ctx, pool, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := tx2(pool, func(tx pgx.Tx) (controls.Control, controls.Input, error) {
		return vo.Patch(ctx, tx, controls.Patch{"status": json.RawMessage(`"implemented"`)}, today)
	}); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("viewer patches: %v", err)
	}

	// A patch keeps everything it doesn't name and edits the mapping in place.
	eo, err := controls.As(editor).Open(ctx, pool, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	ids, _ := json.Marshal([]string{reqs[1].ID})
	got, _, err := tx2(pool, func(tx pgx.Tx) (controls.Control, controls.Input, error) {
		return eo.Patch(ctx, tx, controls.Patch{"status": json.RawMessage(`"implemented"`), "addRequirementIds": ids}, today)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "implemented" || got.Title != "Backups" || got.Evidence != "runbook" || len(got.Requirements) != 2 {
		t.Fatalf("patch: %+v", got)
	}
	first, _ := json.Marshal([]string{reqs[0].ID})
	eo, _ = controls.As(editor).Open(ctx, pool, c.ID)
	got, _, err = tx2(pool, func(tx pgx.Tx) (controls.Control, controls.Input, error) {
		return eo.Patch(ctx, tx, controls.Patch{"removeRequirementIds": first}, today)
	})
	if err != nil || len(got.Requirements) != 1 || got.Requirements[0].ID != reqs[1].ID || got.Status != "implemented" {
		t.Fatalf("remove requirement: %v %+v", err, got.Requirements)
	}
	if _, _, err := tx2(pool, func(tx pgx.Tx) (controls.Control, controls.Input, error) {
		return eo.Patch(ctx, tx, controls.Patch{"colour": json.RawMessage(`"red"`)}, today)
	}); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("unknown property: %v", err)
	}

	// Links only reach items the caller may see.
	hidden, err := items.Create(ctx, pool, other.ID, owner.User.ID, items.New{Type: "task", Title: "Secret"})
	if err != nil {
		t.Fatal(err)
	}
	risk, err := items.Create(ctx, pool, s.ID, owner.User.ID, items.New{Type: "risk", Title: "Data loss"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx(t, pool, func(tx pgx.Tx) (bool, error) { return true, eo.Link(ctx, tx, "mitigates", hidden.Key, "") }); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("link to an item the editor cannot see: %v", err)
	}
	if _, err := tx(t, pool, func(tx pgx.Tx) (bool, error) { return true, eo.Link(ctx, tx, "mitigates", risk.Key, "") }); err != nil {
		t.Fatal(err)
	}
}

func tx2[A, B any](pool *pgxpool.Pool, f func(pgx.Tx) (A, B, error)) (A, B, error) {
	var a A
	var b B
	err := db.WithTx(ctx, pool, func(tx pgx.Tx) (err error) {
		a, b, err = f(tx)
		return err
	})
	return a, b, err
}
