// Package notify keeps watchers and the in-app notification inbox, and
// sends notifications by email, one by one or as a daily digest (spec 9,
// backlog P-15).
package notify

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/jobs"
)

// Kinds of notifications.
const (
	KindAssigned = "assigned"
	KindComment  = "comment"
	KindStatus   = "status"
	KindMention  = "mention"
	KindCreated  = "created"
	KindUpdated  = "updated"
	KindReminder = "reminder"
	KindSecurity = "security" // security alerts, for superadmins
)

// Email modes.
const (
	EmailOff     = "off"
	EmailInstant = "instant"
	EmailDaily   = "daily"
)

// JobEmail sends one notification by email.
const JobEmail = "notify.email"

// Target is the item (or page) a notification or watch is about.
type Target struct {
	ItemID  string
	PageID  string
	SpaceID string
	Title   string // e.g. "SHOP-12 Pay with Swish"
	Link    string // path in the web app
}

func (t Target) ids() (*string, *string) {
	var item, page *string
	if t.ItemID != "" {
		item = &t.ItemID
	}
	if t.PageID != "" {
		page = &t.PageID
	}
	return item, page
}

// Watch makes the user a watcher of the target. Watching twice is a no-op.
func Watch(ctx context.Context, db identity.DB, t Target, userID string) error {
	if userID == "" {
		return nil
	}
	item, page := t.ids()
	_, err := db.Exec(ctx, `INSERT INTO watchers (item_id, page_id, user_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, item, page, userID)
	return err
}

// Unwatch stops the user watching the target.
func Unwatch(ctx context.Context, db identity.DB, t Target, userID string) error {
	item, page := t.ids()
	_, err := db.Exec(ctx, `DELETE FROM watchers WHERE item_id IS NOT DISTINCT FROM $1 AND page_id IS NOT DISTINCT FROM $2 AND user_id = $3`,
		item, page, userID)
	return err
}

// Watching reports whether the user watches the target, and how many do.
func Watching(ctx context.Context, db identity.DB, t Target, userID string) (bool, int, error) {
	item, page := t.ids()
	var me bool
	var n int
	err := db.QueryRow(ctx, `SELECT coalesce(bool_or(user_id = $3), false), count(*) FROM watchers
		WHERE item_id IS NOT DISTINCT FROM $1 AND page_id IS NOT DISTINCT FROM $2`, item, page, userID).Scan(&me, &n)
	return me, n, err
}

// Watchers returns the user ids watching the target.
func Watchers(ctx context.Context, db identity.DB, t Target) ([]string, error) {
	item, page := t.ids()
	rows, err := db.Query(ctx, `SELECT user_id FROM watchers WHERE item_id IS NOT DISTINCT FROM $1 AND page_id IS NOT DISTINCT FROM $2`, item, page)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Send notifies the recipients about the target. The actor (who made the
// change) is never notified of their own change, and users who can no
// longer see the target's space are skipped. Recipients who want instant
// email get a job queued.
func Send(ctx context.Context, db identity.DB, t Target, kind, actorID, body string, recipients []string) error {
	_, err := SendTo(ctx, db, t, kind, actorID, body, recipients)
	return err
}

type quietKey struct{}

// WithQuiet returns a context in which no notifications are sent, for bulk
// changes such as an import.
func WithQuiet(ctx context.Context) context.Context { return context.WithValue(ctx, quietKey{}, true) }

// SendTo is Send, returning the users that were notified.
func SendTo(ctx context.Context, db identity.DB, t Target, kind, actorID, body string, recipients []string) ([]string, error) {
	if q, _ := ctx.Value(quietKey{}).(bool); q {
		return nil, nil
	}
	seen := map[string]bool{actorID: true, "": true}
	var to []string
	for _, r := range recipients {
		if !seen[r] {
			seen[r] = true
			to = append(to, r)
		}
	}
	if len(to) == 0 {
		return nil, nil
	}
	if r := []rune(body); len(r) > 500 {
		body = string(r[:500]) + "…"
	}
	item, page := t.ids()
	var actor *string
	if actorID != "" {
		actor = &actorID
	}
	rows, err := db.Query(ctx, `
		INSERT INTO notifications (user_id, kind, item_id, page_id, actor_id, title, body, link)
		SELECT u.id, $2, $3, $4, $5, $6, $7, $8 FROM users u
		WHERE u.id = ANY($1::uuid[]) AND u.status = 'active' AND (u.global_role IN ('admin', 'superadmin') OR EXISTS (
			SELECT 1 FROM space_members m WHERE m.space_id = $9 AND (
				(m.principal_type = 'user' AND m.principal_id = u.id) OR
				(m.principal_type = 'group' AND m.principal_id IN (SELECT group_id FROM group_members gm WHERE gm.user_id = u.id)))))
		AND (u.global_role IN ('admin', 'superadmin') OR NOT EXISTS (
			-- A group denied the space wins over every grant (authz.UserDeniedSQL).
			SELECT 1 FROM space_denied_groups d JOIN group_members dgm ON dgm.group_id = d.group_id
			WHERE d.space_id = $9 AND dgm.user_id = u.id))
		AND ($3::uuid IS NULL OR u.global_role IN ('admin', 'superadmin') OR EXISTS (
			SELECT 1 FROM space_members m WHERE m.space_id = $9 AND m.role = 'admin' AND (
				(m.principal_type = 'user' AND m.principal_id = u.id) OR
				(m.principal_type = 'group' AND m.principal_id IN (SELECT group_id FROM group_members gm WHERE gm.user_id = u.id))))
			OR (`+restrictionPasses("r.item_id = $3")+` AND `+restrictionPasses("r.type_id = (SELECT type_id FROM items WHERE id = $3)")+`))
		RETURNING id, user_id, (SELECT coalesce((SELECT email FROM notification_settings s WHERE s.user_id = notifications.user_id), 'instant'))`,
		to, kind, item, page, actor, t.Title, body, t.Link, t.SpaceID)
	if err != nil {
		return nil, fmt.Errorf("notify: %w", err)
	}
	type sent struct{ id, user, mode string }
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (sent, error) {
		var s sent
		return s, r.Scan(&s.id, &s.user, &s.mode)
	})
	if err != nil {
		return nil, err
	}
	users := make([]string, 0, len(list))
	for _, s := range list {
		users = append(users, s.user)
		if s.mode == EmailInstant {
			// Wait a little, so a notification read in the app right away
			// is not emailed too.
			if err := jobs.EnqueueAt(ctx, db, JobEmail, map[string]string{"id": s.id}, time.Now().Add(time.Minute)); err != nil {
				return nil, err
			}
		}
	}
	return users, nil
}

// restrictionPasses is an SQL condition: user u passes the item
// restrictions selected by where (none, or u or one of u's groups is named).
func restrictionPasses(where string) string {
	return `(NOT EXISTS (SELECT 1 FROM item_restrictions r WHERE ` + where + `) OR EXISTS (SELECT 1 FROM item_restrictions r WHERE ` + where + ` AND (
		(r.principal_type = 'user' AND r.principal_id = u.id) OR
		(r.principal_type = 'group' AND r.principal_id IN (SELECT group_id FROM group_members gm WHERE gm.user_id = u.id)))))`
}

// Notification is one inbox entry.
type Notification struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Link      string     `json:"link"`
	Actor     *Actor     `json:"actor"`
	CreatedAt time.Time  `json:"createdAt"`
	ReadAt    *time.Time `json:"readAt"`
}

// Actor is who caused a notification.
type Actor struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
}

// List returns the user's newest notifications and the unread count.
func List(ctx context.Context, db identity.DB, userID string, unreadOnly bool, limit int) ([]Notification, int, error) {
	rows, err := db.Query(ctx, `
		SELECT n.id, n.kind, n.title, n.body, n.link, n.created_at, n.read_at, a.id, a.display_name, a.email
		FROM notifications n LEFT JOIN users a ON a.id = n.actor_id
		WHERE n.user_id = $1 AND (NOT $2 OR n.read_at IS NULL)
		ORDER BY n.created_at DESC LIMIT $3`, userID, unreadOnly, limit)
	if err != nil {
		return nil, 0, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Notification, error) {
		var n Notification
		var aID, aName, aEmail *string
		err := r.Scan(&n.ID, &n.Kind, &n.Title, &n.Body, &n.Link, &n.CreatedAt, &n.ReadAt, &aID, &aName, &aEmail)
		if aID != nil {
			n.Actor = &Actor{ID: *aID, DisplayName: *aName, Email: *aEmail}
		}
		return n, err
	})
	if err != nil {
		return nil, 0, err
	}
	var unread int
	err = db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1 AND read_at IS NULL`, userID).Scan(&unread)
	return list, unread, err
}

// MarkRead marks the given notifications (or all, when ids is nil) read.
func MarkRead(ctx context.Context, db identity.DB, userID string, ids []string) error {
	if ids == nil {
		_, err := db.Exec(ctx, `UPDATE notifications SET read_at = now() WHERE user_id = $1 AND read_at IS NULL`, userID)
		return err
	}
	_, err := db.Exec(ctx, `UPDATE notifications SET read_at = now() WHERE user_id = $1 AND id = ANY($2::uuid[]) AND read_at IS NULL`, userID, ids)
	return err
}

// EmailMode returns the user's email setting.
func EmailMode(ctx context.Context, db identity.DB, userID string) (string, error) {
	mode := EmailInstant
	err := db.QueryRow(ctx, `SELECT email FROM notification_settings WHERE user_id = $1`, userID).Scan(&mode)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return mode, err
}

// SetEmailMode changes the user's email setting.
func SetEmailMode(ctx context.Context, db identity.DB, userID, mode string) error {
	if mode != EmailOff && mode != EmailInstant && mode != EmailDaily {
		return fmt.Errorf("%w: email must be off, instant or daily", identity.ErrInvalid)
	}
	_, err := db.Exec(ctx, `INSERT INTO notification_settings (user_id, email) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET email = $2, updated_at = now()`, userID, mode)
	return err
}

// Describe renders what happened in one line, e.g. "Anna moved it to Done".
func Describe(n Notification) string {
	who := "ProWiki"
	if n.Actor != nil {
		who = n.Actor.DisplayName
	}
	switch n.Kind {
	case KindAssigned:
		return who + " assigned it to you"
	case KindStatus:
		return who + " " + n.Body
	case KindComment:
		return who + " commented: " + n.Body
	case KindMention:
		return who + " mentioned you: " + n.Body
	case KindCreated, KindUpdated:
		return who + " " + n.Body
	case KindSecurity:
		return n.Body
	}
	return strings.TrimSpace(who + " " + n.Body)
}
