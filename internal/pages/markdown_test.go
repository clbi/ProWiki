package pages

import "testing"

func TestDocFromMarkdown(t *testing.T) {
	got := string(DocFromMarkdown("## Purpose\nWhy this\nexists.\n\n- one\n- two\n- [ ] check\n[[items type = ropa]]\n", "PIMS"))
	want := `{"content":[{"attrs":{"level":2},"content":[{"text":"Purpose","type":"text"}],"type":"heading"},` +
		`{"content":[{"text":"Why this exists.","type":"text"}],"type":"paragraph"},` +
		`{"content":[{"content":[{"content":[{"text":"one","type":"text"}],"type":"paragraph"}],"type":"listItem"},{"content":[{"content":[{"text":"two","type":"text"}],"type":"paragraph"}],"type":"listItem"}],"type":"bulletList"},` +
		`{"content":[{"attrs":{"checked":false},"content":[{"content":[{"text":"check","type":"text"}],"type":"paragraph"}],"type":"taskItem"}],"type":"taskList"},` +
		`{"attrs":{"limit":50,"query":"type = ropa","space":"PIMS"},"type":"itemList"}],"type":"doc"}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if string(DocFromMarkdown("", "X")) != `{"content":[],"type":"doc"}` {
		t.Fatal("empty")
	}
}

func TestDocFromMarkdownFences(t *testing.T) {
	got := string(DocFromMarkdown("Intro\n```mermaid\nflowchart LR\n  A --> B\n```\n```\n```\n", "X"))
	want := `{"content":[{"content":[{"text":"Intro","type":"text"}],"type":"paragraph"},` +
		`{"attrs":{"language":"mermaid"},"content":[{"text":"flowchart LR\n  A --\u003e B","type":"text"}],"type":"codeBlock"},` +
		`{"attrs":{"language":null},"type":"codeBlock"}],"type":"doc"}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
