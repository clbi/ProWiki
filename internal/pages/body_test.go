package pages

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/clbi/prowiki/internal/identity"
)

func TestParseBody(t *testing.T) {
	doc := `{"type":"doc","content":[
		{"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"Risk policy"}]},
		{"type":"paragraph","content":[{"type":"text","text":"Owner: "},{"type":"text","marks":[{"type":"bold"}],"text":"CISO"}]},
		{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"Annual review"}]}]}]}
	]}`
	_, text, err := ParseBody(json.RawMessage(doc))
	if err != nil {
		t.Fatal(err)
	}
	if want := "Risk policy\nOwner: CISO\nAnnual review"; text != want {
		t.Fatalf("text = %q, want %q", text, want)
	}
	if body, text, err := ParseBody(nil); err != nil || text != "" || string(body) != string(EmptyBody) {
		t.Fatalf("empty: %s %q %v", body, text, err)
	}
	for _, bad := range []string{`[]`, `{"type":"paragraph"}`, `nope`} {
		if _, _, err := ParseBody(json.RawMessage(bad)); !errors.Is(err, identity.ErrInvalid) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestParseBodyEmbeds(t *testing.T) {
	doc := `{"type":"doc","content":[
		{"type":"paragraph","content":[{"type":"text","text":"Scope"}]},
		{"type":"itemEmbed","attrs":{"key":"PROD-12"}},
		{"type":"itemList","attrs":{"space":"PROD","query":"type = bug","limit":20}},
		{"type":"boardEmbed","attrs":{"space":"PROD","query":""}},
		{"type":"paragraph","content":[{"type":"text","text":"End"}]}
	]}`
	_, text, err := ParseBody(json.RawMessage(doc))
	if err != nil {
		t.Fatal(err)
	}
	if want := "Scope\nPROD-12\nEnd"; text != want {
		t.Fatalf("text = %q, want %q", text, want)
	}
}
