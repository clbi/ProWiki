package tools

import (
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
	for _, name := range []string{"search", "get_page", "get_item", "query_items", "count_items", "create_item", "update_item", "transition_item", "add_comment", "list_risks", "list_controls"} {
		if !seen[name] {
			t.Fatalf("missing tool %s", name)
		}
	}
	if len(Available(false)) != len(All())-writes || writes != 4 {
		t.Fatalf("read tools: %d of %d", len(Available(false)), len(All()))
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
