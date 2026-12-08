package tools

import (
	"github.com/clbi/prowiki/internal/authz"

	"encoding/json"
	"testing"
)

func TestRegistry(t *testing.T) {
	seen := map[string]bool{}
	writes := 0
	for _, tl := range All() {
		if seen[tl.Name] {
			t.Fatalf("duplicate tool %s", tl.Name)
		}
		seen[tl.Name] = true
		if tl.Schema["type"] != "object" || tl.Description == "" || tl.Run == nil {
			t.Fatalf("incomplete tool %s", tl.Name)
		}
		if _, err := json.Marshal(tl.Schema); err != nil {
			t.Fatalf("%s schema: %v", tl.Name, err)
		}
		if tl.Write {
			writes++
		}
	}
	for _, name := range []string{"search", "get_page", "get_item", "query_items", "count_items", "create_item", "update_item", "transition_item", "add_comment", "list_risks", "list_controls", "link_items", "create_page", "update_page"} {
		if !seen[name] {
			t.Fatalf("missing tool %s", name)
		}
	}
	crmTotal, crmWrites := 0, 0
	for _, tl := range All() {
		if tl.CRM != 0 {
			crmTotal++
			if tl.Write {
				crmWrites++
			}
			if tl.Write != (tl.CRM == authz.CRMEdit) {
				t.Fatalf("%s: CRM write tools edit, read tools view", tl.Name)
			}
		}
	}
	nonCRM := len(All()) - crmTotal
	if got := len(Available(false, authz.RoleNone)); got != nonCRM-(writes-crmWrites) {
		t.Fatalf("read tools without CRM: %d of %d", got, len(All()))
	}
	if got := len(Available(true, authz.RoleNone)); got != nonCRM {
		t.Fatalf("tools without CRM: %d", got)
	}
	if got := len(Available(true, authz.RoleViewer)); got != nonCRM+crmTotal-crmWrites {
		t.Fatalf("tools for a CRM viewer: %d", got)
	}
	if got := len(Available(true, authz.RoleAdmin)); got != len(All()) {
		t.Fatalf("tools for a CRM space admin: %d", got)
	}
	if got := len(Available(false, authz.RoleAdmin)); got != len(All())-writes {
		t.Fatalf("read tools for a CRM space admin: %d", got)
	}
}

func TestParseDue(t *testing.T) {
	if d, err := parseDue("2026-12-10"); err != nil || d.Format("2006-01-02T15:04") != "2026-12-10T09:00" {
		t.Fatalf("%v %v", d, err)
	}
	if _, err := parseDue("2026-12-10T14:30:00+01:00"); err != nil {
		t.Fatal(err)
	}
	if _, err := parseDue("tomorrow"); err == nil {
		t.Fatal("want error")
	}
}

func TestPrune(t *testing.T) {
	v := map[string]any{"a": nil, "b": "", "c": []any{}, "d": map[string]any{"e": nil}, "f": 0, "g": false, "h": "x"}
	prune(v)
	if len(v) != 3 || v["h"] != "x" {
		t.Fatalf("prune: %v", v)
	}
}

func TestItemPath(t *testing.T) {
	if p := itemPath("PROD-12"); p != "/spaces/PROD/items/PROD-12" {
		t.Fatal(p)
	}
}

func TestAppendDoc(t *testing.T) {
	out, err := appendDoc(json.RawMessage(`{"type":"doc","content":[{"type":"paragraph"}]}`), json.RawMessage(`{"type":"doc","content":[{"type":"heading"}]}`))
	if err != nil || string(out) != `{"type":"doc","content":[{"type":"paragraph"},{"type":"heading"}]}` {
		t.Fatalf("%s %v", out, err)
	}
	if out, err := appendDoc(nil, json.RawMessage(`{"type":"doc","content":[{"type":"heading"}]}`)); err != nil || string(out) != `{"type":"doc","content":[{"type":"heading"}]}` {
		t.Fatalf("empty: %s %v", out, err)
	}
}
