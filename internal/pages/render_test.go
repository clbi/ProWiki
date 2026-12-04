package pages

import (
	"encoding/json"
	"testing"
)

const renderDoc = `{"type":"doc","content":[
	{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Goal"}]},
	{"type":"paragraph","content":[{"type":"text","text":"Pay "},{"type":"text","text":"fast","marks":[{"type":"bold"}]},
		{"type":"text","text":" see","marks":[{"type":"link","attrs":{"href":"https://x.example/a"}}]},{"type":"text","text":" <b>*x*</b>"},
		{"type":"text","text":"evil","marks":[{"type":"link","attrs":{"href":"javascript:alert(1)"}}]}]},
	{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"one"}]},
		{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"nested"}]}]}]}]}]},
	{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":true},"content":[{"type":"paragraph","content":[{"type":"text","text":"done"}]}]}]},
	{"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"x := 1"}]},
	{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"A"}]}]}]},
		{"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"1|2"}]}]}]}]}
]}`

func TestToMarkdown(t *testing.T) {
	want := "## Goal\n\nPay **fast**[ see](https://x.example/a) &lt;b>\\*x\\*&lt;/b>evil\n\n- one\n  - nested\n\n- [x] done\n\n```go\nx := 1\n```\n\n| A |\n| --- |\n| 1\\|2 |"
	if got := ToMarkdown(json.RawMessage(renderDoc)); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestToHTML(t *testing.T) {
	want := `<h2>Goal</h2><p>Pay <strong>fast</strong><a href="https://x.example/a"> see</a> &lt;b&gt;*x*&lt;/b&gt;evil</p>` +
		`<ul><li><p>one</p><ul><li><p>nested</p></li></ul></li></ul><ul><li>&#9745; <p>done</p></li></ul>` +
		`<pre><code>x := 1</code></pre><table><tr><th><p>A</p></th></tr><tr><td><p>1|2</p></td></tr></table>`
	if got := ToHTML(json.RawMessage(renderDoc)); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
