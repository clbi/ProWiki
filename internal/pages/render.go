package pages

import (
	"encoding/json"
	"fmt"
	"html"
	"strconv"
	"strings"
)

// rnode is a rich text node as stored, for rendering.
type rnode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Attrs   map[string]any `json:"attrs"`
	Marks   []rnode        `json:"marks"`
	Content []rnode        `json:"content"`
}

func parseDoc(raw json.RawMessage) rnode {
	var d rnode
	_ = json.Unmarshal(raw, &d)
	return d
}

func attrString(a map[string]any, k string) string {
	switch v := a[k].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func attrInt(a map[string]any, k string, def int) int {
	if v, ok := a[k].(float64); ok {
		return int(v)
	}
	return def
}

// ToMarkdown renders a rich text document as GitHub-flavoured Markdown, for
// systems such as GitLab and GitHub. Live item lists and boards are left out.
func ToMarkdown(raw json.RawMessage) string {
	var b strings.Builder
	mdBlocks(&b, parseDoc(raw).Content, "")
	return strings.TrimSpace(b.String())
}

func mdBlocks(b *strings.Builder, nodes []rnode, indent string) {
	for _, n := range nodes {
		mdBlock(b, n, indent)
	}
}

func mdBlock(b *strings.Builder, n rnode, indent string) {
	switch n.Type {
	case "paragraph":
		b.WriteString(indent + mdInline(n.Content) + "\n\n")
	case "heading":
		b.WriteString(indent + strings.Repeat("#", min(max(attrInt(n.Attrs, "level", 1), 1), 6)) + " " + mdInline(n.Content) + "\n\n")
	case "bulletList", "orderedList", "taskList":
		num := attrInt(n.Attrs, "start", 1)
		for _, it := range n.Content {
			marker := "- "
			switch {
			case n.Type == "orderedList":
				marker = strconv.Itoa(num) + ". "
				num++
			case it.Type == "taskItem":
				marker = "- [ ] "
				if v, _ := it.Attrs["checked"].(bool); v {
					marker = "- [x] "
				}
			}
			var inner strings.Builder
			mdBlocks(&inner, it.Content, "")
			lines := strings.Split(strings.TrimRight(inner.String(), "\n"), "\n")
			pad := strings.Repeat(" ", len(marker))
			for i, l := range lines {
				switch {
				case i == 0:
					b.WriteString(indent + marker + l + "\n")
				case l == "":
				default:
					b.WriteString(indent + pad + l + "\n")
				}
			}
		}
		b.WriteString("\n")
	case "codeBlock":
		b.WriteString(indent + "```" + attrString(n.Attrs, "language") + "\n")
		for _, l := range strings.Split(plain(n.Content), "\n") {
			b.WriteString(indent + l + "\n")
		}
		b.WriteString(indent + "```\n\n")
	case "blockquote", "callout":
		var inner strings.Builder
		mdBlocks(&inner, n.Content, "")
		for _, l := range strings.Split(strings.TrimRight(inner.String(), "\n"), "\n") {
			b.WriteString(indent + strings.TrimRight("> "+l, " ") + "\n")
		}
		b.WriteString("\n")
	case "horizontalRule":
		b.WriteString(indent + "---\n\n")
	case "table":
		for i, row := range n.Content {
			cells := make([]string, len(row.Content))
			for j, c := range row.Content {
				var inner strings.Builder
				mdBlocks(&inner, c.Content, "")
				cells[j] = strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(inner.String()), "\n\n", "<br>"), "|", "\\|")
			}
			b.WriteString(indent + "| " + strings.Join(cells, " | ") + " |\n")
			if i == 0 {
				b.WriteString(indent + strings.Repeat("| --- ", len(cells)) + "|\n")
			}
		}
		b.WriteString("\n")
	case "image":
		b.WriteString(indent + "![" + attrString(n.Attrs, "alt") + "](" + attrString(n.Attrs, "src") + ")\n\n")
	case "itemEmbed":
		if k := attrString(n.Attrs, "key"); k != "" {
			b.WriteString(indent + k + "\n\n")
		}
	default:
		mdBlocks(b, n.Content, indent)
	}
}

var mdEscaper = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`", "[", `\[`, "]", `\]`, "<", "&lt;")

func mdInline(nodes []rnode) string {
	var b strings.Builder
	for _, n := range nodes {
		switch n.Type {
		case "text":
			t := n.Text
			code := hasMark(n, "code")
			if code {
				t = "`" + strings.ReplaceAll(t, "`", "'") + "`"
			} else {
				t = mdEscaper.Replace(t)
			}
			for _, m := range n.Marks {
				switch m.Type {
				case "bold":
					t = "**" + t + "**"
				case "italic":
					t = "_" + t + "_"
				case "strike":
					t = "~~" + t + "~~"
				case "link":
					if href := attrString(m.Attrs, "href"); safeLink(href) {
						t = "[" + t + "](" + strings.ReplaceAll(href, ")", "%29") + ")"
					}
				}
			}
			b.WriteString(t)
		case "hardBreak":
			b.WriteString("  \n")
		case "mention":
			b.WriteString("@" + mdEscaper.Replace(attrString(n.Attrs, "label")))
		case "itemEmbed":
			b.WriteString(attrString(n.Attrs, "key"))
		default:
			b.WriteString(mdInline(n.Content))
		}
	}
	return b.String()
}

func hasMark(n rnode, t string) bool {
	for _, m := range n.Marks {
		if m.Type == t {
			return true
		}
	}
	return false
}

func safeLink(h string) bool {
	l := strings.ToLower(strings.TrimSpace(h))
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "mailto:")
}

func plain(nodes []rnode) string {
	var b strings.Builder
	for _, n := range nodes {
		if n.Type == "text" {
			b.WriteString(n.Text)
		} else if n.Type == "hardBreak" {
			b.WriteString("\n")
		} else {
			b.WriteString(plain(n.Content))
		}
	}
	return b.String()
}

// ToHTML renders a rich text document as simple, escaped HTML, for systems
// such as Azure DevOps that store HTML.
func ToHTML(raw json.RawMessage) string {
	var b strings.Builder
	htmlBlocks(&b, parseDoc(raw).Content)
	return b.String()
}

func htmlBlocks(b *strings.Builder, nodes []rnode) {
	for _, n := range nodes {
		htmlBlock(b, n)
	}
}

func htmlBlock(b *strings.Builder, n rnode) {
	wrap := func(tag string) {
		b.WriteString("<" + tag + ">")
		htmlBlocks(b, n.Content)
		b.WriteString("</" + tag + ">")
	}
	switch n.Type {
	case "paragraph":
		b.WriteString("<p>" + htmlInline(n.Content) + "</p>")
	case "heading":
		l := min(max(attrInt(n.Attrs, "level", 1), 1), 6)
		fmt.Fprintf(b, "<h%d>%s</h%d>", l, htmlInline(n.Content), l)
	case "bulletList", "taskList":
		wrap("ul")
	case "orderedList":
		wrap("ol")
	case "listItem":
		wrap("li")
	case "taskItem":
		box := "&#9744; "
		if v, _ := n.Attrs["checked"].(bool); v {
			box = "&#9745; "
		}
		b.WriteString("<li>" + box)
		htmlBlocks(b, n.Content)
		b.WriteString("</li>")
	case "codeBlock":
		b.WriteString("<pre><code>" + html.EscapeString(plain(n.Content)) + "</code></pre>")
	case "blockquote", "callout":
		wrap("blockquote")
	case "horizontalRule":
		b.WriteString("<hr>")
	case "table":
		wrap("table")
	case "tableRow":
		wrap("tr")
	case "tableHeader":
		wrap("th")
	case "tableCell":
		wrap("td")
	case "image":
		if src := attrString(n.Attrs, "src"); safeLink(src) {
			b.WriteString(`<img src="` + html.EscapeString(src) + `" alt="` + html.EscapeString(attrString(n.Attrs, "alt")) + `">`)
		}
	case "itemEmbed":
		if k := attrString(n.Attrs, "key"); k != "" {
			b.WriteString("<p>" + html.EscapeString(k) + "</p>")
		}
	default:
		htmlBlocks(b, n.Content)
	}
}

func htmlInline(nodes []rnode) string {
	var b strings.Builder
	for _, n := range nodes {
		switch n.Type {
		case "text":
			t := html.EscapeString(n.Text)
			for _, m := range n.Marks {
				switch m.Type {
				case "bold":
					t = "<strong>" + t + "</strong>"
				case "italic":
					t = "<em>" + t + "</em>"
				case "strike":
					t = "<s>" + t + "</s>"
				case "underline":
					t = "<u>" + t + "</u>"
				case "code":
					t = "<code>" + t + "</code>"
				case "link":
					if href := attrString(m.Attrs, "href"); safeLink(href) {
						t = `<a href="` + html.EscapeString(href) + `">` + t + "</a>"
					}
				}
			}
			b.WriteString(t)
		case "hardBreak":
			b.WriteString("<br>")
		case "mention":
			b.WriteString("@" + html.EscapeString(attrString(n.Attrs, "label")))
		case "itemEmbed":
			b.WriteString(html.EscapeString(attrString(n.Attrs, "key")))
		default:
			b.WriteString(htmlInline(n.Content))
		}
	}
	return b.String()
}
