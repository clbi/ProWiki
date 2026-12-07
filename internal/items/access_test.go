package items_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/spaces"
)

// The access rules for people are tested on items.Caller directly, with no
// HTTP server in between.
func TestCallerAccess(t *testing.T) {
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
	editor, viewer, outsider := person("editor", authz.RoleEditor), person("viewer", authz.RoleViewer), person("outsider", authz.RoleNone)

	// Severity on nonconformities is limited to a group the editor is not in;
	// tasks may only be created by that group.
	var groupID string
	if err := pool.QueryRow(ctx, `INSERT INTO groups (name) VALUES ('auditors') RETURNING id`).Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE field_definitions f SET restricted_groups = ARRAY[$2::uuid] FROM item_types t
		WHERE t.id = f.item_type_id AND t.space_id = $1 AND t.key = 'nonconformity' AND f.key = 'severity'`, s.ID, groupID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO item_restrictions (type_id, principal_type, principal_id)
		SELECT id, 'group', $2 FROM item_types WHERE space_id = $1 AND key = 'task'`, s.ID, groupID); err != nil {
		t.Fatal(err)
	}

	sev := map[string]json.RawMessage{"severity": json.RawMessage(`"Minor"`)}
	if _, err := items.As(editor).Create(ctx, pool, s.ID, items.New{Type: "nonconformity", Title: "x", Fields: sev}); !errors.Is(err, identity.ErrInvalid) || !strings.Contains(err.Error(), "severity") {
		t.Fatalf("editor fills a hidden field: %v", err)
	}
	if _, err := items.As(editor).Create(ctx, pool, s.ID, items.New{Type: "task", Title: "x"}); !errors.Is(err, identity.ErrInvalid) || !strings.Contains(err.Error(), "cannot create Task items") {
		t.Fatalf("editor creates a restricted type: %v", err)
	}
	if _, err := items.As(viewer).Create(ctx, pool, s.ID, items.New{Type: "nonconformity", Title: "x"}); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("viewer creates: %v", err)
	}
	if _, err := items.As(outsider).Create(ctx, pool, s.ID, items.New{Type: "nonconformity", Title: "x"}); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("outsider creates: %v", err)
	}
	it, err := items.Create(ctx, pool, s.ID, u.ID, items.New{Type: "nonconformity", Title: "Missing log review", Fields: sev})
	if err != nil {
		t.Fatal(err)
	}

	// Outsiders don't learn the item exists; viewers see it but can't change it.
	if _, err := items.As(outsider).Open(ctx, pool, it.Key); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("outsider opens: %v", err)
	}
	vo, err := items.As(viewer).Open(ctx, pool, it.Key)
	if err != nil || vo.CanEdit() {
		t.Fatalf("viewer opens: %v %v", err, vo.CanEdit())
	}
	if _, err := vo.Update(ctx, pool, items.Patch{"title": json.RawMessage(`"y"`)}); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("viewer updates: %v", err)
	}
	if _, err := vo.Comment(ctx, pool, json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hi"}]}]}`)); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("viewer comments: %v", err)
	}
	if err := vo.Delete(ctx, pool); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("viewer deletes: %v", err)
	}

	// The editor can change the item but not the hidden field, and never sees it.
	eo, err := items.As(editor).Open(ctx, pool, it.Key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eo.Update(ctx, pool, items.Patch{"fields": json.RawMessage(`{"severity":"Major"}`)}); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("editor changes a hidden field: %v", err)
	}
	if _, err := eo.Update(ctx, pool, items.Patch{"title": json.RawMessage(`"Missing log reviews"`)}); err != nil {
		t.Fatal(err)
	}
	list := []items.Item{eo.Item}
	if err := items.As(editor).Redact(ctx, pool, list); err != nil || list[0].Fields["severity"] != nil {
		t.Fatalf("redact: %v %v", err, list[0].Fields)
	}
	if _, err := items.Update(ctx, pool, it.ID, items.Patch{"fields": json.RawMessage(`{"severity":"Major"}`)}); err != nil {
		t.Fatal(err)
	}
	hist, err := eo.History(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hist {
		for _, c := range h.Changes {
			if c.Field == "fields.severity" {
				t.Fatalf("editor sees a hidden field's history: %+v", c)
			}
		}
	}
}
