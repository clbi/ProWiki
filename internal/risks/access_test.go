package risks_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/risks"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/spacetypes"
	"github.com/clbi/prowiki/internal/testdb"
)

var ctx = audit.WithActor(context.Background(), audit.SystemActor)

// Risk rules and partial assessment, tested on risks.Open with no HTTP
// server in between.
func TestRiskAccess(t *testing.T) {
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
	if err := spacetypes.SeedItems(ctx, pool, s); err != nil {
		t.Fatal(err)
	}
	for p, role := range map[*auth.Principal]authz.Role{&editor: authz.RoleEditor, &viewer: authz.RoleViewer} {
		if err := spaces.SetMember(ctx, pool, s.ID, "user", p.User.ID, role); err != nil {
			t.Fatal(err)
		}
	}
	risk, err := items.Create(ctx, pool, s.ID, owner.User.ID, items.New{Type: "risk", Title: "Ransomware"})
	if err != nil {
		t.Fatal(err)
	}
	task, err := items.Create(ctx, pool, s.ID, owner.User.ID, items.New{Type: "task", Title: "Not a risk"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := risks.Open(ctx, pool, outsider, risk.Key); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("outsider: %v", err)
	}
	if _, err := risks.Open(ctx, pool, editor, task.Key); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("task as a risk: %v", err)
	}
	vo, err := risks.Open(ctx, pool, viewer, risk.Key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vo.Patch(ctx, pool, map[string]json.RawMessage{"likelihood": json.RawMessage(`2`)}); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("viewer assesses: %v", err)
	}

	eo, err := risks.Open(ctx, pool, editor, risk.Key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eo.Assess(ctx, pool, risks.Input{Threat: "Ransomware gang", Likelihood: ptr(3), Impact: ptr(4), Treatment: "mitigate"}); err != nil {
		t.Fatal(err)
	}
	// A patch changes only what it names.
	v, err := eo.Patch(ctx, pool, map[string]json.RawMessage{"likelihood": json.RawMessage(`2`)})
	if err != nil {
		t.Fatal(err)
	}
	if *v.Likelihood != 2 || *v.Impact != 4 || v.Threat != "Ransomware gang" || v.Treatment != "mitigate" {
		t.Fatalf("patch: %+v", v.Risk)
	}
	if v, err = eo.Patch(ctx, pool, map[string]json.RawMessage{"impact": json.RawMessage(`null`), "likelihood": json.RawMessage(`null`)}); err != nil ||
		v.Impact != nil || v.Likelihood != nil || v.Threat != "Ransomware gang" {
		t.Fatalf("clear scores: %v %+v", err, v.Risk)
	}
	if _, err := eo.Patch(ctx, pool, map[string]json.RawMessage{"colour": json.RawMessage(`"red"`)}); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("unknown attribute: %v", err)
	}

	// Accepting asks for a decision that editors may not make.
	if _, err := eo.Patch(ctx, pool, map[string]json.RawMessage{"impact": json.RawMessage(`1`), "likelihood": json.RawMessage(`1`), "treatment": json.RawMessage(`"accept"`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := eo.Decide(ctx, pool, true, ""); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("editor decides: %v", err)
	}
	oo, err := risks.Open(ctx, pool, owner, risk.Key)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := oo.Decide(ctx, pool, true, "fine"); err != nil || v.Acceptance.Status != "approved" {
		t.Fatalf("space admin decides: %v %+v", err, v.Acceptance)
	}
}

func ptr(n int) *int { return &n }
