package pages

import (
	"encoding/json"
	"strings"
)

// DocFromMarkdown builds a page document from a small Markdown subset, for
// shipped content such as management system templates: "#" to "###"
// headings, "- " bullets, "- [ ] " tasks, paragraphs separated by blank
// lines, fenced code blocks (a "mermaid" fence becomes a diagram), and
// "[[items QUERY]]" on its own line for a live item list from the given
// space. Inline formatting is not interpreted.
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
	var fence []string
	var fenceLang string
	inFence := false
	for _, raw := range strings.Split(md, "\n") {
		line := strings.TrimSpace(raw)
		if inFence {
			if line == "```" {
				inFence = false
				block := tnode{"type": "codeBlock", "attrs": tnode{"language": nilIfEmpty(fenceLang)}}
				if code := strings.Join(fence, "\n"); code != "" {
					block["content"] = []tnode{text(code)}
				}
				content = append(content, block)
				continue
			}
			fence = append(fence, strings.TrimRight(raw, " \t\r"))
			continue
		}
		switch {
		case strings.HasPrefix(line, "```"):
			flush()
			inFence, fence, fenceLang = true, nil, strings.TrimSpace(line[3:])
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
	if inFence && len(fence) > 0 {
		content = append(content, tnode{"type": "codeBlock", "attrs": tnode{"language": nilIfEmpty(fenceLang)}, "content": []tnode{text(strings.Join(fence, "\n"))}})
	}
	if content == nil {
		content = []tnode{}
	}
	return tdoc(content...)
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// DocFromText builds a page document from plain text, such as an email:
// blank lines separate paragraphs and single line breaks are kept.
func DocFromText(s string) json.RawMessage {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	var content []tnode
	for _, block := range strings.Split(s, "\n\n") {
		block = strings.Trim(block, "\n")
		if strings.TrimSpace(block) == "" {
			continue
		}
		var parts []tnode
		for i, line := range strings.Split(block, "\n") {
			if i > 0 {
				parts = append(parts, tnode{"type": "hardBreak"})
			}
			if line != "" {
				parts = append(parts, text(line))
			}
		}
		content = append(content, para(parts...))
	}
	return tdoc(content...)
}
