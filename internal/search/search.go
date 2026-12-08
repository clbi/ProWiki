// Package search is full-text search over pages, items and comments, filtered
// by the caller's permissions (spec 9, backlog P-14). It uses PostgreSQL full
// text search with the language-neutral 'simple' configuration, because
// content is written in more than one language.
package search

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
)

// Kinds of results.
const (
	KindPage    = "page"
	KindItem    = "item"
	KindComment = "comment"
)

// MaxTextLength is the longest search text accepted from people and tools.
const MaxTextLength = 200

// CheckText refuses search text that is too long. The message is safe to
// show.
func CheckText(text string) error {
	if len(text) > MaxTextLength {
		return errors.New("search text is too long")
	}
	return nil
}

// ParseKind checks one requested kind; empty means all kinds. The error
// message is safe to show.
func ParseKind(k string) (string, error) {
	switch k = strings.TrimSpace(k); k {
	case "", KindPage, KindItem, KindComment:
		return k, nil
	}
	return "", errors.New("kind must be page, item or comment")
}

// Snippet highlight markers (ASCII STX and ETX). Clients split the snippet
// on them and render the parts between as highlighted text.
const (
	MarkStart = "\x02"
	MarkEnd   = "\x03"
)

// Query is a search request.
type Query struct {
	Text     string
	Kinds    []string // empty means all
	SpaceKey string   // empty means all visible spaces
	// Label limits results to pages and items with this label. With a
	// label, Text may be empty; comments are left out.
	Label string
	Limit int
	// Any matches results with any of the words instead of all of them,
	// ranked by how well they match. It is for finding related content,
	// such as FAQ articles for a support ticket.
	Any bool
}

// Result is one hit.
type Result struct {
	Kind      string    `json:"kind"`
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Snippet   string    `json:"snippet"`
	SpaceKey  string    `json:"spaceKey"`
	SpaceName string    `json:"spaceName"`
	UpdatedAt time.Time `json:"updatedAt"`
	Rank      float64   `json:"rank"`
	// Pages (and comments on pages).
	PageID string `json:"pageId,omitempty"`
	// Items (and comments on items).
	ItemKey        string `json:"itemKey,omitempty"`
	TypeName       string `json:"typeName,omitempty"`
	TypeColor      string `json:"typeColor,omitempty"`
	StatusName     string `json:"statusName,omitempty"`
	StatusCategory string `json:"statusCategory,omitempty"`
	// Pages and items.
	Labels []string `json:"labels,omitempty"`
	// Comments.
	Author string `json:"author,omitempty"`
}

var (
	wordPattern = regexp.MustCompile(`[\p{L}\p{N}]+`)
	keyPattern  = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]{1,9})-([0-9]{1,18})$`)
)

// TSQuery turns user input into a prefix query: every word must match the
// start of a word in the text ("pay swi" finds "Pay with Swish"). It
// returns "" when the input has no words.
func TSQuery(text string) string {
	return tsQuery(text, " & ")
}

func tsQuery(text, op string) string {
	words := wordPattern.FindAllString(strings.ToLower(text), 8)
	for i, w := range words {
		words[i] = w + ":*"
	}
	return strings.Join(words, op)
}

const headlineOpts = `'StartSel=' || chr(2) || ', StopSel=' || chr(3) || ', MaxWords=30, MinWords=12, MaxFragments=2, FragmentDelimiter=" … "'`

// Search runs the query for the principal. Results are ordered by
// relevance; title matches rank above body matches, and an exact item key
// (PROD-12) comes first. A label-only search lists the most recently
// updated pages and items with the label.
func Search(ctx context.Context, db identity.DB, p auth.Principal, q Query) ([]Result, error) {
	tsq := TSQuery(q.Text)
	if q.Any {
		tsq = tsQuery(q.Text, " | ")
	}
	q.Label = strings.ToLower(strings.TrimSpace(q.Label))
	if tsq == "" && q.Label == "" {
		return []Result{}, nil
	}
	if q.Limit <= 0 || q.Limit > 100 {
		q.Limit = 20
	}
	want := func(k string) bool { return len(q.Kinds) == 0 || slices.Contains(q.Kinds, k) }
	var out []Result
	if want(KindItem) {
		r, err := searchItems(ctx, db, p, tsq, strings.TrimSpace(q.Text), q)
		if err != nil {
			return nil, err
		}
		out = append(out, r...)
	}
	if want(KindPage) {
		r, err := searchPages(ctx, db, p, tsq, q)
		if err != nil {
			return nil, err
		}
		out = append(out, r...)
	}
	if want(KindComment) && q.Label == "" {
		r, err := searchComments(ctx, db, p, tsq, q)
		if err != nil {
			return nil, err
		}
		out = append(out, r...)
	}
	slices.SortStableFunc(out, func(a, b Result) int {
		if a.Rank != b.Rank {
			if a.Rank > b.Rank {
				return -1
			}
			return 1
		}
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
	if len(out) > q.Limit {
		out = out[:q.Limit]
	}
	if out == nil {
		out = []Result{}
	}
	return out, nil
}

// scope returns the space filter for alias s, with its arguments numbered
// after the given ones. Archived spaces are left out unless q names one.
func scope(p auth.Principal, q Query, args []any) (string, []any) {
	filter, fargs := authz.SpaceFilter(p, "s", len(args))
	args = append(args, fargs...)
	if q.SpaceKey != "" {
		args = append(args, strings.ToUpper(q.SpaceKey))
		filter += " AND s.key = $" + strconv.Itoa(len(args))
	} else {
		filter += " AND " + authz.ActiveSpace("s") // archived spaces only when searched directly
	}
	return filter, args
}

// itemScope is scope plus item restrictions for alias i. Rows without an
// item (page comments) pass the item part.
func itemScope(p auth.Principal, q Query, args []any) (string, []any) {
	filter, fargs := items.As(p).Visible(items.Scope{ArgOffset: len(args), SpaceKey: q.SpaceKey})
	return filter, append(args, fargs...)
}

// arg appends v to args and returns its placeholder.
func arg(args *[]any, v any) string {
	*args = append(*args, v)
	return "$" + strconv.Itoa(len(*args))
}

// textMatch returns the SQL condition, rank and snippet for full-text
// search over doc (with title ranked higher), or neutral values when the
// query has no text (a label-only search).
func textMatch(args *[]any, tsq, doc, title, snippetCol string) (cond, rank, snippet string) {
	if tsq == "" {
		return "true", "0", "left(" + snippetCol + ", 200)"
	}
	t := arg(args, tsq)
	q := "to_tsquery('simple', " + t + ")"
	cond = "to_tsvector('simple', " + doc + ") @@ " + q
	rank = "ts_rank(to_tsvector('simple', " + doc + "), " + q + ")"
	if title != "" {
		rank += " + CASE WHEN to_tsvector('simple', " + title + ") @@ " + q + " THEN 1 ELSE 0 END"
	}
	snippet = "ts_headline('simple', " + snippetCol + ", " + q + ", " + headlineOpts + ")"
	return cond, rank, snippet
}

// labelMatch returns the condition for a label filter on column col.
func labelMatch(args *[]any, label, col string) string {
	if label == "" {
		return "true"
	}
	return arg(args, label) + " = ANY(" + col + ")"
}

func searchItems(ctx context.Context, db identity.DB, p auth.Principal, tsq, raw string, q Query) ([]Result, error) {
	args := []any{}
	cond, rank, snippet := textMatch(&args, tsq, "i.title || ' ' || i.description_text", "i.title", "description_text")
	if m := keyPattern.FindStringSubmatch(raw); m != nil {
		exact := arg(&args, strings.ToUpper(m[1])+"-"+m[2])
		rank += " + CASE WHEN s.key || '-' || i.number = " + exact + " THEN 100 ELSE 0 END"
		cond = "(" + cond + " OR s.key || '-' || i.number = " + exact + ")"
	}
	labels := labelMatch(&args, q.Label, "i.labels")
	filter, args := itemScope(p, q, args)
	args = append(args, q.Limit)
	rows, err := db.Query(ctx, `
		WITH hits AS (
			SELECT i.id, s.key || '-' || i.number AS key, i.title, i.description_text, s.key AS space_key, s.name AS space_name,
				t.name AS type_name, t.color, st.name AS status_name, st.category, i.updated_at, i.labels,
				`+rank+` AS rank
			FROM items i
			JOIN spaces s ON s.id = i.space_id
			JOIN item_types t ON t.id = i.type_id
			JOIN statuses st ON st.id = i.status_id
			WHERE i.deleted_at IS NULL AND `+filter+` AND `+cond+` AND `+labels+`
			ORDER BY rank DESC, i.updated_at DESC
			LIMIT $`+strconv.Itoa(len(args))+`
		)
		SELECT id, key, title, CASE WHEN description_text = '' THEN '' ELSE `+snippet+` END,
			space_key, space_name, type_name, color, status_name, category, updated_at, rank, labels
		FROM hits`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Result, error) {
		x := Result{Kind: KindItem}
		err := r.Scan(&x.ID, &x.ItemKey, &x.Title, &x.Snippet, &x.SpaceKey, &x.SpaceName, &x.TypeName, &x.TypeColor,
			&x.StatusName, &x.StatusCategory, &x.UpdatedAt, &x.Rank, &x.Labels)
		x.Snippet = trimSnippet(x.Snippet)
		return x, err
	})
}

func searchPages(ctx context.Context, db identity.DB, p auth.Principal, tsq string, q Query) ([]Result, error) {
	args := []any{}
	cond, rank, snippet := textMatch(&args, tsq, "pg.title || ' ' || pg.body_text", "pg.title", "body_text")
	labels := labelMatch(&args, q.Label, "pg.labels")
	filter, args := scope(p, q, args)
	// Fetch extra candidates: some may be hidden by page restrictions.
	args = append(args, q.Limit*3)
	rows, err := db.Query(ctx, `
		WITH hits AS (
			SELECT pg.id, pg.title, pg.body_text, s.key AS space_key, s.name AS space_name, pg.updated_at, pg.labels,
				`+rank+` AS rank
			FROM pages pg JOIN spaces s ON s.id = pg.space_id
			WHERE pg.deleted_at IS NULL AND `+filter+` AND `+cond+` AND `+labels+`
			ORDER BY rank DESC, pg.updated_at DESC
			LIMIT $`+strconv.Itoa(len(args))+`
		)
		SELECT id, title, `+snippet+`, space_key, space_name, updated_at, rank, labels
		FROM hits`, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Result, error) {
		x := Result{Kind: KindPage}
		err := r.Scan(&x.ID, &x.Title, &x.Snippet, &x.SpaceKey, &x.SpaceName, &x.UpdatedAt, &x.Rank, &x.Labels)
		x.PageID = x.ID
		x.Snippet = trimSnippet(x.Snippet)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	return visibleOnly(ctx, db, p, list)
}

func searchComments(ctx context.Context, db identity.DB, p auth.Principal, tsq string, q Query) ([]Result, error) {
	filter, args := itemScope(p, q, []any{tsq})
	args = append(args, q.Limit*3)
	rows, err := db.Query(ctx, `
		WITH hits AS (
			SELECT c.id, c.body_text, c.updated_at, c.page_id, u.display_name AS author,
				coalesce(i.title, pg.title) AS title, s.key AS space_key, s.name AS space_name,
				CASE WHEN i.id IS NULL THEN '' ELSE s.key || '-' || i.number END AS item_key,
				coalesce(t.name, '') AS type_name, coalesce(t.color, '') AS color,
				coalesce(st.name, '') AS status_name, coalesce(st.category, '') AS category,
				ts_rank(to_tsvector('simple', c.body_text), to_tsquery('simple', $1)) * 0.8 AS rank
			FROM comments c
			LEFT JOIN items i ON i.id = c.item_id AND i.deleted_at IS NULL
			LEFT JOIN item_types t ON t.id = i.type_id
			LEFT JOIN statuses st ON st.id = i.status_id
			LEFT JOIN pages pg ON pg.id = c.page_id AND pg.deleted_at IS NULL
			JOIN spaces s ON s.id = coalesce(i.space_id, pg.space_id)
			LEFT JOIN users u ON u.id = c.author_id
			WHERE c.deleted_at IS NULL AND `+filter+`
				AND to_tsvector('simple', c.body_text) @@ to_tsquery('simple', $1)
			ORDER BY rank DESC, c.updated_at DESC
			LIMIT $`+strconv.Itoa(len(args))+`
		)
		SELECT id, title, ts_headline('simple', body_text, to_tsquery('simple', $1), `+headlineOpts+`),
			space_key, space_name, updated_at, rank, coalesce(page_id::text, ''), item_key, type_name, color,
			status_name, category, coalesce(author, '')
		FROM hits`, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Result, error) {
		x := Result{Kind: KindComment}
		err := r.Scan(&x.ID, &x.Title, &x.Snippet, &x.SpaceKey, &x.SpaceName, &x.UpdatedAt, &x.Rank, &x.PageID,
			&x.ItemKey, &x.TypeName, &x.TypeColor, &x.StatusName, &x.StatusCategory, &x.Author)
		x.Snippet = trimSnippet(x.Snippet)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	return visibleOnly(ctx, db, p, list)
}

// visibleOnly drops results on pages the principal may not view (page
// restrictions). Item results pass through: items have no restrictions
// beyond their space.
func visibleOnly(ctx context.Context, db identity.DB, p auth.Principal, list []Result) ([]Result, error) {
	var ids []string
	for _, r := range list {
		if r.PageID != "" {
			ids = append(ids, r.PageID)
		}
	}
	ok, err := authz.VisiblePages(ctx, db, p, ids)
	if err != nil {
		return nil, err
	}
	out := list[:0]
	for _, r := range list {
		if r.PageID == "" || ok[r.PageID] {
			out = append(out, r)
		}
	}
	return out, nil
}

func trimSnippet(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "…"
	}
	return s
}
