package vendors

import (
	"strings"
	"testing"

	"github.com/clbi/prowiki/internal/mstemplates"
	"github.com/clbi/prowiki/internal/query"
)

func TestTemplate(t *testing.T) {
	tmpl, err := Template()
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, ty := range tmpl.Types {
		keys[ty.Key] = true
	}
	for _, k := range []string{"vendor", "assessment", "offboarding"} {
		if !keys[k] {
			t.Fatalf("missing type %s", k)
		}
	}
	// Every register macro is a valid query.
	n := 0
	var walk func(ps []mstemplates.Page)
	walk = func(ps []mstemplates.Page) {
		for _, p := range ps {
			for _, line := range strings.Split(p.Body, "\n") {
				line = strings.TrimSpace(line)
				if !strings.HasPrefix(line, "[[items ") {
					continue
				}
				n++
				q := strings.TrimSuffix(strings.TrimPrefix(line, "[[items "), "]]")
				if _, err := query.Compile(q, query.Env{}); err != nil {
					t.Errorf("page %q: %q: %v", p.Title, q, err)
				}
			}
			walk(p.Children)
		}
	}
	walk(tmpl.Pages)
	if n < 8 {
		t.Fatalf("only %d register macros", n)
	}
}
