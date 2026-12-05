package items

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/notify"
	"github.com/clbi/prowiki/internal/pages"
)

// target describes the item for watchers and notifications.
func target(it Item) notify.Target {
	return notify.Target{ItemID: it.ID, SpaceID: it.SpaceID, Title: it.Key + " " + it.Title,
		Link: "/spaces/" + it.SpaceKey + "/items/" + it.Key}
}

// Watch makes the user watch the item.
func Watch(ctx context.Context, db identity.DB, it Item, userID string) error {
	return notify.Watch(ctx, db, target(it), userID)
}

// Unwatch stops the user watching the item.
func Unwatch(ctx context.Context, db identity.DB, it Item, userID string) error {
	return notify.Unwatch(ctx, db, target(it), userID)
}

// Watching reports whether the user watches the item, and how many do.
func Watching(ctx context.Context, db identity.DB, it Item, userID string) (bool, int, error) {
	return notify.Watching(ctx, db, target(it), userID)
}

// notifyWatchers sends a notification to everyone watching the item except
// the actor, plus any extra recipients.
func notifyWatchers(ctx context.Context, db identity.DB, it Item, kind, body string, extra ...string) error {
	t := target(it)
	w, err := notify.Watchers(ctx, db, t)
	if err != nil {
		return err
	}
	return notify.Send(ctx, db, t, kind, actorID(ctx), body, append(w, extra...))
}

// onCreated: the reporter and assignee watch new items; the assignee is
// told. The type's notify group (or, for reportable types without one, the
// space admins) is told too and starts watching.
func onCreated(ctx context.Context, db identity.DB, typ ItemType, it Item) error {
	if it.Reporter != nil {
		if err := Watch(ctx, db, it, it.Reporter.ID); err != nil {
			return err
		}
	}
	if err := notifyTeam(ctx, db, typ, it); err != nil {
		return err
	}
	if it.Assignee != nil {
		if err := Watch(ctx, db, it, it.Assignee.ID); err != nil {
			return err
		}
		return notify.Send(ctx, db, target(it), notify.KindAssigned, actorID(ctx), "", []string{it.Assignee.ID})
	}
	return nil
}

// notifyTeam tells the people who handle new items of the type, such as the
// security team for incidents. Only those who can see the item are told.
func notifyTeam(ctx context.Context, db identity.DB, typ ItemType, it Item) error {
	var rows pgx.Rows
	var err error
	switch {
	case typ.NotifyGroupID != nil:
		rows, err = db.Query(ctx, `SELECT user_id::text FROM group_members WHERE group_id = $1`, *typ.NotifyGroupID)
	case typ.Reporting:
		rows, err = db.Query(ctx, `SELECT principal_id::text FROM space_members WHERE space_id = $1 AND role = 'admin' AND principal_type = 'user'
			UNION SELECT gm.user_id::text FROM space_members m JOIN group_members gm ON gm.group_id = m.principal_id
			WHERE m.space_id = $1 AND m.role = 'admin' AND m.principal_type = 'group'`, it.SpaceID)
	default:
		return nil
	}
	if err != nil {
		return err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(users) == 0 {
		return err
	}
	body := "created it"
	if typ.Reporting {
		body = "reported it"
	}
	reached, err := notify.SendTo(ctx, db, target(it), notify.KindCreated, actorID(ctx), body, users)
	if err != nil {
		return err
	}
	for _, u := range reached {
		if err := Watch(ctx, db, it, u); err != nil {
			return err
		}
	}
	return nil
}

// onAssigned: the new assignee watches the item and is told.
func onAssigned(ctx context.Context, db identity.DB, it Item) error {
	if it.Assignee == nil {
		return nil
	}
	if err := Watch(ctx, db, it, it.Assignee.ID); err != nil {
		return err
	}
	return notify.Send(ctx, db, target(it), notify.KindAssigned, actorID(ctx), "", []string{it.Assignee.ID})
}

// onComment: the author watches the item; watchers are told, and mentioned
// users get a mention (and start watching).
func onComment(ctx context.Context, db identity.DB, it Item, authorID string, body json.RawMessage, text string) error {
	if err := Watch(ctx, db, it, authorID); err != nil {
		return err
	}
	mentioned := pages.Mentions(body)
	t := target(it)
	if len(mentioned) > 0 {
		// Only users who may see the item are notified, and start watching.
		reached, err := notify.SendTo(ctx, db, t, notify.KindMention, authorID, text, mentioned)
		if err != nil {
			return err
		}
		for _, u := range reached {
			if err := notify.Watch(ctx, db, t, u); err != nil {
				return err
			}
		}
	}
	w, err := notify.Watchers(ctx, db, t)
	if err != nil {
		return err
	}
	// Mentioned users already got a notification for this comment.
	var rest []string
	for _, u := range w {
		if !contains(mentioned, u) {
			rest = append(rest, u)
		}
	}
	return notify.Send(ctx, db, t, notify.KindComment, authorID, strings.TrimSpace(text), rest)
}

// NotifyWatchers tells everyone watching the item, plus any extra
// recipients, about something that happened to it, such as an email from
// a customer on a support ticket.
func NotifyWatchers(ctx context.Context, db identity.DB, it Item, kind, body string, extra ...string) error {
	return notifyWatchers(ctx, db, it, kind, body, extra...)
}
