package importer

import (
	"strings"
	"testing"
)

func mentionAda(id string) (string, string, bool) {
	if id == "ada" || id == "key-ada" {
		return "u-ada", "Ada Lovelace", true
	}
	return "", "", false
}

func TestConvertWiki(t *testing.T) {
	in := `h2. Steps to reproduce
Open the *checkout* and pay with _a card_ ask [~ada] or [~bob].
See [the docs|https://example.com/docs] and {{config.yml}}, -old- +new+.

* first
** nested
* second
# one
# two

||Name||Value||
|a|[link|https://x.se]|

{code:go}
if a > b {
	return
}
{code}
{info}Heads up{info}
bq. quoted
----
!screen.png|thumbnail!`
	got := string(ConvertWiki(in, mentionAda))
	for _, want := range []string{
		`{"attrs":{"level":2},"content":[{"text":"Steps to reproduce"`,
		`{"marks":[{"type":"bold"}],"text":"checkout","type":"text"}`,
		`{"marks":[{"type":"italic"}],"text":"a card","type":"text"}`,
		`{"attrs":{"id":"u-ada","label":"Ada Lovelace"},"type":"mention"}`,
		`"text":"@bob"`,
		`"href":"https://example.com/docs"`,
		`{"marks":[{"type":"code"}],"text":"config.yml","type":"text"}`,
		`{"marks":[{"type":"strike"}],"text":"old","type":"text"}`,
		`{"marks":[{"type":"underline"}],"text":"new","type":"text"}`,
		`"type":"bulletList"`, `"type":"orderedList"`,
		`"type":"tableHeader"`, `"type":"table"`,
		`"attrs":{"language":"go"}`, `if a \u003e b {\n\treturn\n}`,
		`"attrs":{"tone":"info"}`,
		`"type":"blockquote"`, `"type":"horizontalRule"`,
		`[attachment: screen.png]`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
	// "nested" sits inside the first item's list.
	if !strings.Contains(got, `"text":"first","type":"text"}],"type":"paragraph"},{"content":[{"content":[{"content":[{"text":"nested"`) {
		t.Errorf("nesting:\n%s", got)
	}
}

func TestConvertStorage(t *testing.T) {
	in := `<h1>Runbook</h1>
<p>Ask <ac:link><ri:user ri:userkey="key-ada" /></ac:link> or <strong>ops</strong>.<ac:emoticon ac:name="smile" ac:emoji-fallback=":)" /> after</p>
<ul><li>one</li><li><p>two</p><ul><li>deep</li></ul></li></ul>
<ac:structured-macro ac:name="code"><ac:parameter ac:name="language">sql</ac:parameter><ac:plain-text-body><![CDATA[SELECT 1 WHERE a > b;]]></ac:plain-text-body></ac:structured-macro>
<ac:structured-macro ac:name="warning"><ac:rich-text-body><p>Careful</p></ac:rich-text-body></ac:structured-macro>
<ac:structured-macro ac:name="toc" />
<table><tbody><tr><th>K</th><th>V</th></tr><tr><td>a</td><td><a href="https://x.se">x</a></td></tr></tbody></table>
<ac:task-list><ac:task><ac:task-status>complete</ac:task-status><ac:task-body>done it</ac:task-body></ac:task></ac:task-list>
<p><ac:image><ri:attachment ri:filename="diagram.png" /></ac:image> <ac:link><ri:page ri:content-title="Other page" /></ac:link></p>`
	got := string(ConvertStorage(in, mentionAda))
	for _, want := range []string{
		`{"attrs":{"level":1},"content":[{"text":"Runbook"`,
		`{"attrs":{"id":"u-ada","label":"Ada Lovelace"},"type":"mention"}`,
		`{"marks":[{"type":"bold"}],"text":"ops","type":"text"}`,
		`":)"`, `" after"`,
		`"text":"deep"`,
		`"attrs":{"language":"sql"}`, `SELECT 1 WHERE a \u003e b;`,
		`"attrs":{"tone":"danger"}`, `"text":"Careful"`,
		`"type":"tableHeader"`, `"href":"https://x.se"`,
		`"attrs":{"checked":true}`, `"text":"done it"`,
		`[attachment: diagram.png]`, `"text":"Other page"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
}
