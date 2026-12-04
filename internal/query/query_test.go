package query

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var env = Env{UserID: "u1", Now: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC), ArgOffset: 2}

func TestCompile(t *testing.T) {
	cases := []struct {
		q, where, order string
		args            []any
	}{
		{"", "TRUE", "", nil},
		{"type = story", "(t.key = $3 OR lower(t.name) = $3)", "", []any{"story"}},
		{"status != Done", "NOT coalesce(lower(st.name) = $3, false)", "", []any{"done"}},
		{"assignee = me()", "i.assignee_id = $3::uuid", "", []any{"u1"}},
		{"due < +7d", "i.due_date < $3::date", "", []any{"2026-12-11"}},
		{"created >= -1m", "(i.created_at)::date >= $3::date", "", []any{"2026-11-04"}},
		{"label IN (gdpr, NIS2)", "($3 = ANY(i.labels) OR $4 = ANY(i.labels))", "", []any{"gdpr", "nis2"}},
		{"category = \"in progress\"", "st.category = $3", "", []any{"in_progress"}},
		{"key = isms-12", "(s.key = $3 AND i.number = $4)", "", []any{"ISMS", int64(12)}},
		{"parent IS EMPTY", "i.parent_id IS NULL", "", nil},
		{"text ~ \"50%\"", "(i.title || ' ' || i.description_text) ILIKE $3", "", []any{`%50\%%`}},
		{"priority >= high", "array_position(ARRAY['lowest','low','medium','high','highest'], i.priority) >= array_position(ARRAY['lowest','low','medium','high','highest'], $3::text)", "", []any{"high"}},
		{"a = 1 AND (b = 2 OR NOT c IS EMPTY)", "", "", nil},
		{"ORDER BY priority DESC, key", "TRUE",
			"array_position(ARRAY['lowest','low','medium','high','highest'], i.priority) DESC NULLS LAST, s.key ASC NULLS LAST, i.number ASC NULLS LAST", nil},
	}
	for _, c := range cases {
		res, err := Compile(c.q, env)
		if err != nil {
			t.Errorf("%q: %v", c.q, err)
			continue
		}
		if c.where != "" && res.Where != c.where {
			t.Errorf("%q: where\n got %s\nwant %s", c.q, res.Where, c.where)
		}
		if res.OrderBy != c.order {
			t.Errorf("%q: order\n got %s\nwant %s", c.q, res.OrderBy, c.order)
		}
		if c.args != nil && !equalArgs(res.Args, c.args) {
			t.Errorf("%q: args %v, want %v", c.q, res.Args, c.args)
		}
	}
}

func TestCompileCustomAndBooleans(t *testing.T) {
	res, err := Compile("severity = Major AND (cf.score > 3 OR cf.review < 2027-01-01)", env)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"i.fields ->> $3::text", "::float8 END) > $6", "i.fields ->> $7::text < $8", " AND ", " OR "} {
		if !strings.Contains(res.Where, want) {
			t.Errorf("missing %q in %s", want, res.Where)
		}
	}
	if len(res.Args) != 6 {
		t.Errorf("args: %v", res.Args)
	}
}

func TestCompileErrors(t *testing.T) {
	for _, q := range []string{
		"type =",
		"type story",
		"(type = story",
		"status ~ done",
		"priority = urgent",
		"due < tomorrow",
		"key = nope",
		"\"open",
		"title = x ORDER title",
		"Bad-Field! = 1",
		"type = me()",
		"ORDER BY label",
	} {
		_, err := Compile(q, env)
		var qe *Error
		if !errors.As(err, &qe) {
			t.Errorf("%q: want query error, got %v", q, err)
		}
	}
}

func equalArgs(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
