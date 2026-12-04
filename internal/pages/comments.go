package pages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/notify"
)

// Comment is a comment on a page (backlog P-05). Top-level comments start a
// thread; an inline comment quotes the text it is about. Replies have a
// parent and are one level deep.
type Comment struct {
	ID         string          `json:"id"`
	ParentID   *string         `json:"parentId"`
	Author     *Person         `json:"author"`
	Body       json.RawMessage `json:"body"`
	Quote      string          `json:"quote"`
	ResolvedAt *time.Time      `json:"resolvedAt"`
	ResolvedBy *Person         `json:"resolvedBy"`
	CreatedAt  time.Time       `json:"createdAt"`
	UpdatedAt  time.Time       `json:"updatedAt"`
}

// Person is a user shown with a comment.
type Person struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
}

const commentSelect = `SELECT c.id, c.parent_id, u.id, u.display_name, u.email, c.body, c.quote, c.resolved_at,
		r.id, r.display_name, r.email, c.created_at, c.updated_at
	FROM comments c LEFT JOIN users u ON u.id = c.author_id LEFT JOIN users r ON r.id = c.resolved_by`

func scanComment(row pgx.CollectableRow) (Comment, error) {
	var c Comment
	var uid, uname, uemail, rid, rname, remail *string
	err := row.Scan(&c.ID, &c.ParentID, &uid, &uname, &uemail, &c.Body, &c.Quote, &c.ResolvedAt, &rid, &rname, &remail, &c.CreatedAt, &c.UpdatedAt)
	if uid != nil {
		c.Author = &Person{ID: *uid, DisplayName: *uname, Email: *uemail}
	}
	if rid != nil {
		c.ResolvedBy = &Person{ID: *rid, DisplayName: *rname, Email: *remail}
	}
	return c, err
}

// Comments returns a page's comments, oldest first. Threads are formed by
// ParentID.
func Comments(ctx context.Context, db identity.DB, pageID string) ([]Comment, error) {
	rows, err := db.Query(ctx, commentSelect+` WHERE c.page_id = $1 AND c.deleted_at IS NULL ORDER BY c.created_at, c.id`, pageID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanComment)
}

// GetComment returns a comment on the page.
func GetComment(ctx context.Context, db identity.DB, pageID, id string) (Comment, error) {
	rows, err := db.Query(ctx, commentSelect+` WHERE c.page_id = $1 AND c.id::text = $2 AND c.deleted_at IS NULL`, pageID, id)
	if err != nil {
		return Comment{}, err
	}
	c, err := pgx.CollectExactlyOneRow(rows, scanComment)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, identity.ErrNotFound
	}
	return c, err
}

// NewComment holds the fields for AddComment.
type NewComment struct {
	Body     json.RawMessage `json:"body"`
	ParentID *string         `json:"parentId"`
	// Quote is the page text an inline comment is about.
	Quote string `json:"quote"`
}

// MaxQuote limits the quoted text of an inline comment.
const MaxQuote = 1000

// AddComment adds a comment or a reply to a page and notifies watchers and
// mentioned users who can read the page.
func AddComment(ctx context.Context, db identity.DB, pg Page, authorID string, n NewComment) (Comment, error) {
	body, text, err := ParseBody(n.Body)
	if err != nil {
		return Comment{}, err
	}
	if text == "" {
		return Comment{}, fmt.Errorf("%w: a comment cannot be empty", identity.ErrInvalid)
	}
	quote := strings.TrimSpace(n.Quote)
	if len([]rune(quote)) > MaxQuote {
		return Comment{}, fmt.Errorf("%w: the quoted text is longer than %d characters", identity.ErrInvalid, MaxQuote)
	}
	var parent *Comment
	if n.ParentID != nil && *n.ParentID != "" {
		p, err := GetComment(ctx, db, pg.ID, *n.ParentID)
		if errors.Is(err, identity.ErrNotFound) {
			return Comment{}, fmt.Errorf("%w: the comment you reply to was not found", identity.ErrInvalid)
		}
		if err != nil {
			return Comment{}, err
		}
		if p.ParentID != nil { // reply to the thread, not to a reply
			if p, err = GetComment(ctx, db, pg.ID, *p.ParentID); err != nil {
				return Comment{}, err
			}
		}
		parent = &p
		quote = "" // replies belong to the thread's quote
	}
	var parentID *string
	if parent != nil {
		parentID = &parent.ID
	}
	var id string
	if err := db.QueryRow(ctx, `INSERT INTO comments (page_id, author_id, body, body_text, parent_id, quote)
		VALUES ($1, NULLIF($2, '')::uuid, $3, $4, $5, $6) RETURNING id`, pg.ID, authorID, body, text, parentID, quote).Scan(&id); err != nil {
		return Comment{}, err
	}
	if parent != nil && parent.ResolvedAt != nil {
		// A reply reopens a resolved thread.
		if _, err := db.Exec(ctx, `UPDATE comments SET resolved_at = NULL, resolved_by = NULL WHERE id = $1`, parent.ID); err != nil {
			return Comment{}, err
		}
	}
	c, err := GetComment(ctx, db, pg.ID, id)
	if err != nil {
		return Comment{}, err
	}
	if err := onPageComment(ctx, db, pg, authorID, body, text, parent); err != nil {
		return Comment{}, err
	}
	return c, audit.Record(ctx, db, audit.Entry{Action: "comment.create", ObjectType: "comment", ObjectID: id, SpaceID: &pg.SpaceID,
		Metadata: map[string]any{"page": pg.ID, "parentId": parentID, "inline": quote != ""}})
}

// UpdateComment replaces a comment's text.
func UpdateComment(ctx context.Context, db identity.DB, pg Page, id string, raw json.RawMessage) (Comment, error) {
	body, text, err := ParseBody(raw)
	if err != nil {
		return Comment{}, err
	}
	if text == "" {
		return Comment{}, fmt.Errorf("%w: a comment cannot be empty", identity.ErrInvalid)
	}
	tag, err := db.Exec(ctx, `UPDATE comments SET body = $3, body_text = $4, updated_at = now()
		WHERE page_id = $1 AND id::text = $2 AND deleted_at IS NULL`, pg.ID, id, body, text)
	if err != nil {
		return Comment{}, err
	}
	if tag.RowsAffected() == 0 {
		return Comment{}, identity.ErrNotFound
	}
	c, err := GetComment(ctx, db, pg.ID, id)
	if err != nil {
		return Comment{}, err
	}
	return c, audit.Record(ctx, db, audit.Entry{Action: "comment.update", ObjectType: "comment", ObjectID: c.ID, SpaceID: &pg.SpaceID,
		Metadata: map[string]any{"page": pg.ID}})
}

// DeleteComment removes a comment; removing a thread removes its replies.
func DeleteComment(ctx context.Context, db identity.DB, pg Page, id string) error {
	c, err := GetComment(ctx, db, pg.ID, id)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE comments SET deleted_at = now() WHERE (id = $1 OR parent_id = $1) AND deleted_at IS NULL`, c.ID); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "comment.delete", ObjectType: "comment", ObjectID: c.ID, SpaceID: &pg.SpaceID,
		Metadata: map[string]any{"page": pg.ID}})
}

// ResolveComment marks a thread resolved, or open again.
func ResolveComment(ctx context.Context, db identity.DB, pg Page, id, userID string, resolved bool) (Comment, error) {
	c, err := GetComment(ctx, db, pg.ID, id)
	if err != nil {
		return Comment{}, err
	}
	if c.ParentID != nil {
		return Comment{}, fmt.Errorf("%w: resolve the thread, not a reply", identity.ErrInvalid)
	}
	if resolved {
		_, err = db.Exec(ctx, `UPDATE comments SET resolved_at = now(), resolved_by = NULLIF($2, '')::uuid WHERE id = $1`, c.ID, userID)
	} else {
		_, err = db.Exec(ctx, `UPDATE comments SET resolved_at = NULL, resolved_by = NULL WHERE id = $1`, c.ID)
	}
	if err != nil {
		return Comment{}, err
	}
	action := "comment.resolve"
	if !resolved {
		action = "comment.reopen"
	}
	if err := audit.Record(ctx, db, audit.Entry{Action: action, ObjectType: "comment", ObjectID: c.ID, SpaceID: &pg.SpaceID,
		Metadata: map[string]any{"page": pg.ID}}); err != nil {
		return Comment{}, err
	}
	return GetComment(ctx, db, pg.ID, id)
}

// CommentAuthorID returns the author of a comment on the page.
func CommentAuthorID(ctx context.Context, db identity.DB, pageID, id string) (string, error) {
	c, err := GetComment(ctx, db, pageID, id)
	if err != nil {
		return "", err
	}
	if c.Author == nil {
		return "", nil
	}
	return c.Author.ID, nil
}

// ---- watching and notifications ----

func target(ctx context.Context, db identity.DB, pg Page) (notify.Target, error) {
	var key string
	if err := db.QueryRow(ctx, `SELECT key FROM spaces WHERE id = $1`, pg.SpaceID).Scan(&key); err != nil {
		return notify.Target{}, err
	}
	return notify.Target{PageID: pg.ID, SpaceID: pg.SpaceID, Title: pg.Title, Link: "/spaces/" + key + "/pages/" + pg.ID}, nil
}

// Watch makes the user a watcher of the page.
func Watch(ctx context.Context, db identity.DB, pg Page, userID string) error {
	return notify.Watch(ctx, db, notify.Target{PageID: pg.ID}, userID)
}

// Unwatch stops the user watching the page.
func Unwatch(ctx context.Context, db identity.DB, pg Page, userID string) error {
	return notify.Unwatch(ctx, db, notify.Target{PageID: pg.ID}, userID)
}

// Watching reports whether the user watches the page, and how many do.
func Watching(ctx context.Context, db identity.DB, pg Page, userID string) (bool, int, error) {
	return notify.Watching(ctx, db, notify.Target{PageID: pg.ID}, userID)
}

// send notifies those of users who may read the page (page restrictions
// apply on top of space membership), and returns who was reached.
func send(ctx context.Context, db identity.DB, pg Page, kind, actorID, body string, users []string) ([]string, error) {
	users = slices.DeleteFunc(slices.Clone(users), func(u string) bool { return u == actorID || u == "" })
	if len(users) == 0 {
		return nil, nil
	}
	readers, err := authz.PageViewers(ctx, db, pg.ID, users)
	if err != nil || len(readers) == 0 {
		return nil, err
	}
	t, err := target(ctx, db, pg)
	if err != nil {
		return nil, err
	}
	return notify.SendTo(ctx, db, t, kind, actorID, body, readers)
}

// mention notifies newly mentioned users, who then watch the page.
func mention(ctx context.Context, db identity.DB, pg Page, actorID, text string, users []string) ([]string, error) {
	reached, err := send(ctx, db, pg, notify.KindMention, actorID, text, users)
	if err != nil {
		return nil, err
	}
	for _, u := range reached {
		if err := Watch(ctx, db, pg, u); err != nil {
			return nil, err
		}
	}
	return reached, nil
}

func onPageComment(ctx context.Context, db identity.DB, pg Page, authorID string, body json.RawMessage, text string, parent *Comment) error {
	if authorID != "" {
		if err := Watch(ctx, db, pg, authorID); err != nil {
			return err
		}
	}
	mentioned := Mentions(body)
	if _, err := mention(ctx, db, pg, authorID, strings.TrimSpace(text), mentioned); err != nil {
		return err
	}
	watchers, err := notify.Watchers(ctx, db, notify.Target{PageID: pg.ID})
	if err != nil {
		return err
	}
	if parent != nil && parent.Author != nil {
		watchers = append(watchers, parent.Author.ID) // the thread's author hears about replies
	}
	rest := slices.DeleteFunc(watchers, func(u string) bool { return slices.Contains(mentioned, u) })
	_, err = send(ctx, db, pg, notify.KindComment, authorID, strings.TrimSpace(text), rest)
	return err
}

// onPageSaved runs after a page is created or edited: the author watches it,
// users mentioned for the first time are told, and on edits the watchers
// hear that it changed.
func onPageSaved(ctx context.Context, db identity.DB, pg Page, authorID string, before json.RawMessage, created bool) error {
	if authorID != "" {
		if err := Watch(ctx, db, pg, authorID); err != nil {
			return err
		}
	}
	var fresh []string
	old := Mentions(before)
	for _, u := range Mentions(pg.Body) {
		if !slices.Contains(old, u) {
			fresh = append(fresh, u)
		}
	}
	reached, err := mention(ctx, db, pg, authorID, "in the page "+pg.Title, fresh)
	if err != nil || created {
		return err
	}
	watchers, err := notify.Watchers(ctx, db, notify.Target{PageID: pg.ID})
	if err != nil {
		return err
	}
	rest := slices.DeleteFunc(watchers, func(u string) bool { return slices.Contains(reached, u) })
	_, err = send(ctx, db, pg, notify.KindUpdated, authorID, fmt.Sprintf("updated the page (version %d)", pg.Version), rest)
	return err
}
