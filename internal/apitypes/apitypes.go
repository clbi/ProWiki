// Package apitypes generates TypeScript types for the web client from the
// component schemas in openapi.yaml, so the spec and the frontend cannot
// drift apart unnoticed (F-10).
//
// Property presence: request schemas (names ending in Input or starting with
// New) follow their required list, so other properties are optional. Every
// other schema describes what the server writes, where a property is always
// present unless it is marked "x-optional: true" (Go's omitempty).
package apitypes

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const header = `// Code generated from internal/server/openapi.yaml by internal/apitypes. DO NOT EDIT.
// Regenerate with: npm run gen:types

`

// Generate returns a TypeScript module with one exported type per schema.
func Generate(spec []byte) ([]byte, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(spec, &root); err != nil {
		return nil, err
	}
	if len(root.Content) == 0 {
		return nil, fmt.Errorf("empty spec")
	}
	schemas := get(get(root.Content[0], "components"), "schemas")
	if schemas == nil || schemas.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("no components.schemas in spec")
	}
	type entry struct {
		name string
		node *yaml.Node
	}
	var list []entry
	for i := 0; i+1 < len(schemas.Content); i += 2 {
		list = append(list, entry{schemas.Content[i].Value, schemas.Content[i+1]})
	}
	slices.SortFunc(list, func(a, b entry) int { return strings.Compare(a.name, b.name) })

	var b bytes.Buffer
	b.WriteString(header)
	for i, e := range list {
		if i > 0 {
			b.WriteByte('\n')
		}
		g := gen{input: strings.HasSuffix(e.name, "Input") || strings.HasPrefix(e.name, "New")}
		writeDoc(&b, "", str(get(e.node, "description")))
		t, err := g.typ(e.node, "")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.name, err)
		}
		fmt.Fprintf(&b, "export type %s = %s\n", e.name, t)
	}
	return b.Bytes(), nil
}

type gen struct{ input bool }

var ident = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

func (g gen) typ(n *yaml.Node, indent string) (string, error) {
	if n == nil {
		return "unknown", nil
	}
	if n.Kind == yaml.ScalarNode && n.Tag == "!!bool" {
		if n.Value == "true" {
			return "unknown", nil
		}
		return "never", nil
	}
	if n.Kind != yaml.MappingNode {
		return "", fmt.Errorf("line %d: schema must be a mapping", n.Line)
	}
	if ref := str(get(n, "$ref")); ref != "" {
		name, ok := strings.CutPrefix(ref, "#/components/schemas/")
		if !ok {
			return "", fmt.Errorf("line %d: unsupported $ref %q", n.Line, ref)
		}
		return g.nullable(n, name), nil
	}
	for _, kw := range []string{"allOf", "oneOf", "anyOf"} {
		if parts := get(n, kw); parts != nil {
			sep := " & "
			if kw != "allOf" {
				sep = " | "
			}
			var ts []string
			for _, p := range parts.Content {
				t, err := g.typ(p, indent)
				if err != nil {
					return "", err
				}
				if strings.Contains(t, " | ") && sep == " & " {
					t = "(" + t + ")"
				}
				ts = append(ts, t)
			}
			return g.nullable(n, strings.Join(ts, sep)), nil
		}
	}
	if c := get(n, "const"); c != nil {
		return literal(c), nil
	}
	if e := get(n, "enum"); e != nil {
		var ts []string
		for _, v := range e.Content {
			ts = append(ts, literal(v))
		}
		return g.nullable(n, strings.Join(ts, " | ")), nil
	}

	types := []string{}
	if t := get(n, "type"); t != nil {
		if t.Kind == yaml.SequenceNode {
			for _, c := range t.Content {
				types = append(types, c.Value)
			}
		} else {
			types = append(types, t.Value)
		}
	} else if get(n, "properties") != nil {
		types = append(types, "object")
	}
	if len(types) == 0 {
		return g.nullable(n, "unknown"), nil
	}
	var ts []string
	for _, t := range types {
		switch t {
		case "string":
			ts = append(ts, "string")
		case "integer", "number":
			ts = append(ts, "number")
		case "boolean":
			ts = append(ts, "boolean")
		case "null":
			ts = append(ts, "null")
		case "array":
			it, err := g.typ(get(n, "items"), indent)
			if err != nil {
				return "", err
			}
			if strings.ContainsAny(it, " |&") && !strings.HasPrefix(it, "{") {
				it = "(" + it + ")"
			}
			ts = append(ts, it+"[]")
		case "object":
			ot, err := g.object(n, indent)
			if err != nil {
				return "", err
			}
			ts = append(ts, ot)
		default:
			return "", fmt.Errorf("line %d: unsupported type %q", n.Line, t)
		}
	}
	return g.nullable(n, strings.Join(ts, " | ")), nil
}

func (g gen) object(n *yaml.Node, indent string) (string, error) {
	props := get(n, "properties")
	extra := get(n, "additionalProperties")
	if props == nil || len(props.Content) == 0 {
		if extra == nil {
			return "Record<string, unknown>", nil
		}
		v, err := g.typ(extra, indent)
		if err != nil {
			return "", err
		}
		return "Record<string, " + v + ">", nil
	}
	required := map[string]bool{}
	if req := get(n, "required"); req != nil {
		for _, r := range req.Content {
			required[r.Value] = true
		}
	}
	inner := indent + "  "
	var b strings.Builder
	b.WriteString("{\n")
	for i := 0; i+1 < len(props.Content); i += 2 {
		name, schema := props.Content[i].Value, props.Content[i+1]
		writeDoc(&b, inner, str(get(schema, "description")))
		t, err := g.typ(schema, inner)
		if err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
		opt := ""
		if (g.input && !required[name]) || (!g.input && str(get(schema, "x-optional")) == "true") {
			opt = "?"
		}
		key := name
		if !ident.MatchString(name) {
			key = quote(name)
		}
		fmt.Fprintf(&b, "%s%s%s: %s\n", inner, key, opt, t)
	}
	if extra != nil {
		v, err := g.typ(extra, inner)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%s[key: string]: %s\n", inner, v)
	}
	b.WriteString(indent + "}")
	return b.String(), nil
}

// nullable adds null for OpenAPI 3.0 style "nullable: true".
func (g gen) nullable(n *yaml.Node, t string) string {
	if str(get(n, "nullable")) == "true" && !strings.HasSuffix(t, "| null") {
		return t + " | null"
	}
	return t
}

func literal(v *yaml.Node) string {
	switch v.Tag {
	case "!!int", "!!float", "!!bool":
		return v.Value
	case "!!null":
		return "null"
	}
	return quote(v.Value)
}

// quote writes a single-quoted string literal, the web code style.
func quote(s string) string {
	q := strconv.Quote(s)
	q = strings.ReplaceAll(q[1:len(q)-1], `\"`, `"`)
	return "'" + strings.ReplaceAll(q, "'", `\'`) + "'"
}

func writeDoc(b interface{ WriteString(string) (int, error) }, indent, doc string) {
	doc = strings.TrimSpace(doc)
	if doc == "" {
		return
	}
	doc = strings.ReplaceAll(doc, "*/", "*\\/")
	lines := strings.Split(doc, "\n")
	if len(lines) == 1 {
		b.WriteString(indent + "/** " + lines[0] + " */\n")
		return
	}
	b.WriteString(indent + "/**\n")
	for _, l := range lines {
		b.WriteString(strings.TrimRight(indent+" * "+l, " ") + "\n")
	}
	b.WriteString(indent + " */\n")
}

func get(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func str(n *yaml.Node) string {
	if n == nil || n.Kind != yaml.ScalarNode {
		return ""
	}
	return n.Value
}
