package pages

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/clbi/prowiki/internal/identity"
)

// MaxBodyBytes limits the size of a page document.
const MaxBodyBytes = 1 << 20

// EmptyBody is an empty rich text document.
var EmptyBody = json.RawMessage(`{"type":"doc","content":[]}`)

// node is the subset of a ProseMirror/TipTap node that ProWiki inspects.
type node struct {
	Type    string `json:"type"`
	Text    string `json:"text"`
	Content []node `json:"content"`
	Attrs   struct {
		ID    string `json:"id"`
		Label string `json:"label"`
		Key   string `json:"key"`
	} `json:"attrs"`
}

// blockTypes end a line in the plain-text rendering.
var blockTypes = map[string]bool{
	"paragraph": true, "heading": true, "codeBlock": true, "blockquote": true,
	"listItem": true, "taskItem": true, "tableRow": true, "horizontalRule": true,
}

// ParseBody validates a rich text document and returns it with its plain text.
func ParseBody(raw json.RawMessage) (json.RawMessage, string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return EmptyBody, "", nil
	}
	if len(raw) > MaxBodyBytes {
		return nil, "", fmt.Errorf("%w: page body is larger than 1 MiB", identity.ErrInvalid)
	}
	var doc node
	if err := json.Unmarshal(raw, &doc); err != nil || doc.Type != "doc" {
		return nil, "", fmt.Errorf("%w: body must be a rich text document with type \"doc\"", identity.ErrInvalid)
	}
	var b strings.Builder
	writeText(&b, doc)
	return raw, strings.TrimSpace(b.String()), nil
}

func writeText(b *strings.Builder, n node) {
	if n.Type == "text" {
		b.WriteString(n.Text)
		return
	}
	if n.Type == "mention" {
		b.WriteString("@" + n.Attrs.Label)
		return
	}
	if n.Type == "itemEmbed" {
		// An embedded item counts as a mention of its key, so search finds
		// the page by it. Lists and boards are live queries and add no text.
		if n.Attrs.Key != "" {
			b.WriteString(n.Attrs.Key + "\n")
		}
		return
	}
	if n.Type == "hardBreak" {
		b.WriteByte('\n')
		return
	}
	for i, c := range n.Content {
		if n.Type == "tableRow" && i > 0 {
			b.WriteString("\t")
		}
		writeText(b, c)
	}
	if blockTypes[n.Type] && b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
		b.WriteByte('\n')
	}
}

// Mentions returns the user ids of @mentions (mention nodes) in a document,
// each once.
func Mentions(raw json.RawMessage) []string {
	var doc node
	if json.Unmarshal(raw, &doc) != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	var walk func(n node)
	walk = func(n node) {
		if n.Type == "mention" && n.Attrs.ID != "" && !seen[n.Attrs.ID] {
			seen[n.Attrs.ID] = true
			out = append(out, n.Attrs.ID)
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(doc)
	return out
}
