package importer

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestConvertADF(t *testing.T) {
	in := `{"type":"doc","version":1,"content":[
		{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Title"}]},
		{"type":"paragraph","content":[
			{"type":"text","text":"bold","marks":[{"type":"strong"}]},
			{"type":"text","text":" link","marks":[{"type":"link","attrs":{"href":"https://x.example"}}]},
			{"type":"text","text":" bad","marks":[{"type":"link","attrs":{"href":"javascript:alert(1)"}}]},
			{"type":"mention","attrs":{"id":"acc-1","text":"@Ada"}},
			{"type":"mention","attrs":{"id":"acc-2","text":"@Bob"}},
			{"type":"status","attrs":{"text":"done"}}]},
		{"type":"panel","attrs":{"panelType":"error"},"content":[{"type":"paragraph","content":[{"type":"text","text":"careful"}]}]},
		{"type":"taskList","content":[{"type":"taskItem","attrs":{"state":"DONE"},"content":[{"type":"text","text":"t1"}]}]},
		{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableHeader","content":[]},{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"c"}]}]}]}]},
		{"type":"mediaSingle","content":[{"type":"media","attrs":{"id":"m1","alt":"shot.png"}}]},
		{"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"x := 1"}]},
		{"type":"extension","attrs":{"extensionKey":"toc"}},
		{"type":"bodiedExtension","content":[{"type":"paragraph","content":[{"type":"text","text":"inside"}]}]}
	]}`
	out := ConvertADF(json.RawMessage(in), func(id string) (string, string, bool) {
		if id == "acc-1" {
			return "u-1", "Ada Lovelace", true
		}
		return "", "", false
	})
	s := string(out)
	for _, want := range []string{
		`{"attrs":{"level":2},"content":[{"text":"Title","type":"text"}],"type":"heading"}`, `{"type":"bold"}`, `"href":"https://x.example"`,
		`{"attrs":{"id":"u-1","label":"Ada Lovelace"},"type":"mention"}`, `"text":"@Bob"`, `"text":"DONE"`,
		`"tone":"danger"`, `"checked":true`, `"type":"tableHeader"`, `[attachment: shot.png]`, `"language":"go"`, `"text":"inside"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s in %s", want, s)
		}
	}
	if strings.Contains(s, "javascript") || strings.Contains(s, "toc") {
		t.Errorf("unsafe or macro content kept: %s", s)
	}
	// Task item text is wrapped in a paragraph.
	if !strings.Contains(s, `"type":"taskItem","attrs":{"checked":true},"content":[{"content":[{"text":"t1","type":"text"}],"type":"paragraph"}]`) &&
		!strings.Contains(s, `{"attrs":{"checked":true},"content":[{"content":[{"text":"t1","type":"text"}],"type":"paragraph"}],"type":"taskItem"}`) {
		t.Errorf("task item: %s", s)
	}
}

func TestConvertADFEmpty(t *testing.T) {
	if got := string(ConvertADF(nil, nil)); got != `{"content":[],"type":"doc"}` {
		t.Fatal(got)
	}
	if got := string(PlainDoc("a\n\nb")); !strings.Contains(got, `"text":"b"`) {
		t.Fatal(got)
	}
}
