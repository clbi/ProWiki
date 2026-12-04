package importer

import (
	"encoding/json"
	"regexp"
	"strings"
)

// ConvertWiki turns Jira wiki markup, the text format of Jira Data Center
// and Server (REST API v2), into a ProWiki document. Mentions are written
// [~username]; mention is called with the username.
func ConvertWiki(text string, mention mentionFunc) json.RawMessage {
	nodes := parseWiki(strings.ReplaceAll(text, "\r\n", "\n"))
	c := converter{mention: mention}
	out, _ := json.Marshal(doc{"type": "doc", "content": nonNil(c.blocks(nodes))})
	return out
}

var (
	wikiHeading = regexp.MustCompile(`^h([1-6])\.\s+(.*)$`)
	wikiList    = regexp.MustCompile(`^([*#-]+)\s+(.*)$`)
	wikiCodeTag = regexp.MustCompile(`^\{(code|noformat)(?::([^}]*))?\}(.*)$`)
	wikiRule    = regexp.MustCompile(`^-{4,}$`)
	wikiPanel   = regexp.MustCompile(`^\{(panel|info|note|warning|tip|quote)(?::[^}]*)?\}(.*)$`)
)

// parseWiki parses block structure line by line.
func parseWiki(text string) []adf {
	lines := strings.Split(text, "\n")
	var out []adf
	var para []string
	flush := func() {
		if len(para) > 0 {
			var in []adf
			for i, l := range para {
				if i > 0 {
					in = append(in, adf{Type: "hardBreak"})
				}
				in = append(in, wikiInline(l, nil)...)
			}
			out = append(out, adf{Type: "paragraph", Content: in})
			para = nil
		}
	}
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "":
			flush()
		case wikiCodeTag.MatchString(trimmed):
			flush()
			m := wikiCodeTag.FindStringSubmatch(trimmed)
			tag, rest := m[1], m[3]
			lang := ""
			if tag == "code" && m[2] != "" {
				for _, p := range strings.Split(m[2], "|") {
					if !strings.Contains(p, "=") {
						lang = strings.ToLower(strings.TrimSpace(p))
					} else if k, v, _ := strings.Cut(p, "="); strings.TrimSpace(k) == "language" {
						lang = strings.ToLower(strings.TrimSpace(v))
					}
				}
			}
			end := "{" + tag + "}"
			var body []string
			if idx := strings.Index(rest, end); idx >= 0 {
				body = append(body, rest[:idx])
			} else {
				if rest != "" {
					body = append(body, rest)
				}
				for i++; i < len(lines); i++ {
					if idx := strings.Index(lines[i], end); idx >= 0 {
						if s := lines[i][:idx]; s != "" {
							body = append(body, s)
						}
						break
					}
					body = append(body, lines[i])
				}
			}
			n := adf{Type: "codeBlock", Attrs: map[string]any{}}
			if lang != "" {
				n.Attrs["language"] = lang
			}
			if s := strings.Join(body, "\n"); s != "" {
				n.Content = []adf{{Type: "text", Text: s}}
			}
			out = append(out, n)
		case wikiPanel.MatchString(trimmed):
			flush()
			m := wikiPanel.FindStringSubmatch(trimmed)
			tag := m[1]
			end := "{" + tag + "}"
			var body []string
			rest := m[2]
			if idx := strings.Index(rest, end); idx >= 0 {
				body = append(body, rest[:idx])
			} else {
				if rest != "" {
					body = append(body, rest)
				}
				for i++; i < len(lines); i++ {
					if idx := strings.Index(lines[i], end); idx >= 0 {
						body = append(body, lines[i][:idx])
						break
					}
					body = append(body, lines[i])
				}
			}
			inner := parseWiki(strings.Join(body, "\n"))
			if tag == "quote" {
				out = append(out, adf{Type: "blockquote", Content: inner})
			} else {
				pt := map[string]string{"panel": "info", "info": "info", "note": "note", "warning": "error", "tip": "success"}[tag]
				out = append(out, adf{Type: "panel", Attrs: map[string]any{"panelType": pt}, Content: inner})
			}
		case wikiHeading.MatchString(trimmed):
			flush()
			m := wikiHeading.FindStringSubmatch(trimmed)
			out = append(out, adf{Type: "heading", Attrs: map[string]any{"level": float64(m[1][0] - '0')}, Content: wikiInline(m[2], nil)})
		case strings.HasPrefix(trimmed, "bq. "):
			flush()
			out = append(out, adf{Type: "blockquote", Content: []adf{{Type: "paragraph", Content: wikiInline(trimmed[4:], nil)}}})
		case wikiRule.MatchString(trimmed):
			flush()
			out = append(out, adf{Type: "rule"})
		case strings.HasPrefix(trimmed, "|"):
			flush()
			var rows []string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|"); i++ {
				rows = append(rows, strings.TrimSpace(lines[i]))
			}
			i--
			out = append(out, wikiTable(rows))
		case wikiList.MatchString(trimmed):
			flush()
			var items [][2]string
			for ; i < len(lines); i++ {
				t := strings.TrimSpace(lines[i])
				m := wikiList.FindStringSubmatch(t)
				if m == nil {
					break
				}
				items = append(items, [2]string{m[1], m[2]})
			}
			i--
			out = append(out, wikiListNodes(items, 1)...)
		default:
			para = append(para, trimmed)
		}
	}
	flush()
	return out
}

// wikiListNodes builds nested lists from items with their prefix ("*",
// "#", "*#" ...), starting at the given depth.
func wikiListNodes(items [][2]string, depth int) []adf {
	var out []adf
	for i := 0; i < len(items); {
		prefix := items[i][0]
		if len(prefix) < depth {
			i++
			continue
		}
		kind := "bulletList"
		if prefix[depth-1] == '#' {
			kind = "orderedList"
		}
		list := adf{Type: kind}
		for i < len(items) && len(items[i][0]) >= depth {
			p := items[i][0]
			k := "bulletList"
			if p[depth-1] == '#' {
				k = "orderedList"
			}
			if k != kind && len(p) == depth {
				break
			}
			if len(p) == depth {
				list.Content = append(list.Content, adf{Type: "listItem", Content: []adf{{Type: "paragraph", Content: wikiInline(items[i][1], nil)}}})
				i++
				continue
			}
			// Deeper items belong to the last item.
			j := i
			for j < len(items) && len(items[j][0]) > depth {
				j++
			}
			nested := wikiListNodes(items[i:j], depth+1)
			if len(list.Content) == 0 {
				list.Content = append(list.Content, adf{Type: "listItem", Content: []adf{{Type: "paragraph"}}})
			}
			last := &list.Content[len(list.Content)-1]
			last.Content = append(last.Content, nested...)
			i = j
		}
		out = append(out, list)
	}
	return out
}

func wikiTable(rows []string) adf {
	t := adf{Type: "table"}
	for _, r := range rows {
		row := adf{Type: "tableRow"}
		header := strings.HasPrefix(r, "||")
		sep := "|"
		if header {
			sep = "||"
		}
		r = strings.TrimSuffix(strings.TrimPrefix(r, sep), sep)
		if header {
			r = strings.ReplaceAll(r, "||", "|")
		}
		// Split on | outside [links|...] and {macros}.
		for _, cell := range splitWikiCells(r) {
			typ := "tableCell"
			if header || strings.HasPrefix(cell, "|") {
				typ = "tableHeader"
				cell = strings.TrimPrefix(cell, "|")
			}
			row.Content = append(row.Content, adf{Type: typ, Content: []adf{{Type: "paragraph", Content: wikiInline(strings.TrimSpace(cell), nil)}}})
		}
		t.Content = append(t.Content, row)
	}
	return t
}

func splitWikiCells(r string) []string {
	var cells []string
	depth, start := 0, 0
	for i := 0; i < len(r); i++ {
		switch r[i] {
		case '[', '{':
			depth++
		case ']', '}':
			if depth > 0 {
				depth--
			}
		case '|':
			if depth == 0 {
				// "||" inside a row starts a header cell.
				cells = append(cells, r[start:i])
				start = i + 1
			}
		}
	}
	return append(cells, r[start:])
}

type wikiPattern struct {
	re   *regexp.Regexp
	kind string
}

// Inline patterns, tried left to right; the earliest match wins.
var wikiInlines = []wikiPattern{
	{regexp.MustCompile(`\{\{(.+?)\}\}`), "code"},
	{regexp.MustCompile(`\[~(?:accountid:)?([^\]]+)\]`), "mention"},
	{regexp.MustCompile(`\[([^\]|]*)\|([^\]]+)\]`), "link"},
	{regexp.MustCompile(`\[((?:https?://|mailto:)[^\]]+)\]`), "url"},
	{regexp.MustCompile(`!([^!\s|]+)(?:\|[^!]*)?!`), "image"},
	{regexp.MustCompile(`\{color(?::[^}]*)?\}(.*?)\{color\}`), "plain"},
	{regexp.MustCompile(`(?:^|[^\w*])\*([^\s*](?:[^*]*[^\s*])?)\*(?:$|[^\w*])`), "strong"},
	{regexp.MustCompile(`(?:^|[^\w_])_([^\s_](?:[^_]*[^\s_])?)_(?:$|[^\w_])`), "em"},
	{regexp.MustCompile(`(?:^|[^\w-])-([^\s-](?:[^-]*[^\s-])?)-(?:$|[^\w-])`), "strike"},
	{regexp.MustCompile(`(?:^|[^\w+])\+([^\s+](?:[^+]*[^\s+])?)\+(?:$|[^\w+])`), "underline"},
	{regexp.MustCompile(`\\\\`), "break"},
	{regexp.MustCompile(`(https?://[^\s\]|]+)`), "bare"},
}

// wikiInline parses inline markup into ADF text nodes carrying marks.
func wikiInline(s string, marks []adfMark) []adf {
	var out []adf
	for s != "" {
		best, bestStart := -1, len(s)
		var loc []int
		for i, p := range wikiInlines {
			m := p.re.FindStringSubmatchIndex(s)
			if m == nil {
				continue
			}
			start := m[0]
			if p.kind == "strong" || p.kind == "em" || p.kind == "strike" || p.kind == "underline" {
				start = m[2] - 1 // the opening marker, after a leading boundary character
			}
			if start < bestStart {
				best, bestStart, loc = i, start, m
			}
		}
		if best < 0 {
			out = append(out, adf{Type: "text", Text: s, Marks: marks})
			break
		}
		if bestStart > 0 {
			out = append(out, adf{Type: "text", Text: s[:bestStart], Marks: marks})
		}
		kind := wikiInlines[best].kind
		end := loc[1]
		group := func(n int) string { return s[loc[2*n]:loc[2*n+1]] }
		with := func(m adfMark) []adfMark { return append(append([]adfMark(nil), marks...), m) }
		switch kind {
		case "code":
			out = append(out, adf{Type: "text", Text: group(1), Marks: with(adfMark{Type: "code"})})
		case "mention":
			out = append(out, adf{Type: "mention", Attrs: map[string]any{"id": group(1), "text": group(1)}})
		case "link":
			text := group(1)
			if text == "" {
				text = group(2)
			}
			out = append(out, wikiInline(text, with(adfMark{Type: "link", Attrs: map[string]any{"href": strings.TrimSpace(group(2))}}))...)
		case "url", "bare":
			out = append(out, adf{Type: "text", Text: group(1), Marks: with(adfMark{Type: "link", Attrs: map[string]any{"href": group(1)}})})
		case "image":
			out = append(out, adf{Type: "text", Text: "[attachment: " + group(1) + "]", Marks: with(adfMark{Type: "em"})})
		case "plain":
			out = append(out, wikiInline(group(1), marks)...)
		case "break":
			out = append(out, adf{Type: "hardBreak"})
		default:
			out = append(out, wikiInline(group(1), with(adfMark{Type: kind}))...)
			end = loc[3] + 1 // keep the trailing boundary character
		}
		s = s[end:]
	}
	return out
}
