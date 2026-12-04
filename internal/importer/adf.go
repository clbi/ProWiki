package importer

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// adf is a node of the Atlassian Document Format, used by Jira Cloud (REST
// API v3) and Confluence Cloud (atlas_doc_format). It is close to the
// ProseMirror documents ProWiki stores, so most nodes map one to one.
type adf struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Attrs   map[string]any `json:"attrs"`
	Marks   []adfMark      `json:"marks"`
	Content []adf          `json:"content"`
}

type adfMark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs"`
}

// doc is a ProWiki rich text node.
type doc = map[string]any

// mentionFunc resolves an Atlassian account id to a ProWiki user.
type mentionFunc func(accountID string) (userID, name string, ok bool)

type converter struct {
	mention mentionFunc
}

// ConvertADF turns an ADF document into a ProWiki document. Images and
// attachments become a placeholder naming them; macros without a body are
// left out.
func ConvertADF(raw json.RawMessage, mention mentionFunc) json.RawMessage {
	var root adf
	if len(raw) == 0 || json.Unmarshal(raw, &root) != nil {
		root = adf{Type: "doc"}
	}
	c := converter{mention: mention}
	out, _ := json.Marshal(doc{"type": "doc", "content": nonNil(c.blocks(root.Content))})
	return out
}

// PlainDoc is a ProWiki document of plain paragraphs, for text that is not
// ADF (Jira wiki markup on older APIs).
func PlainDoc(text string) json.RawMessage {
	var content []doc
	for _, p := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n\n") {
		if p = strings.TrimSpace(p); p != "" {
			content = append(content, doc{"type": "paragraph", "content": []doc{{"type": "text", "text": p}}})
		}
	}
	out, _ := json.Marshal(doc{"type": "doc", "content": nonNil(content)})
	return out
}

func nonNil(d []doc) []doc {
	if d == nil {
		return []doc{}
	}
	return d
}

var inlineTypes = map[string]bool{
	"text": true, "hardBreak": true, "mention": true, "emoji": true, "inlineCard": true, "status": true, "date": true,
	"inlineExtension": true, "placeholder": true, "mediaInline": true,
}

// blocks converts nodes in a block position. Runs of inline nodes are
// wrapped in a paragraph.
func (c converter) blocks(nodes []adf) []doc {
	var run []adf
	var res []doc
	flush := func() {
		if len(run) > 0 {
			if in := c.inlines(run); len(in) > 0 {
				res = append(res, doc{"type": "paragraph", "content": in})
			}
			run = nil
		}
	}
	for _, n := range nodes {
		if inlineTypes[n.Type] {
			run = append(run, n)
			continue
		}
		flush()
		res = append(res, c.block(n)...)
	}
	flush()
	return res
}

// blocksOrEmpty is blocks, with an empty paragraph when there are none, for
// nodes that must hold at least one block.
func (c converter) blocksOrEmpty(nodes []adf) []doc {
	if b := c.blocks(nodes); len(b) > 0 {
		return b
	}
	return []doc{{"type": "paragraph"}}
}

func withContent(d doc, content []doc) doc {
	if len(content) > 0 {
		d["content"] = content
	}
	return d
}

func (c converter) block(n adf) []doc {
	switch n.Type {
	case "paragraph":
		return []doc{withContent(doc{"type": "paragraph"}, c.inlines(n.Content))}
	case "heading":
		level := min(max(intAttr(n.Attrs, "level", 1), 1), 6)
		return []doc{withContent(doc{"type": "heading", "attrs": doc{"level": level}}, c.inlines(n.Content))}
	case "bulletList":
		return []doc{{"type": "bulletList", "content": c.listItems(n.Content)}}
	case "orderedList":
		return []doc{{"type": "orderedList", "attrs": doc{"start": max(intAttr(n.Attrs, "order", 1), 1)}, "content": c.listItems(n.Content)}}
	case "codeBlock":
		var b strings.Builder
		for _, t := range n.Content {
			b.WriteString(t.Text)
		}
		d := doc{"type": "codeBlock", "attrs": doc{"language": nil}}
		if lang, _ := n.Attrs["language"].(string); lang != "" {
			d["attrs"] = doc{"language": lang}
		}
		if b.Len() > 0 {
			d["content"] = []doc{{"type": "text", "text": b.String()}}
		}
		return []doc{d}
	case "blockquote":
		return []doc{{"type": "blockquote", "content": c.blocksOrEmpty(n.Content)}}
	case "rule":
		return []doc{{"type": "horizontalRule"}}
	case "panel":
		return []doc{{"type": "callout", "attrs": doc{"tone": panelTone(strAttr(n.Attrs, "panelType"))}, "content": c.blocksOrEmpty(n.Content)}}
	case "table":
		var rows []doc
		for _, r := range n.Content {
			if r.Type != "tableRow" {
				continue
			}
			var cells []doc
			for _, cell := range r.Content {
				typ := "tableCell"
				if cell.Type == "tableHeader" {
					typ = "tableHeader"
				}
				attrs := doc{"colspan": max(intAttr(cell.Attrs, "colspan", 1), 1), "rowspan": max(intAttr(cell.Attrs, "rowspan", 1), 1)}
				cells = append(cells, doc{"type": typ, "attrs": attrs, "content": c.blocksOrEmpty(cell.Content)})
			}
			if len(cells) > 0 {
				rows = append(rows, doc{"type": "tableRow", "content": cells})
			}
		}
		if len(rows) == 0 {
			return nil
		}
		return []doc{{"type": "table", "content": rows}}
	case "taskList":
		var items []doc
		for _, it := range n.Content {
			switch it.Type {
			case "taskItem":
				items = append(items, doc{"type": "taskItem", "attrs": doc{"checked": strAttr(it.Attrs, "state") == "DONE"},
					"content": c.blocksOrEmpty(it.Content)})
			case "taskList":
				// A nested list belongs to the previous item.
				if len(items) > 0 {
					last := items[len(items)-1]
					last["content"] = append(last["content"].([]doc), c.block(it)...)
				} else {
					items = append(items, doc{"type": "taskItem", "attrs": doc{"checked": false}, "content": append([]doc{{"type": "paragraph"}}, c.block(it)...)})
				}
			}
		}
		if len(items) == 0 {
			return nil
		}
		return []doc{{"type": "taskList", "content": items}}
	case "decisionList":
		var items []doc
		for _, it := range n.Content {
			items = append(items, doc{"type": "listItem", "content": c.blocksOrEmpty(it.Content)})
		}
		if len(items) == 0 {
			return nil
		}
		return []doc{{"type": "bulletList", "content": items}}
	case "expand", "nestedExpand":
		var out []doc
		if title := strAttr(n.Attrs, "title"); title != "" {
			out = append(out, doc{"type": "paragraph", "content": []doc{{"type": "text", "text": title, "marks": []doc{{"type": "bold"}}}}})
		}
		return append(out, c.blocks(n.Content)...)
	case "mediaSingle", "mediaGroup":
		var out []doc
		for _, m := range n.Content {
			if m.Type == "media" {
				out = append(out, c.mediaPlaceholder(m))
			}
		}
		return out
	case "media":
		return []doc{c.mediaPlaceholder(n)}
	case "blockCard", "embedCard":
		if url := strAttr(n.Attrs, "url"); url != "" {
			return []doc{{"type": "paragraph", "content": []doc{linkText(url, url)}}}
		}
		return nil
	case "extension":
		return nil
	default:
		// bodiedExtension, layoutSection, layoutColumn and anything new:
		// keep what is inside.
		return c.blocks(n.Content)
	}
}

func (c converter) listItems(nodes []adf) []doc {
	var items []doc
	for _, it := range nodes {
		if it.Type == "listItem" {
			items = append(items, doc{"type": "listItem", "content": c.blocksOrEmpty(it.Content)})
		}
	}
	if len(items) == 0 {
		items = []doc{{"type": "listItem", "content": []doc{{"type": "paragraph"}}}}
	}
	return items
}

func (c converter) mediaPlaceholder(m adf) doc {
	name := strAttr(m.Attrs, "alt")
	if name == "" {
		name = strAttr(m.Attrs, "id")
	}
	return doc{"type": "paragraph", "content": []doc{{"type": "text", "text": "[attachment: " + name + "]", "marks": []doc{{"type": "italic"}}}}}
}

func panelTone(t string) string {
	switch t {
	case "success", "tip":
		return "success"
	case "warning", "note":
		return "warning"
	case "error":
		return "danger"
	default:
		return "info"
	}
}

func (c converter) inlines(nodes []adf) []doc {
	var out []doc
	for _, n := range nodes {
		switch n.Type {
		case "text":
			if n.Text == "" {
				continue
			}
			t := doc{"type": "text", "text": n.Text}
			if marks := convertMarks(n.Marks); len(marks) > 0 {
				t["marks"] = marks
			}
			out = append(out, t)
		case "hardBreak":
			out = append(out, doc{"type": "hardBreak"})
		case "mention":
			id, text := strAttr(n.Attrs, "id"), strings.TrimPrefix(strAttr(n.Attrs, "text"), "@")
			if c.mention != nil {
				if uid, name, ok := c.mention(id); ok {
					out = append(out, doc{"type": "mention", "attrs": doc{"id": uid, "label": name}})
					continue
				}
			}
			if text == "" {
				text = "someone"
			}
			out = append(out, doc{"type": "text", "text": "@" + text})
		case "emoji":
			if t := strAttr(n.Attrs, "text"); t != "" {
				out = append(out, doc{"type": "text", "text": t})
			} else if s := strAttr(n.Attrs, "shortName"); s != "" {
				out = append(out, doc{"type": "text", "text": s})
			}
		case "inlineCard":
			if url := strAttr(n.Attrs, "url"); url != "" {
				out = append(out, linkText(url, url))
			}
		case "status":
			if t := strAttr(n.Attrs, "text"); t != "" {
				out = append(out, doc{"type": "text", "text": strings.ToUpper(t), "marks": []doc{{"type": "code"}}})
			}
		case "date":
			if ms, err := strconv.ParseInt(strAttr(n.Attrs, "timestamp"), 10, 64); err == nil {
				out = append(out, doc{"type": "text", "text": time.UnixMilli(ms).UTC().Format(time.DateOnly)})
			}
		case "mediaInline":
			out = append(out, doc{"type": "text", "text": "[attachment]", "marks": []doc{{"type": "italic"}}})
		default:
			out = append(out, c.inlines(n.Content)...)
		}
	}
	return out
}

func linkText(text, href string) doc {
	if !safeHref(href) {
		return doc{"type": "text", "text": text}
	}
	return doc{"type": "text", "text": text, "marks": []doc{{"type": "link", "attrs": doc{"href": href}}}}
}

func convertMarks(marks []adfMark) []doc {
	var out []doc
	for _, m := range marks {
		switch m.Type {
		case "strong":
			out = append(out, doc{"type": "bold"})
		case "em":
			out = append(out, doc{"type": "italic"})
		case "code", "strike", "underline":
			out = append(out, doc{"type": m.Type})
		case "link":
			if href := strAttr(m.Attrs, "href"); safeHref(href) {
				out = append(out, doc{"type": "link", "attrs": doc{"href": href}})
			}
		}
	}
	return out
}

// safeHref keeps links that cannot run script in the browser.
func safeHref(h string) bool {
	l := strings.ToLower(strings.TrimSpace(h))
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "mailto:") ||
		strings.HasPrefix(l, "/") || strings.HasPrefix(l, "#")
}

func strAttr(a map[string]any, k string) string {
	s, _ := a[k].(string)
	return s
}

func intAttr(a map[string]any, k string, def int) int {
	switch v := a[k].(type) {
	case float64:
		return int(v)
	case string:
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}
