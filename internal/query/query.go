// Package query parses the ProWiki query language and translates it to SQL
// (spec 4.6). The UI, REST API, MCP server and AI tools share it.
//
// Examples:
//
//	type = story AND status != done
//	assignee = me() AND due < +7d ORDER BY priority DESC
//	label IN (gdpr, nis2) OR text ~ "data breach"
//	severity = Major AND parent IS EMPTY
//
// The SQL refers to the aliases of items.SelectSQL: i (items), s (spaces),
// t (item_types) and st (statuses). Permission filtering is not done here;
// callers add authz.SpaceFilter.
package query

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Error is a syntax or meaning error with the byte offset where it was found.
type Error struct {
	Pos int
	Msg string
}

func (e *Error) Error() string { return fmt.Sprintf("query: %s (at position %d)", e.Msg, e.Pos+1) }

// Env is what a query needs to know about its caller.
type Env struct {
	UserID    string    // for me()
	Now       time.Time // for today() and relative dates such as -7d
	ArgOffset int       // placeholders start at $ArgOffset+1
	// HiddenFields maps a custom field key to the item type ids where the
	// caller may not see it. Items of those types never match conditions
	// on the field and sort as if it were empty.
	HiddenFields map[string][]string
}

// Result is a compiled query.
type Result struct {
	Where   string // SQL condition; "TRUE" for an empty query
	OrderBy string // SQL order list without ORDER BY; empty if not given
	Args    []any
}

// Compile parses q and returns SQL.
func Compile(q string, env Env) (Result, error) {
	toks, err := lex(q)
	if err != nil {
		return Result{}, err
	}
	if env.Now.IsZero() {
		env.Now = time.Now()
	}
	p := &parser{toks: toks, env: env}
	res := Result{Where: "TRUE"}
	if !p.atKeyword("ORDER") && p.peek().kind != tEOF {
		res.Where, err = p.parseOr()
		if err != nil {
			return Result{}, err
		}
	}
	if p.atKeyword("ORDER") {
		p.next()
		if !p.atKeyword("BY") {
			return Result{}, p.errHere("expected BY after ORDER")
		}
		p.next()
		res.OrderBy, err = p.parseOrder()
		if err != nil {
			return Result{}, err
		}
	}
	if t := p.peek(); t.kind != tEOF {
		return Result{}, &Error{t.pos, fmt.Sprintf("unexpected %q", t.text)}
	}
	res.Args = p.args
	return res, nil
}

// ---- lexer ----

type tokKind int

const (
	tEOF tokKind = iota
	tWord
	tString
	tOp
	tLParen
	tRParen
	tComma
)

type token struct {
	kind tokKind
	text string
	pos  int
}

func isWordChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '_' || c == '.' || c == '-' || c == '+' || c == '@' || c == ':' || c >= 0x80
}

func lex(q string) ([]token, error) {
	var out []token
	for i := 0; i < len(q); {
		c := q[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '(':
			out = append(out, token{tLParen, "(", i})
			i++
		case c == ')':
			out = append(out, token{tRParen, ")", i})
			i++
		case c == ',':
			out = append(out, token{tComma, ",", i})
			i++
		case c == '"' || c == '\'':
			start := i
			var b strings.Builder
			i++
			for ; i < len(q) && q[i] != c; i++ {
				if q[i] == '\\' && i+1 < len(q) {
					i++
				}
				b.WriteByte(q[i])
			}
			if i >= len(q) {
				return nil, &Error{start, "unterminated string"}
			}
			i++
			out = append(out, token{tString, b.String(), start})
		case c == '!' || c == '=' || c == '<' || c == '>' || c == '~':
			start := i
			op := string(c)
			if i+1 < len(q) && (q[i+1] == '=' || (c == '!' && q[i+1] == '~')) {
				op += string(q[i+1])
			}
			if op == "!" {
				return nil, &Error{start, "expected != or !~"}
			}
			i += len(op)
			out = append(out, token{tOp, op, start})
		case isWordChar(c):
			start := i
			for i < len(q) && isWordChar(q[i]) {
				i++
			}
			out = append(out, token{tWord, q[start:i], start})
		default:
			return nil, &Error{i, fmt.Sprintf("unexpected character %q", c)}
		}
	}
	return append(out, token{tEOF, "end of query", len(q)}), nil
}

// ---- parser ----

type parser struct {
	toks []token
	i    int
	env  Env
	args []any
}

func (p *parser) peek() token { return p.toks[p.i] }
func (p *parser) next() token {
	t := p.toks[p.i]
	if t.kind != tEOF {
		p.i++
	}
	return t
}

func (p *parser) atKeyword(k string) bool {
	t := p.peek()
	return t.kind == tWord && strings.EqualFold(t.text, k)
}

func (p *parser) errHere(msg string) error {
	t := p.peek()
	return &Error{t.pos, msg + ", found " + strconv.Quote(t.text)}
}

// hiddenTypes returns an SQL condition matching items whose type hides the
// custom field f from the caller, or "" when no type hides it.
func (p *parser) hiddenTypes(f field) string {
	if f.kind != kCustom || len(p.env.HiddenFields[f.name]) == 0 {
		return ""
	}
	return "i.type_id = ANY(" + p.arg(p.env.HiddenFields[f.name]) + "::uuid[])"
}

func (p *parser) arg(v any) string {
	p.args = append(p.args, v)
	return "$" + strconv.Itoa(p.env.ArgOffset+len(p.args))
}

func (p *parser) parseOr() (string, error) {
	left, err := p.parseAnd()
	if err != nil {
		return "", err
	}
	for p.atKeyword("OR") {
		p.next()
		right, err := p.parseAnd()
		if err != nil {
			return "", err
		}
		left = "(" + left + " OR " + right + ")"
	}
	return left, nil
}

func (p *parser) parseAnd() (string, error) {
	left, err := p.parseNot()
	if err != nil {
		return "", err
	}
	for p.atKeyword("AND") {
		p.next()
		right, err := p.parseNot()
		if err != nil {
			return "", err
		}
		left = "(" + left + " AND " + right + ")"
	}
	return left, nil
}

func (p *parser) parseNot() (string, error) {
	if p.atKeyword("NOT") {
		p.next()
		inner, err := p.parseNot()
		if err != nil {
			return "", err
		}
		return "NOT coalesce(" + inner + ", false)", nil
	}
	if p.peek().kind == tLParen {
		p.next()
		inner, err := p.parseOr()
		if err != nil {
			return "", err
		}
		if p.peek().kind != tRParen {
			return "", p.errHere("expected )")
		}
		p.next()
		return inner, nil
	}
	return p.parseCondition()
}

type value struct {
	text string
	fn   string // lower-case function name for me(), today(), now()
	pos  int
}

func (p *parser) parseValue() (value, error) {
	t := p.peek()
	switch t.kind {
	case tString:
		p.next()
		return value{text: t.text, pos: t.pos}, nil
	case tWord:
		p.next()
		if p.peek().kind == tLParen && p.i+1 < len(p.toks) && p.toks[p.i+1].kind == tRParen {
			p.next()
			p.next()
			return value{fn: strings.ToLower(t.text), pos: t.pos}, nil
		}
		return value{text: t.text, pos: t.pos}, nil
	}
	return value{}, p.errHere("expected a value")
}

func (p *parser) parseCondition() (result string, resultErr error) {
	ft := p.peek()
	if ft.kind != tWord {
		return "", p.errHere("expected a field name")
	}
	p.next()
	f, err := lookupField(ft.text)
	if err != nil {
		return "", &Error{ft.pos, err.Error()}
	}
	if hidden := p.hiddenTypes(f); hidden != "" {
		defer func() {
			if resultErr == nil {
				result = "(NOT (" + hidden + ") AND (" + result + "))"
			}
		}()
	}

	switch {
	case p.atKeyword("IS"):
		p.next()
		negate := false
		if p.atKeyword("NOT") {
			p.next()
			negate = true
		}
		if !p.atKeyword("EMPTY") && !p.atKeyword("NULL") {
			return "", p.errHere("expected EMPTY")
		}
		p.next()
		cond := f.empty(p)
		if negate {
			return "NOT (" + cond + ")", nil
		}
		return cond, nil
	case p.atKeyword("IN"), p.atKeyword("NOT"):
		negate := p.atKeyword("NOT")
		p.next()
		if negate {
			if !p.atKeyword("IN") {
				return "", p.errHere("expected IN after NOT")
			}
			p.next()
		}
		if p.peek().kind != tLParen {
			return "", p.errHere("expected ( after IN")
		}
		p.next()
		var parts []string
		for {
			v, err := p.parseValue()
			if err != nil {
				return "", err
			}
			c, err := f.compare(p, "=", v)
			if err != nil {
				return "", err
			}
			parts = append(parts, c)
			if p.peek().kind == tComma {
				p.next()
				continue
			}
			if p.peek().kind != tRParen {
				return "", p.errHere("expected , or )")
			}
			p.next()
			break
		}
		cond := "(" + strings.Join(parts, " OR ") + ")"
		if negate {
			return "NOT coalesce(" + cond + ", false)", nil
		}
		return cond, nil
	}

	opTok := p.peek()
	if opTok.kind != tOp {
		return "", p.errHere("expected an operator (=, !=, <, >, <=, >=, ~, !~, IN, IS)")
	}
	p.next()
	v, err := p.parseValue()
	if err != nil {
		return "", err
	}
	op := opTok.text
	switch op {
	case "!=":
		c, err := f.compare(p, "=", v)
		return "NOT coalesce(" + c + ", false)", err
	case "!~":
		c, err := f.compare(p, "~", v)
		return "NOT coalesce(" + c + ", false)", err
	}
	return f.compare(p, op, v)
}

func (p *parser) parseOrder() (string, error) {
	var parts []string
	for {
		t := p.peek()
		if t.kind != tWord {
			return "", p.errHere("expected a field to order by")
		}
		p.next()
		f, err := lookupField(t.text)
		if err != nil {
			return "", &Error{t.pos, err.Error()}
		}
		cols := f.order(p)
		if cols == nil {
			return "", &Error{t.pos, "cannot order by " + t.text}
		}
		if hidden := p.hiddenTypes(f); hidden != "" {
			for i, c := range cols {
				cols[i] = "CASE WHEN " + hidden + " THEN NULL ELSE " + c + " END"
			}
		}
		dir := "ASC"
		if p.atKeyword("ASC") || p.atKeyword("DESC") {
			dir = strings.ToUpper(p.next().text)
		}
		for _, c := range cols {
			parts = append(parts, c+" "+dir+" NULLS LAST")
		}
		if p.peek().kind != tComma {
			break
		}
		p.next()
	}
	return strings.Join(parts, ", "), nil
}

// ---- fields ----

type kind int

const (
	kText kind = iota
	kSpace
	kKey
	kType
	kStatus
	kCategory
	kUser
	kPriority
	kLabels
	kDate
	kTime
	kNumber
	kParent
	kCustom
)

type field struct {
	name string
	kind kind
	col  string // column or SQL expression
}

var builtin = map[string]field{
	"key":            {"key", kKey, ""},
	"space":          {"space", kSpace, "s.key"},
	"type":           {"type", kType, ""},
	"status":         {"status", kStatus, "st.name"},
	"category":       {"category", kCategory, "st.category"},
	"statuscategory": {"category", kCategory, "st.category"},
	"assignee":       {"assignee", kUser, "i.assignee_id"},
	"reporter":       {"reporter", kUser, "i.reporter_id"},
	"priority":       {"priority", kPriority, "i.priority"},
	"label":          {"label", kLabels, "i.labels"},
	"labels":         {"label", kLabels, "i.labels"},
	"title":          {"title", kText, "i.title"},
	"summary":        {"title", kText, "i.title"},
	"text":           {"text", kText, "(i.title || ' ' || i.description_text)"},
	"description":    {"description", kText, "i.description_text"},
	"start":          {"start", kDate, "i.start_date"},
	"startdate":      {"start", kDate, "i.start_date"},
	"due":            {"due", kDate, "i.due_date"},
	"duedate":        {"due", kDate, "i.due_date"},
	"created":        {"created", kTime, "i.created_at"},
	"updated":        {"updated", kTime, "i.updated_at"},
	"resolved":       {"resolved", kTime, "i.resolved_at"},
	"estimate":       {"estimate", kNumber, "i.estimate"},
	"rank":           {"rank", kNumber, "i.rank"},
	"score":          {"score", kNumber, "i.score"},
	"parent":         {"parent", kParent, "i.parent_id"},
}

var customKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

func lookupField(name string) (field, error) {
	lower := strings.ToLower(name)
	if f, ok := builtin[lower]; ok {
		return f, nil
	}
	key := strings.TrimPrefix(lower, "cf.")
	if !customKey.MatchString(key) {
		return field{}, fmt.Errorf("unknown field %q", name)
	}
	return field{name: key, kind: kCustom}, nil
}

var priorities = []string{"lowest", "low", "medium", "high", "highest"}

const priorityArray = "ARRAY['lowest','low','medium','high','highest']"

func (f field) empty(p *parser) string {
	switch f.kind {
	case kLabels:
		return "cardinality(i.labels) = 0"
	case kCustom:
		return "i.fields -> " + p.arg(f.name) + "::text IS NULL"
	case kText:
		return "coalesce(" + f.col + ", '') = ''"
	case kKey, kSpace, kType, kStatus, kCategory, kPriority:
		return "FALSE"
	}
	return f.col + " IS NULL"
}

func (f field) order(p *parser) []string {
	switch f.kind {
	case kKey:
		return []string{"s.key", "i.number"}
	case kType:
		return []string{"t.level", "t.position"}
	case kStatus, kCategory:
		return []string{"CASE st.category WHEN 'todo' THEN 0 WHEN 'in_progress' THEN 1 ELSE 2 END", "st.position"}
	case kPriority:
		return []string{"array_position(" + priorityArray + ", i.priority)"}
	case kUser:
		alias := "a"
		if f.name == "reporter" {
			alias = "r"
		}
		return []string{"lower(" + alias + ".display_name)"}
	case kLabels, kParent:
		return nil
	case kCustom:
		return []string{"i.fields ->> " + p.arg(f.name) + "::text"}
	case kText:
		return []string{"lower(" + f.col + ")"}
	}
	return []string{f.col}
}

func likePattern(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}

func normCategory(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch strings.NewReplacer(" ", "", "_", "", "-", "").Replace(s) {
	case "todo":
		return "todo"
	case "inprogress":
		return "in_progress"
	case "done":
		return "done"
	}
	return s
}

func (f field) compare(p *parser, op string, v value) (string, error) {
	bad := func(msg string) error { return &Error{v.pos, msg} }
	onlyEq := func() error {
		if op != "=" {
			return bad(fmt.Sprintf("%s supports =, !=, IN and IS EMPTY", f.name))
		}
		return nil
	}
	if v.fn != "" && f.kind != kUser && f.kind != kDate && f.kind != kTime && f.kind != kCustom {
		return "", bad(v.fn + "() cannot be used with " + f.name)
	}
	switch f.kind {
	case kKey:
		if err := onlyEq(); err != nil {
			return "", err
		}
		space, num, ok := splitKey(v.text)
		if !ok {
			return "", bad("item keys look like ABC-123")
		}
		return "(s.key = " + p.arg(space) + " AND i.number = " + p.arg(num) + ")", nil
	case kSpace:
		if err := onlyEq(); err != nil {
			return "", err
		}
		return "s.key = " + p.arg(strings.ToUpper(v.text)), nil
	case kType:
		if err := onlyEq(); err != nil {
			return "", err
		}
		a := p.arg(strings.ToLower(v.text))
		return "(t.key = " + a + " OR lower(t.name) = " + a + ")", nil
	case kStatus:
		if err := onlyEq(); err != nil {
			return "", err
		}
		return "lower(st.name) = " + p.arg(strings.ToLower(v.text)), nil
	case kCategory:
		if err := onlyEq(); err != nil {
			return "", err
		}
		return "st.category = " + p.arg(normCategory(v.text)), nil
	case kUser:
		if err := onlyEq(); err != nil {
			return "", err
		}
		if v.fn != "" {
			if v.fn != "me" && v.fn != "currentuser" {
				return "", bad("unknown function " + v.fn + "()")
			}
			return f.col + " = " + p.arg(p.env.UserID) + "::uuid", nil
		}
		a := p.arg(strings.ToLower(v.text))
		return f.col + " IN (SELECT u.id FROM users u WHERE lower(u.email) = " + a + " OR lower(u.display_name) = " + a + ")", nil
	case kPriority:
		pv := strings.ToLower(v.text)
		if !contains(priorities, pv) {
			return "", bad("priority is one of " + strings.Join(priorities, ", "))
		}
		if op == "~" {
			return "", bad("priority does not support ~")
		}
		return "array_position(" + priorityArray + ", i.priority) " + op + " array_position(" + priorityArray + ", " + p.arg(pv) + "::text)", nil
	case kLabels:
		if op == "~" {
			return "EXISTS (SELECT 1 FROM unnest(i.labels) l WHERE l ILIKE " + p.arg(likePattern(strings.ToLower(v.text))) + ")", nil
		}
		if err := onlyEq(); err != nil {
			return "", err
		}
		return p.arg(strings.ToLower(v.text)) + " = ANY(i.labels)", nil
	case kText:
		switch op {
		case "~":
			return f.col + " ILIKE " + p.arg(likePattern(v.text)), nil
		case "=":
			return "lower(" + f.col + ") = " + p.arg(strings.ToLower(v.text)), nil
		}
		return "", bad(f.name + " supports ~, !~, = and !=")
	case kDate, kTime:
		d, err := p.date(v)
		if err != nil {
			return "", err
		}
		if op == "~" {
			return "", bad(f.name + " does not support ~")
		}
		col := f.col
		if f.kind == kTime {
			col = "(" + f.col + ")::date"
		}
		return col + " " + op + " " + p.arg(d) + "::date", nil
	case kNumber:
		n, err := strconv.ParseFloat(v.text, 64)
		if err != nil {
			return "", bad(f.name + " needs a number")
		}
		if op == "~" {
			return "", bad(f.name + " does not support ~")
		}
		return f.col + " " + op + " " + p.arg(n), nil
	case kParent:
		if err := onlyEq(); err != nil {
			return "", err
		}
		space, num, ok := splitKey(v.text)
		if !ok {
			return "", bad("parent needs an item key like ABC-123")
		}
		return "i.parent_id IN (SELECT pi.id FROM items pi JOIN spaces pss ON pss.id = pi.space_id WHERE pss.key = " +
			p.arg(space) + " AND pi.number = " + p.arg(num) + ")", nil
	case kCustom:
		key := p.arg(f.name) + "::text"
		if v.fn != "" {
			if v.fn == "me" || v.fn == "currentuser" {
				if op != "=" {
					return "", bad("me() supports = and !=")
				}
				return "i.fields ->> " + key + " = " + p.arg(p.env.UserID), nil
			}
			d, err := p.date(v)
			if err != nil {
				return "", err
			}
			return "i.fields ->> " + key + " " + op + " " + p.arg(d), nil
		}
		switch op {
		case "=":
			a := p.arg(strings.ToLower(v.text))
			return "(lower(i.fields ->> " + key + ") = " + a +
				" OR EXISTS (SELECT 1 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(i.fields -> " + key +
				") = 'array' THEN i.fields -> " + key + " END) e WHERE lower(e) = " + a + "))", nil
		case "~":
			return "(i.fields ->> " + key + ") ILIKE " + p.arg(likePattern(v.text)), nil
		}
		if n, err := strconv.ParseFloat(v.text, 64); err == nil {
			return "(CASE WHEN jsonb_typeof(i.fields -> " + key + ") = 'number' THEN (i.fields ->> " + key + ")::float8 END) " +
				op + " " + p.arg(n), nil
		}
		if d, err := p.date(v); err == nil {
			return "i.fields ->> " + key + " " + op + " " + p.arg(d), nil
		}
		return "", bad("< and > need a number or a date")
	}
	return "", bad("unsupported field")
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

var keyRe = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]{1,9})-([0-9]{1,18})$`)

func splitKey(s string) (string, int64, bool) {
	m := keyRe.FindStringSubmatch(s)
	if m == nil {
		return "", 0, false
	}
	n, err := strconv.ParseInt(m[2], 10, 64)
	return strings.ToUpper(m[1]), n, err == nil
}

var relRe = regexp.MustCompile(`^([+-]?)([0-9]{1,4})([dwmy])$`)

// date turns a value into YYYY-MM-DD: an ISO date, today()/now(), or a
// relative offset such as -7d, +2w, 3m or -1y from today.
func (p *parser) date(v value) (string, error) {
	today := p.env.Now
	switch v.fn {
	case "":
	case "today", "now":
		return today.Format(time.DateOnly), nil
	default:
		return "", &Error{v.pos, "unknown function " + v.fn + "()"}
	}
	s := strings.ToLower(v.text)
	if s == "today" {
		return today.Format(time.DateOnly), nil
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t.Format(time.DateOnly), nil
	}
	if m := relRe.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[2])
		if m[1] == "-" {
			n = -n
		}
		var t time.Time
		switch m[3] {
		case "d":
			t = today.AddDate(0, 0, n)
		case "w":
			t = today.AddDate(0, 0, 7*n)
		case "m":
			t = today.AddDate(0, n, 0)
		case "y":
			t = today.AddDate(n, 0, 0)
		}
		return t.Format(time.DateOnly), nil
	}
	return "", &Error{v.pos, "dates look like 2026-12-31, today(), -7d or +2w"}
}
