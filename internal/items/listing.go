package items

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/query"
)

// Item lists and statistics: the items a caller may see that match a
// query in the query language (package query), listed or grouped. The
// REST API, item lists, the timeline, charts in pages and the AI tools all
// use these, so a list or a chart never shows what the caller cannot see.

// Query selects items for List and Stats.
type Query struct {
	// Text is the query in the query language; empty matches everything.
	Text string
	// SpaceID limits the query to one space; empty is every active space
	// the caller can see. Check the caller may view the space first.
	SpaceID string
	// Extra is an SQL condition on i (items) that takes no arguments.
	Extra string
	// Limit caps List; at most MaxLimit, DefaultLimit when zero.
	Limit int
}

const (
	DefaultLimit = 200
	MaxLimit     = 1000
)

// scope compiles q with the visibility filter: where selects exactly the
// items the caller may see that match. A query that does not parse is a
// *query.Error.
func (c *Caller) scope(ctx context.Context, db identity.DB, q Query) (where string, args []any, orderBy string, hidden map[string][]string, err error) {
	where, args = c.Visible(Scope{SpaceID: q.SpaceID})
	if q.Extra != "" {
		where += " AND (" + q.Extra + ")"
	}
	if hidden, err = c.HiddenByField(ctx, db); err != nil {
		return
	}
	cq, err := query.Compile(q.Text, query.Env{UserID: c.p.User.ID, Now: time.Now(), ArgOffset: len(args), HiddenFields: hidden})
	if err != nil {
		return
	}
	return where + " AND (" + cq.Where + ")", append(args, cq.Args...), cq.OrderBy, hidden, nil
}

// List returns the items matching q that the caller may see, with
// restricted fields left out, and whether more matched than the limit.
func (c *Caller) List(ctx context.Context, db identity.DB, q Query) ([]Item, bool, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)
	where, args, order, _, err := c.scope(ctx, db, q)
	if err != nil {
		return nil, false, err
	}
	if order == "" {
		order = "i.updated_at DESC"
	}
	rows, err := db.Query(ctx, SelectSQL(false)+" WHERE "+where+" ORDER BY "+order+", i.id LIMIT "+strconv.Itoa(limit+1), args...)
	if err != nil {
		return nil, false, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Item, error) { return ScanItem(r) })
	if err != nil {
		return nil, false, err
	}
	truncated := len(list) > limit
	if truncated {
		list = list[:limit]
	}
	if list == nil {
		list = []Item{}
	}
	return list, truncated, c.Redact(ctx, db, list)
}

// Statistics for charts in pages: the items matching a query, counted (or
// their estimates summed) per value of one or two dimensions, computed in
// the database over every matching item.

// maxStatGroups bounds the rows one stats request returns.
const maxStatGroups = 500

// statDim is a dimension items can be grouped by. key and label are SQL
// expressions; sort orders the groups; join is an extra FROM clause.
type statDim struct {
	key, label, color, sort, join string
	nullLabel                     string
}

var (
	fieldDimPattern = regexp.MustCompile(`^field:([a-z][a-z0-9_]{0,39})$`)
	dateDimPattern  = regexp.MustCompile(`^(created|updated|resolved|start|due):(day|week|month|quarter|year)$`)
	dateColumns     = map[string]string{"created": "i.created_at", "updated": "i.updated_at", "resolved": "i.resolved_at", "start": "i.start_date", "due": "i.due_date"}
)

// statDimension returns the SQL for a dimension name. alias keeps the joins
// of the two dimensions of one request apart. hiddenTypes lists, per custom
// field key, the item types where the caller may not see the field.
func statDimension(name, alias string, hiddenTypes map[string][]string, args *[]any) (statDim, error) {
	switch name {
	case "status":
		return statDim{key: "st.name", label: "st.name", color: "''",
			sort: "min(CASE st.category WHEN 'todo' THEN 0 WHEN 'in_progress' THEN 1 ELSE 2 END), min(st.position)"}, nil
	case "category":
		return statDim{key: "st.category", label: "st.category", color: "''",
			sort: "min(CASE st.category WHEN 'todo' THEN 0 WHEN 'in_progress' THEN 1 ELSE 2 END)"}, nil
	case "type":
		return statDim{key: "t.name", label: "t.name", color: "min(t.color)", sort: "min(t.level), min(t.position), t.name"}, nil
	case "priority":
		return statDim{key: "i.priority", label: "i.priority", color: "''",
			sort: "min(CASE i.priority WHEN 'highest' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 WHEN 'low' THEN 3 ELSE 4 END)"}, nil
	case "assignee":
		return statDim{key: "COALESCE(a.id::text, '')", label: "min(a.display_name)", color: "''", sort: "min(a.display_name) NULLS LAST", nullLabel: "Unassigned"}, nil
	case "reporter":
		return statDim{key: "COALESCE(r.id::text, '')", label: "min(r.display_name)", color: "''", sort: "min(r.display_name) NULLS LAST", nullLabel: "No reporter"}, nil
	case "space":
		return statDim{key: "s.key", label: "min(s.name)", color: "''", sort: "s.key"}, nil
	case "parent":
		return statDim{key: "COALESCE(ps.key || '-' || p.number, '')", label: "min(p.title)", color: "''", sort: "min(p.title) NULLS LAST", nullLabel: "No parent"}, nil
	case "label":
		l := alias + "l"
		return statDim{key: "COALESCE(" + l + ".v, '')", label: "min(" + l + ".v)", color: "''", sort: "min(" + l + ".v) NULLS LAST", nullLabel: "No label",
			join: fmt.Sprintf(" LEFT JOIN LATERAL unnest(CASE WHEN cardinality(i.labels) = 0 THEN ARRAY[NULL::text] ELSE i.labels END) AS %s(v) ON true", l)}, nil
	}
	if m := dateDimPattern.FindStringSubmatch(name); m != nil {
		col := dateColumns[m[1]]
		k := fmt.Sprintf("to_char(date_trunc('%s', %s), 'YYYY-MM-DD')", m[2], col)
		return statDim{key: "COALESCE(" + k + ", '')", label: "min(" + k + ")", color: "''", sort: "min(" + col + ") NULLS LAST", nullLabel: "None"}, nil
	}
	if m := fieldDimPattern.FindStringSubmatch(name); m != nil {
		f, u := alias+"f", alias+"u"
		*args = append(*args, m[1])
		val := fmt.Sprintf("i.fields->$%d::text", len(*args))
		if types := hiddenTypes[m[1]]; len(types) > 0 {
			*args = append(*args, types)
			val = fmt.Sprintf("CASE WHEN i.type_id = ANY($%d::uuid[]) THEN NULL ELSE %s END", len(*args), val)
		}
		// Multi-select values count once per chosen option; user fields
		// show the user's name.
		join := fmt.Sprintf(` LEFT JOIN LATERAL (SELECT NULLIF(e #>> '{}', '') AS v FROM jsonb_array_elements(
			CASE WHEN jsonb_typeof(%[1]s) = 'array' AND jsonb_array_length(%[1]s) > 0 THEN %[1]s ELSE jsonb_build_array(%[1]s) END) e) %[2]s ON true
			LEFT JOIN users %[3]s ON %[3]s.id::text = %[2]s.v`, val, f, u)
		return statDim{key: "COALESCE(" + f + ".v, '')", label: "COALESCE(min(" + u + ".display_name), min(" + f + ".v))", color: "''",
			sort: "min(" + f + ".v) NULLS LAST", nullLabel: "None", join: join}, nil
	}
	return statDim{}, fmt.Errorf("unknown dimension %q", name)
}

// StatRow is one group of an item statistics result.
type StatRow struct {
	Key        string  `json:"key"`
	Label      string  `json:"label"`
	Color      string  `json:"color,omitempty"`
	SplitKey   *string `json:"splitKey,omitempty"`
	SplitLabel *string `json:"splitLabel,omitempty"`
	SplitColor *string `json:"splitColor,omitempty"`
	Count      int64   `json:"count"`
	Value      float64 `json:"value"`
}

// StatsRequest groups items: By and Split are dimensions (status,
// category, type, priority, assignee, reporter, space, parent, label,
// <date>:<unit>, field:<key>); Measure is count (default), estimate or
// field:<key>.
type StatsRequest struct {
	By, Split, Measure string
}

// Stats is the total and the groups of a statistics request.
type Stats struct {
	Total struct {
		Count int64   `json:"count"`
		Value float64 `json:"value"`
	} `json:"total"`
	Rows      []StatRow `json:"rows"`
	Truncated bool      `json:"truncated"`
}

func invalidStats(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{identity.ErrInvalid}, a...)...)
}

// Stats groups the items matching q that the caller may see. Values of
// fields hidden from the caller count as nothing.
func (c *Caller) Stats(ctx context.Context, db identity.DB, q Query, req StatsRequest) (Stats, error) {
	out := Stats{Rows: []StatRow{}}
	measure := req.Measure
	if measure == "" {
		measure = "count"
	}
	fieldMeasure := fieldDimPattern.FindStringSubmatch(measure)
	if measure != "count" && measure != "estimate" && fieldMeasure == nil {
		return out, invalidStats("measure must be count, estimate or field:<key>")
	}
	where, args, _, hiddenTypes, err := c.scope(ctx, db, q)
	if err != nil {
		return out, err
	}
	sum := "COALESCE(sum(i.estimate), 0)::float8"
	if fieldMeasure != nil {
		// A numeric custom field such as story points; other values and
		// fields hidden from the caller count as nothing.
		args = append(args, fieldMeasure[1])
		v := fmt.Sprintf("i.fields->$%d::text", len(args))
		num := fmt.Sprintf("CASE WHEN jsonb_typeof(%[1]s) = 'number' THEN (%[1]s)::float8 END", v)
		if types := hiddenTypes[fieldMeasure[1]]; len(types) > 0 {
			args = append(args, types)
			num = fmt.Sprintf("CASE WHEN i.type_id = ANY($%d::uuid[]) THEN NULL ELSE %s END", len(args), num)
		}
		sum = "COALESCE(sum(" + num + "), 0)::float8"
	}
	from := SelectSQL(false)
	from = from[strings.Index(from, "FROM "):]
	if err := db.QueryRow(ctx, "SELECT count(*), "+sum+" "+from+" WHERE "+where, args...).Scan(&out.Total.Count, &out.Total.Value); err != nil {
		return out, err
	}
	if measure == "count" {
		out.Total.Value = float64(out.Total.Count)
	}
	if req.By == "" {
		return out, nil
	}
	d1, err := statDimension(req.By, "d1", hiddenTypes, &args)
	if err != nil {
		return out, invalidStats("%s", err.Error())
	}
	cols := []string{d1.key, d1.label, d1.color, "NULL::text", "NULL::text", "NULL::text"}
	group, order, joins := d1.key, d1.sort, d1.join
	var d2 statDim
	if req.Split != "" {
		if req.Split == req.By {
			return out, invalidStats("split must differ from by")
		}
		if d2, err = statDimension(req.Split, "d2", hiddenTypes, &args); err != nil {
			return out, invalidStats("%s", err.Error())
		}
		cols[3], cols[4], cols[5] = d2.key, d2.label, d2.color
		group += ", " + d2.key
		order += ", " + d2.sort
		joins += d2.join
	}
	// Labels and lateral joins can count an item more than once (one per
	// label); count distinct items so the numbers stay honest.
	value := "count(DISTINCT i.id)::float8"
	if measure != "count" {
		value = sum
	}
	sql := fmt.Sprintf("SELECT %s, count(DISTINCT i.id), %s %s%s WHERE %s GROUP BY %s ORDER BY %s LIMIT %d",
		strings.Join(cols, ", "), value, from, joins, where, group, order, maxStatGroups+1)
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return out, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (StatRow, error) {
		var s StatRow
		var label, color *string
		err := row.Scan(&s.Key, &label, &color, &s.SplitKey, &s.SplitLabel, &s.SplitColor, &s.Count, &s.Value)
		s.Label = orDefault(label, d1.nullLabel)
		s.Color = orDefault(color, "")
		if s.SplitKey != nil && s.SplitLabel == nil {
			l := d2.nullLabel
			s.SplitLabel = &l
		}
		if s.SplitColor != nil && *s.SplitColor == "" {
			s.SplitColor = nil
		}
		return s, err
	})
	if err != nil {
		return out, err
	}
	if len(list) > maxStatGroups {
		list = list[:maxStatGroups]
		out.Truncated = true
	}
	if list != nil {
		out.Rows = list
	}
	return out, nil
}

// IsQueryError reports whether err is a query that does not parse.
func IsQueryError(err error) bool {
	var qe *query.Error
	return errors.As(err, &qe)
}

func orDefault(s *string, def string) string {
	if s == nil || *s == "" {
		return def
	}
	return *s
}
