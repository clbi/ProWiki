package importer

import (
	"encoding/json"
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// ConvertStorage turns Confluence storage format, the XHTML of Confluence
// Data Center and Server, into a ProWiki document. User mentions carry a
// user key; mention is called with it.
func ConvertStorage(xhtml string, mention mentionFunc) json.RawMessage {
	// Storage format is XML read here with an HTML parser, which knows
	// neither CDATA sections nor self-closing custom tags.
	xhtml = cdata.ReplaceAllStringFunc(xhtml, func(m string) string { return html.EscapeString(m[9 : len(m)-3]) })
	xhtml = selfClosing.ReplaceAllString(xhtml, "<$1$2></$1>")
	nodes, err := html.ParseFragment(strings.NewReader(xhtml), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	var content []adf
	if err == nil {
		for _, n := range nodes {
			content = append(content, storageNode(n, nil)...)
		}
	}
	c := converter{mention: mention}
	out, _ := json.Marshal(doc{"type": "doc", "content": nonNil(c.blocks(dropBlankText(content)))})
	return out
}

var (
	wsRun       = regexp.MustCompile(`\s+`)
	cdata       = regexp.MustCompile(`(?s)<!\[CDATA\[.*?\]\]>`)
	selfClosing = regexp.MustCompile(`<((?:ac|ri):[\w-]+)((?:\s+[^<>]*?)?)\s*/>`)
)

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// child returns the first child element with the given tag.
func child(n *html.Node, tag string) *html.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == tag {
			return c
		}
	}
	return nil
}

// textOf is the raw text of a node.
func textOf(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func children(n *html.Node, marks []adfMark) []adf {
	var out []adf
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, storageNode(c, marks)...)
	}
	return out
}

// blockChildren is children without the whitespace between blocks.
func blockChildren(n *html.Node) []adf {
	return dropBlankText(children(n, nil))
}

func dropBlankText(in []adf) []adf {
	var out []adf
	for _, a := range in {
		if a.Type == "text" && strings.TrimSpace(a.Text) == "" && len(a.Marks) == 0 {
			continue
		}
		out = append(out, a)
	}
	return out
}

func macroParam(n *html.Node, name string) string {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "ac:parameter" && attr(c, "ac:name") == name {
			return strings.TrimSpace(textOf(c))
		}
	}
	return ""
}

func storageNode(n *html.Node, marks []adfMark) []adf {
	switch n.Type {
	case html.TextNode:
		t := wsRun.ReplaceAllString(n.Data, " ")
		if t == "" {
			return nil
		}
		return []adf{{Type: "text", Text: t, Marks: marks}}
	case html.ElementNode:
	default:
		return nil
	}
	with := func(m adfMark) []adfMark { return append(append([]adfMark(nil), marks...), m) }
	switch n.Data {
	case "p":
		return []adf{{Type: "paragraph", Content: children(n, marks)}}
	case "h1", "h2", "h3", "h4", "h5", "h6":
		return []adf{{Type: "heading", Attrs: map[string]any{"level": float64(n.Data[1] - '0')}, Content: children(n, marks)}}
	case "ul", "ol":
		list := adf{Type: "bulletList"}
		if n.Data == "ol" {
			list.Type = "orderedList"
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && c.Data == "li" {
				list.Content = append(list.Content, adf{Type: "listItem", Content: blockChildren(c)})
			}
		}
		return []adf{list}
	case "blockquote":
		return []adf{{Type: "blockquote", Content: blockChildren(n)}}
	case "hr":
		return []adf{{Type: "rule"}}
	case "br":
		return []adf{{Type: "hardBreak"}}
	case "pre":
		return []adf{{Type: "codeBlock", Content: []adf{{Type: "text", Text: textOf(n)}}}}
	case "table":
		t := adf{Type: "table"}
		var rows func(*html.Node)
		rows = func(p *html.Node) {
			for c := p.FirstChild; c != nil; c = c.NextSibling {
				if c.Type != html.ElementNode {
					continue
				}
				switch c.Data {
				case "tbody", "thead", "tfoot":
					rows(c)
				case "tr":
					row := adf{Type: "tableRow"}
					for cell := c.FirstChild; cell != nil; cell = cell.NextSibling {
						if cell.Type != html.ElementNode || (cell.Data != "td" && cell.Data != "th") {
							continue
						}
						typ := "tableCell"
						if cell.Data == "th" {
							typ = "tableHeader"
						}
						row.Content = append(row.Content, adf{Type: typ, Attrs: map[string]any{"colspan": attr(cell, "colspan"), "rowspan": attr(cell, "rowspan")},
							Content: blockChildren(cell)})
					}
					t.Content = append(t.Content, row)
				}
			}
		}
		rows(n)
		return []adf{t}
	case "strong", "b":
		return children(n, with(adfMark{Type: "strong"}))
	case "em", "i":
		return children(n, with(adfMark{Type: "em"}))
	case "u":
		return children(n, with(adfMark{Type: "underline"}))
	case "s", "del", "strike":
		return children(n, with(adfMark{Type: "strike"}))
	case "code":
		return children(n, with(adfMark{Type: "code"}))
	case "a":
		return children(n, with(adfMark{Type: "link", Attrs: map[string]any{"href": attr(n, "href")}}))
	case "time":
		if d := attr(n, "datetime"); d != "" {
			return []adf{{Type: "text", Text: d, Marks: marks}}
		}
		return nil
	case "ac:task-list":
		list := adf{Type: "taskList"}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || c.Data != "ac:task" {
				continue
			}
			state := "TODO"
			if s := child(c, "ac:task-status"); s != nil && strings.TrimSpace(textOf(s)) == "complete" {
				state = "DONE"
			}
			var body []adf
			if b := child(c, "ac:task-body"); b != nil {
				body = children(b, nil)
			}
			list.Content = append(list.Content, adf{Type: "taskItem", Attrs: map[string]any{"state": state}, Content: body})
		}
		return []adf{list}
	case "ac:link":
		if u := child(n, "ri:user"); u != nil {
			key := attr(u, "ri:userkey")
			if key == "" {
				key = attr(u, "ri:username")
			}
			return []adf{{Type: "mention", Attrs: map[string]any{"id": key}}}
		}
		text := ""
		if b := child(n, "ac:plain-text-link-body"); b != nil {
			text = textOf(b)
		} else if b := child(n, "ac:link-body"); b != nil {
			return children(b, marks)
		}
		if text == "" {
			if p := child(n, "ri:page"); p != nil {
				text = attr(p, "ri:content-title")
			} else if a := child(n, "ri:attachment"); a != nil {
				text = "[attachment: " + attr(a, "ri:filename") + "]"
			} else if u := child(n, "ri:url"); u != nil {
				return []adf{{Type: "text", Text: attr(u, "ri:value"), Marks: with(adfMark{Type: "link", Attrs: map[string]any{"href": attr(u, "ri:value")}})}}
			}
		}
		if text == "" {
			return nil
		}
		return []adf{{Type: "text", Text: text, Marks: marks}}
	case "ac:image":
		name := ""
		if a := child(n, "ri:attachment"); a != nil {
			name = attr(a, "ri:filename")
		} else if u := child(n, "ri:url"); u != nil {
			name = attr(u, "ri:value")
		}
		return []adf{{Type: "text", Text: "[attachment: " + name + "]", Marks: with(adfMark{Type: "em"})}}
	case "ac:emoticon":
		if f := attr(n, "ac:emoji-fallback"); f != "" {
			return []adf{{Type: "text", Text: f, Marks: marks}}
		}
		return nil
	case "ac:structured-macro", "ac:macro":
		return storageMacro(n)
	case "ac:placeholder", "ac:parameter", "script", "style":
		return nil
	default:
		// span, div, ac:layout and anything else: keep what is inside.
		return children(n, marks)
	}
}

func storageMacro(n *html.Node) []adf {
	name := attr(n, "ac:name")
	var body []adf
	if b := child(n, "ac:rich-text-body"); b != nil {
		body = blockChildren(b)
	}
	switch name {
	case "code", "noformat":
		text := ""
		if b := child(n, "ac:plain-text-body"); b != nil {
			text = textOf(b)
		}
		cb := adf{Type: "codeBlock", Attrs: map[string]any{}}
		if lang := strings.ToLower(macroParam(n, "language")); lang != "" {
			cb.Attrs["language"] = lang
		}
		if text != "" {
			cb.Content = []adf{{Type: "text", Text: text}}
		}
		return []adf{cb}
	case "info", "note", "warning", "tip", "panel":
		pt := map[string]string{"info": "info", "panel": "info", "note": "note", "warning": "error", "tip": "success"}[name]
		var out []adf
		if title := macroParam(n, "title"); title != "" {
			out = append(out, adf{Type: "paragraph", Content: []adf{{Type: "text", Text: title, Marks: []adfMark{{Type: "strong"}}}}})
		}
		return []adf{{Type: "panel", Attrs: map[string]any{"panelType": pt}, Content: append(out, body...)}}
	case "expand":
		return []adf{{Type: "expand", Attrs: map[string]any{"title": macroParam(n, "title")}, Content: body}}
	case "status":
		if t := macroParam(n, "title"); t != "" {
			return []adf{{Type: "status", Attrs: map[string]any{"text": t}}}
		}
		return nil
	case "jira":
		if key := macroParam(n, "key"); key != "" {
			return []adf{{Type: "text", Text: key, Marks: []adfMark{{Type: "code"}}}}
		}
		return nil
	default:
		// Macros such as the table of contents or child pages only make
		// sense in Confluence; keep a body if there is one.
		return body
	}
}
