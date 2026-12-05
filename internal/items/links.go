package items

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/outbound"
	"github.com/clbi/prowiki/internal/pages"
)

// LinkTypes with their outward and inward labels.
var LinkTypes = map[string][2]string{
	"blocks":       {"blocks", "is blocked by"},
	"relates_to":   {"relates to", "relates to"},
	"duplicates":   {"duplicates", "is duplicated by"},
	"mitigates":    {"mitigates", "is mitigated by"},
	"implements":   {"implements", "is implemented by"},
	"evidence_for": {"is evidence for", "has evidence"},
	"contract_for": {"is contract for", "has contract"},
}

// Link is a relation seen from one item.
type Link struct {
	ID             string `json:"id"`
	Type           string `json:"type"`
	Label          string `json:"label"`
	Outward        bool   `json:"outward"`
	ItemID         string `json:"itemId"`
	ItemKey        string `json:"itemKey"`
	ItemTitle      string `json:"itemTitle"`
	StatusName     string `json:"statusName"`
	StatusCategory string `json:"statusCategory"`
	TypeColor      string `json:"typeColor"`
}

// Links returns an item's links in both directions, to items in spaces
// matching the SQL filter (on alias s) from authz.SpaceFilter, whose
// arguments start at $2.
func Links(ctx context.Context, db identity.DB, itemID, filter string, args []any) ([]Link, error) {
	rows, err := db.Query(ctx, `
		SELECT l.id, l.type, l.source_id = $1, o.id, s.key, o.number, o.title, st.name, st.category, t.color
		FROM item_links l
		JOIN items o ON o.id = CASE WHEN l.source_id = $1 THEN l.target_id ELSE l.source_id END
		JOIN spaces s ON s.id = o.space_id
		JOIN statuses st ON st.id = o.status_id
		JOIN item_types t ON t.id = o.type_id
		WHERE (l.source_id = $1 OR l.target_id = $1) AND o.deleted_at IS NULL AND `+filter+`
		ORDER BY l.type, l.created_at`, append([]any{itemID}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Link, error) {
		var l Link
		var space string
		var n int64
		err := r.Scan(&l.ID, &l.Type, &l.Outward, &l.ItemID, &space, &n, &l.ItemTitle, &l.StatusName, &l.StatusCategory, &l.TypeColor)
		l.ItemKey = space + "-" + strconv.FormatInt(n, 10)
		labels := LinkTypes[l.Type]
		if l.Outward {
			l.Label = labels[0]
		} else {
			l.Label = labels[1]
		}
		return l, err
	})
}

// AddLink relates source to target with a link type.
func AddLink(ctx context.Context, db identity.DB, source, target Item, linkType, actorID string) (string, error) {
	if _, ok := LinkTypes[linkType]; !ok {
		return "", fmt.Errorf("%w: unknown link type %q", identity.ErrInvalid, linkType)
	}
	if source.ID == target.ID {
		return "", fmt.Errorf("%w: an item cannot link to itself", identity.ErrInvalid)
	}
	var id string
	err := db.QueryRow(ctx, `INSERT INTO item_links (source_id, target_id, type, created_by) VALUES ($1, $2, $3, NULLIF($4, '')::uuid) RETURNING id`,
		source.ID, target.ID, linkType, actorID).Scan(&id)
	if err := uniqueErr(err, "these items are already linked this way"); err != nil {
		return "", err
	}
	if err := addHistory(ctx, db, source.ID, []Change{{Field: "link", To: LinkTypes[linkType][0] + " " + target.Key}}); err != nil {
		return "", err
	}
	return id, audit.Record(ctx, db, audit.Entry{Action: "item.link", ObjectType: "item", ObjectID: source.ID, SpaceID: &source.SpaceID,
		After: map[string]any{"type": linkType, "target": target.Key}})
}

// RemoveLink deletes a link that touches the item.
func RemoveLink(ctx context.Context, db identity.DB, it Item, linkID string) error {
	var typ, other string
	err := db.QueryRow(ctx, `DELETE FROM item_links WHERE id::text = $1 AND (source_id = $2 OR target_id = $2)
		RETURNING type, CASE WHEN source_id = $2 THEN target_id ELSE source_id END`, linkID, it.ID).Scan(&typ, &other)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.ErrNotFound
	}
	if err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "item.unlink", ObjectType: "item", ObjectID: it.ID, SpaceID: &it.SpaceID,
		Before: map[string]any{"type": typ, "other": other}})
}

// HistoryEntry is one recorded change set.
type HistoryEntry struct {
	ID        int64     `json:"id"`
	Actor     *UserRef  `json:"actor"`
	CreatedAt time.Time `json:"createdAt"`
	Changes   []Change  `json:"changes"`
}

// History returns an item's changes, newest first.
func History(ctx context.Context, db identity.DB, itemID string) ([]HistoryEntry, error) {
	rows, err := db.Query(ctx, `SELECT h.id, u.id, u.display_name, u.email, h.created_at, h.changes
		FROM item_history h LEFT JOIN users u ON u.id = h.actor_id WHERE h.item_id = $1 ORDER BY h.id DESC LIMIT 500`, itemID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (HistoryEntry, error) {
		var h HistoryEntry
		var uid, name, email *string
		err := r.Scan(&h.ID, &uid, &name, &email, &h.CreatedAt, &h.Changes)
		if uid != nil {
			h.Actor = &UserRef{ID: *uid, DisplayName: *name, Email: *email}
		}
		return h, err
	})
}

// Comment is a comment on an item.
type Comment struct {
	ID        string          `json:"id"`
	Author    *UserRef        `json:"author"`
	Body      json.RawMessage `json:"body"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

// Comments returns an item's comments, oldest first.
func Comments(ctx context.Context, db identity.DB, itemID string) ([]Comment, error) {
	rows, err := db.Query(ctx, `SELECT c.id, u.id, u.display_name, u.email, c.body, c.created_at, c.updated_at
		FROM comments c LEFT JOIN users u ON u.id = c.author_id
		WHERE c.item_id = $1 AND c.deleted_at IS NULL ORDER BY c.created_at`, itemID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanComment)
}

func scanComment(r pgx.CollectableRow) (Comment, error) {
	var c Comment
	var uid, name, email *string
	err := r.Scan(&c.ID, &uid, &name, &email, &c.Body, &c.CreatedAt, &c.UpdatedAt)
	if uid != nil {
		c.Author = &UserRef{ID: *uid, DisplayName: *name, Email: *email}
	}
	return c, err
}

// AddComment adds a comment to an item.
func AddComment(ctx context.Context, db identity.DB, it Item, authorID string, body json.RawMessage) (Comment, error) {
	b, text, err := pages.ParseBody(body)
	if err != nil {
		return Comment{}, err
	}
	if text == "" {
		return Comment{}, fmt.Errorf("%w: a comment cannot be empty", identity.ErrInvalid)
	}
	var id string
	if err := db.QueryRow(ctx, `INSERT INTO comments (item_id, author_id, body, body_text) VALUES ($1, NULLIF($2, '')::uuid, $3, $4) RETURNING id`,
		it.ID, authorID, b, text).Scan(&id); err != nil {
		return Comment{}, err
	}
	c, err := getComment(ctx, db, it.ID, id)
	if err != nil {
		return Comment{}, err
	}
	if err := onComment(ctx, db, it, authorID, b, text); err != nil {
		return Comment{}, err
	}
	if err := outbound.Emit(ctx, db, it.SpaceID, "item.commented", map[string]any{
		"item":    map[string]any{"id": it.ID, "key": it.Key, "title": it.Title},
		"comment": map[string]any{"id": c.ID, "author": c.Author, "text": text, "body": c.Body},
	}); err != nil {
		return Comment{}, err
	}
	return c, audit.Record(ctx, db, audit.Entry{Action: "comment.create", ObjectType: "comment", ObjectID: id, SpaceID: &it.SpaceID,
		Metadata: map[string]any{"item": it.Key}})
}

func getComment(ctx context.Context, db identity.DB, itemID, id string) (Comment, error) {
	rows, err := db.Query(ctx, `SELECT c.id, u.id, u.display_name, u.email, c.body, c.created_at, c.updated_at
		FROM comments c LEFT JOIN users u ON u.id = c.author_id
		WHERE c.item_id = $1 AND c.id::text = $2 AND c.deleted_at IS NULL`, itemID, id)
	if err != nil {
		return Comment{}, err
	}
	c, err := pgx.CollectExactlyOneRow(rows, scanComment)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, identity.ErrNotFound
	}
	return c, err
}

// CommentAuthor returns the author id of a comment on the item.
func CommentAuthor(ctx context.Context, db identity.DB, itemID, id string) (string, error) {
	c, err := getComment(ctx, db, itemID, id)
	if err != nil {
		return "", err
	}
	if c.Author == nil {
		return "", nil
	}
	return c.Author.ID, nil
}

// UpdateComment changes a comment's body.
func UpdateComment(ctx context.Context, db identity.DB, it Item, id string, body json.RawMessage) (Comment, error) {
	b, text, err := pages.ParseBody(body)
	if err != nil {
		return Comment{}, err
	}
	if text == "" {
		return Comment{}, fmt.Errorf("%w: a comment cannot be empty", identity.ErrInvalid)
	}
	tag, err := db.Exec(ctx, `UPDATE comments SET body = $3, body_text = $4, updated_at = now()
		WHERE item_id = $1 AND id::text = $2 AND deleted_at IS NULL`, it.ID, id, b, text)
	if err != nil {
		return Comment{}, err
	}
	if tag.RowsAffected() == 0 {
		return Comment{}, identity.ErrNotFound
	}
	if err := audit.Record(ctx, db, audit.Entry{Action: "comment.update", ObjectType: "comment", ObjectID: id, SpaceID: &it.SpaceID,
		Metadata: map[string]any{"item": it.Key}}); err != nil {
		return Comment{}, err
	}
	return getComment(ctx, db, it.ID, id)
}

// DeleteComment soft-deletes a comment.
func DeleteComment(ctx context.Context, db identity.DB, it Item, id string) error {
	tag, err := db.Exec(ctx, `UPDATE comments SET deleted_at = now() WHERE item_id = $1 AND id::text = $2 AND deleted_at IS NULL`, it.ID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return identity.ErrNotFound
	}
	return audit.Record(ctx, db, audit.Entry{Action: "comment.delete", ObjectType: "comment", ObjectID: id, SpaceID: &it.SpaceID,
		Metadata: map[string]any{"item": it.Key}})
}
