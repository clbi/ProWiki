package pages

import (
	"encoding/json"
	"strings"
)

// DocFromMarkdown builds a page document from a small Markdown subset, for
// shipped content such as management system templates: "#" to "###"
// headings, "- " bullets, "- [ ] " tasks, paragraphs separated by blank
// lines, and "[[items QUERY]]" on its own line for a live item list from
// the given space. Inline formatting is not interpreted.
func DocFromMarkdown(md, spaceKey string) json.RawMessage {
	var content []tnode
	var paraLines, bulletItems, taskItems []string
	flush := func() {
		if len(paraLines) > 0 {
			content = append(content, para(text(strings.Join(paraLines, " "))))
			paraLines = nil
		}
		if len(bulletItems) > 0 {
			content = append(content, bullets(bulletItems...))
			bulletItems = nil
		}
		if len(taskItems) > 0 {
			content = append(content, tasks(taskItems...))
			taskItems = nil
		}
	}
	for _, raw := range strings.Split(md, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case line == "":
			flush()
		case strings.HasPrefix(line, "### "), strings.HasPrefix(line, "## "), strings.HasPrefix(line, "# "):
			flush()
			level := strings.Index(line, " ")
			content = append(content, heading(level, strings.TrimSpace(line[level:])))
		case strings.HasPrefix(line, "- [ ] "):
			if len(paraLines) > 0 || len(bulletItems) > 0 {
				flush()
			}
			taskItems = append(taskItems, strings.TrimSpace(line[6:]))
		case strings.HasPrefix(line, "- "):
			if len(paraLines) > 0 || len(taskItems) > 0 {
				flush()
			}
			bulletItems = append(bulletItems, strings.TrimSpace(line[2:]))
		case strings.HasPrefix(line, "[[items ") && strings.HasSuffix(line, "]]"):
			flush()
			q := strings.TrimSpace(line[len("[[items ") : len(line)-2])
			content = append(content, tnode{"type": "itemList", "attrs": tnode{"space": spaceKey, "query": q, "limit": 50}})
		default:
			if len(bulletItems) > 0 || len(taskItems) > 0 {
				flush()
			}
			paraLines = append(paraLines, line)
		}
	}
	flush()
	if content == nil {
		content = []tnode{}
	}
	return tdoc(content...)
}
