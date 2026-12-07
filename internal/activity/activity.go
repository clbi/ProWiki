// Package activity builds the "latest activity" feed: recent changes to
// pages, items and spaces the caller can see, read from the audit log.
//
// Visibility follows authz (ADR 0004): only spaces the caller may view, and
// within them only pages and items they may open, so restricted content
// never shows up. Deleted pages and items drop out, and changes from a
// burst of edits by one person to one object are folded into one entry.
package activity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
)

// Actions shown in the feed, by audit action name.
var actions = []string{
	"page.create", "page.update", "page.move", "page.restore", "page.approved", "page.labels", "page.properties",
	"item.create", "item.update", "item.transition", "item.promote",
	"risk.update", "risk.acceptance.approve", "risk.acceptance.reject",
	"comment.create",
	"space.create", "space.update",
}

// foldWindow is how close in time changes by one person to one object
// must be to fold into one entry.
const foldWindow = time.Hour

// Entry is one change in the feed.
type Entry struct {
	ID         string    `json:"id"`
	At         time.Time `json:"at"`
	Action     string    `json:"action"`
	ObjectType string    `json:"objectType"` // page, item or space; comments are shown on their page or item
	Title      string    `json:"title"`
	Link       string    `json:"link"`
	SpaceKey   string    `json:"spaceKey"`
	SpaceName  string    `json:"spaceName"`
	PageID     string    `json:"pageId"`
	ItemKey    string    `json:"itemKey"`
	Actor      *Actor    `json:"actor"`
	// Detail is a short, non-sensitive description, such as a status change.
	Detail string `json:"detail"`
	// Count is how many changes were folded into this entry.
	Count int `json:"count"`
}

// Actor is who made the change; nil for changes made by ProWiki itself.
type Actor struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

// Query selects a page of the feed.
type Query struct {
	SpaceKey string // only this space
	Limit    int    // default 20, max 100
	Before   string // cursor from a previous page
}

// Page is one page of the feed. Next is the cursor for older entries, or
// empty at the end.
type Page struct {
	Entries []Entry `json:"entries"`
	Next    string  `json:"next,omitempty"`
}

// ErrBadCursor is returned for a cursor that was not made by Feed.
var ErrBadCursor = fmt.Errorf("%w: invalid cursor", identity.ErrInvalid)

type cursor struct {
	At time.Time `json:"t"`
	ID string    `json:"i"`
}

func (c cursor) String() string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func parseCursor(s string) (*cursor, error) {
	if s == "" {
		return nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, ErrBadCursor
	}
	var c cursor
	if json.Unmarshal(b, &c) != nil || c.ID == "" || c.At.IsZero() {
		return nil, ErrBadCursor
	}
	return &c, nil
}

type row struct {
	Entry
	actorID   *string
	pageID    *string
	itemID    *string
	itemTitle *string
	pageTitle *string
	spaceID   string
	after     map[string]any
	before    map[string]any
	meta      map[string]any
}

// maxScan caps the audit rows read for one page of the feed, so a caller
// who can see little of a busy install does not scan the whole log.
const maxScan = 2000

// Feed returns the newest changes the principal can see.
func Feed(ctx context.Context, db identity.DB, p auth.Principal, q Query) (Page, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 20
	}
	limit = min(limit, 100)
	cur, err := parseCursor(q.Before)
	if err != nil {
		return Page{}, err
	}
	batch := min(limit*4, 400)
	var out []Entry
	var last *row // newest kept entry, for folding
	scanned := 0
	for {
		rows, err := fetch(ctx, db, p, q.SpaceKey, cur, batch)
		if err != nil {
			return Page{}, err
		}
		scanned += len(rows)
		if err := filter(ctx, db, p, &rows); err != nil {
			return Page{}, err
		}
		for i := range rows {
			r := &rows[i]
			if r.Link != "" {
				if last != nil && foldable(last, r) {
					out[len(out)-1].Count++
				} else if len(out) == limit {
					// r starts the next page; resume just after the row before it.
					return Page{Entries: out, Next: cur.String()}, nil
				} else {
					r.Count = 1
					out = append(out, r.Entry)
					last = r
				}
			}
			cur = &cursor{At: r.At, ID: r.ID}
		}
		if len(rows) < batch {
			break // end of the log
		}
		if scanned >= maxScan {
			return Page{Entries: nonNil(out), Next: cur.String()}, nil
		}
	}
	return Page{Entries: nonNil(out)}, nil
}

func nonNil(e []Entry) []Entry {
	if e == nil {
		return []Entry{}
	}
	return e
}

// foldable reports whether r (older) folds into kept entry k: the same kind
// of change by the same person to the same object, within the window.
func foldable(k, r *row) bool {
	if k.Action != r.Action || k.ObjectType != r.ObjectType || k.Link != r.Link {
		return false
	}
	if (k.actorID == nil) != (r.actorID == nil) || (k.actorID != nil && *k.actorID != *r.actorID) {
		return false
	}
	return k.At.Sub(r.At) <= foldWindow
}

// fetch reads the next audit rows in visible spaces, with the page or item
// each one is about. Rows for deleted pages and items come back without a
// page or item id and are dropped by filter.
func fetch(ctx context.Context, db identity.DB, p auth.Principal, spaceKey string, cur *cursor, n int) ([]row, error) {
	spaceCond, args := authz.SpaceFilter(p, "s", 0)
	args = append(args, actions, n)
	limitArg := len(args)
	where := fmt.Sprintf("%s AND a.action = ANY($%d::text[])", spaceCond, len(args)-1)
	if spaceKey != "" {
		args = append(args, strings.ToUpper(spaceKey))
		where += fmt.Sprintf(" AND s.key = $%d", len(args))
	} else {
		// Archived spaces stay out of the overall feed; their own feed still works.
		where += " AND " + authz.ActiveSpace("s")
	}
	if cur != nil {
		args = append(args, cur.At, cur.ID)
		where += fmt.Sprintf(" AND (a.occurred_at, a.id) < ($%d, $%d::uuid)", len(args)-1, len(args))
	}
	rows, err := db.Query(ctx, `
		WITH raw AS (
			SELECT a.id, a.occurred_at, a.action, a.object_type, a.object_id, a.actor_id, a.before, a.after, a.metadata,
				s.id AS space_id, s.key AS space_key, s.name AS space_name
			FROM audit_log a JOIN spaces s ON s.id = a.space_id
			WHERE `+where+`
			ORDER BY a.occurred_at DESC, a.id DESC
			LIMIT $`+fmt.Sprint(limitArg)+`
		)
		SELECT r.id, r.occurred_at, r.action, r.object_type, r.actor_id, u.display_name,
			r.before, r.after, r.metadata, r.space_id, r.space_key, r.space_name,
			pg.id, pg.title, it.id, it.title, r.space_key || '-' || it.number
		FROM raw r
		LEFT JOIN users u ON u.id = r.actor_id
		LEFT JOIN pages pg ON pg.deleted_at IS NULL AND pg.space_id = r.space_id AND pg.id::text = CASE
			WHEN r.object_type = 'page' THEN r.object_id
			WHEN r.object_type = 'comment' THEN r.metadata->>'page' END
		LEFT JOIN items it ON it.deleted_at IS NULL AND it.space_id = r.space_id AND (
			(r.object_type = 'item' AND it.id::text = r.object_id) OR
			(r.object_type = 'comment' AND r.space_key || '-' || it.number = r.metadata->>'item'))
		ORDER BY r.occurred_at DESC, r.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []row
	for rows.Next() {
		var r row
		var objectType string
		var actorName, itemKey *string
		var before, after, meta []byte
		if err := rows.Scan(&r.ID, &r.At, &r.Action, &objectType, &r.actorID, &actorName, &before, &after, &meta,
			&r.spaceID, &r.SpaceKey, &r.SpaceName, &r.pageID, &r.pageTitle, &r.itemID, &r.itemTitle, &itemKey); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(before, &r.before)
		_ = json.Unmarshal(after, &r.after)
		_ = json.Unmarshal(meta, &r.meta)
		if r.actorID != nil {
			r.Actor = &Actor{ID: *r.actorID, DisplayName: deref(actorName)}
		}
		switch {
		case r.pageID != nil:
			r.ObjectType, r.PageID, r.Title = "page", *r.pageID, *r.pageTitle
			r.Link = "/spaces/" + r.SpaceKey + "/pages/" + r.PageID
		case r.itemID != nil:
			r.ObjectType, r.ItemKey, r.Title = "item", deref(itemKey), *r.itemTitle
			r.Link = "/spaces/" + r.SpaceKey + "/items/" + r.ItemKey
		case objectType == "space":
			r.ObjectType, r.Title = "space", r.SpaceName
			r.Link = "/spaces/" + r.SpaceKey
		}
		r.Detail = detail(&r)
		out = append(out, r)
	}
	return out, rows.Err()
}

// filter clears the link of rows about pages or items the principal may not
// open, so they are skipped.
func filter(ctx context.Context, db identity.DB, p auth.Principal, rows *[]row) error {
	var pageIDs, itemIDs []string
	for _, r := range *rows {
		switch {
		case r.pageID != nil:
			pageIDs = append(pageIDs, *r.pageID)
		case r.itemID != nil:
			itemIDs = append(itemIDs, *r.itemID)
		}
	}
	pages, err := authz.VisiblePages(ctx, db, p, pageIDs)
	if err != nil {
		return err
	}
	items, err := authz.VisibleItems(ctx, db, p, itemIDs)
	if err != nil {
		return err
	}
	for i := range *rows {
		r := &(*rows)[i]
		if (r.pageID != nil && !pages[*r.pageID]) || (r.pageID == nil && r.itemID != nil && !items[*r.itemID]) {
			r.Link = ""
		}
	}
	return nil
}

// detail describes a change without values the caller may not be allowed
// to see (restricted item fields are never shown).
func detail(r *row) string {
	switch r.Action {
	case "item.transition":
		from, _ := r.before["status"].(string)
		to, _ := r.after["status"].(string)
		if from != "" && to != "" {
			return from + " → " + to
		}
	case "item.promote":
		if to, _ := r.meta["to"].(string); to != "" {
			return "to " + to
		}
	case "page.update", "page.approved", "page.restore":
		if v, ok := r.after["version"].(float64); ok {
			return fmt.Sprintf("version %d", int(v))
		}
	case "comment.create":
		return "commented"
	}
	return ""
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
