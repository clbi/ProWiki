package items

import (
	"context"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/notify"
	"github.com/clbi/prowiki/internal/outbound"
)

// Kinds of item change.
const (
	ChangeCreated      = "created"
	ChangeUpdated      = "updated"
	ChangeTransitioned = "transitioned"
	ChangeDeleted      = "deleted"
	ChangeCommented    = "commented"
)

// ItemChange is one change to an item. Every write to an item, in this
// package and in others that keep data about items (such as risks), ends by
// passing its change to Record, which decides everything that follows from
// it. Writers describe what happened; they never call history, hooks,
// automation, webhooks, notifications or the audit log themselves.
type ItemChange struct {
	Kind string
	// Item is the item after the change. For a delete it is the item as it
	// was just before.
	Item Item
	// Before is the item before an update, when the writer has it. It is
	// used to notice a new assignee.
	Before *Item
	// Changes are the field changes, written to the item's history. An
	// update with no changes records nothing but its audit entry.
	Changes []Change
	// Type is the item's type. Created changes need it to tell the team.
	Type *ItemType
	// Comment and CommentText describe the comment of a commented change.
	Comment     *Comment
	CommentText string
	// Audit replaces the default audit entry's action, before, after and
	// metadata when the change is about data kept outside the item, such
	// as a risk assessment. Object and space are always the item's.
	Audit *audit.Entry
}

// ChangeHook runs in the transaction of every item change, after Record has
// written the item's history. Hooks get every kind of change and ignore the
// ones they don't care about. Other packages register hooks at start-up.
type ChangeHook func(ctx context.Context, db identity.DB, c ItemChange) error

var changeHooks []ChangeHook

// OnChange registers a hook. Call it from an init function.
func OnChange(h ChangeHook) { changeHooks = append(changeHooks, h) }

// Fields names the fields a change touched, from its history entries.
func (c ItemChange) Fields() []string {
	fields := make([]string, len(c.Changes))
	for i, ch := range c.Changes {
		fields[i] = ch.Field
	}
	return fields
}

// From and To are the statuses of a transitioned change.
func (c ItemChange) From() string { return c.changeOf("status").from() }
func (c ItemChange) To() string   { return c.changeOf("status").to() }

func (c ItemChange) changeOf(field string) Change {
	for _, ch := range c.Changes {
		if ch.Field == field {
			return ch
		}
	}
	return Change{}
}

func (ch Change) from() string { s, _ := ch.From.(string); return s }
func (ch Change) to() string   { s, _ := ch.To.(string); return s }

// Record runs everything that follows from an item change, in the
// transaction of the change and in this order: item history, change hooks,
// automation, outgoing webhooks, notifications and the audit log.
func Record(ctx context.Context, db identity.DB, c ItemChange) error {
	it := c.Item
	if c.Kind == ChangeUpdated && len(c.Changes) == 0 {
		return audit.Record(ctx, db, c.auditEntry())
	}
	if c.Kind != ChangeCommented && c.Kind != ChangeDeleted && len(c.Changes) > 0 {
		if err := addHistory(ctx, db, it.ID, c.Changes); err != nil {
			return err
		}
	}
	for _, h := range changeHooks {
		if err := h(ctx, db, c); err != nil {
			return err
		}
	}
	if trigger, data := c.automation(); trigger != "" {
		if err := emit(ctx, db, it, trigger, data); err != nil {
			return err
		}
	}
	if err := outbound.Emit(ctx, db, it.SpaceID, "item."+c.Kind, c.webhookPayload()); err != nil {
		return err
	}
	if err := c.notify(ctx, db); err != nil {
		return err
	}
	return audit.Record(ctx, db, c.auditEntry())
}

// automation returns the automation trigger of a change, if rules can
// react to it.
func (c ItemChange) automation() (string, map[string]any) {
	switch c.Kind {
	case ChangeCreated:
		return TriggerCreated, nil
	case ChangeTransitioned:
		return TriggerTransitioned, map[string]any{"from": c.From(), "to": c.To()}
	}
	return "", nil
}

func (c ItemChange) webhookPayload() map[string]any {
	it := c.Item
	ref := map[string]any{"id": it.ID, "key": it.Key, "title": it.Title}
	switch c.Kind {
	case ChangeUpdated:
		return map[string]any{"item": it, "changes": c.Changes}
	case ChangeTransitioned:
		return map[string]any{"item": it, "from": c.From(), "to": c.To()}
	case ChangeDeleted:
		return map[string]any{"item": ref}
	case ChangeCommented:
		cm := map[string]any{"text": c.CommentText}
		if c.Comment != nil {
			cm["id"], cm["author"], cm["body"] = c.Comment.ID, c.Comment.Author, c.Comment.Body
		}
		return map[string]any{"item": ref, "comment": cm}
	}
	return map[string]any{"item": it}
}

func (c ItemChange) notify(ctx context.Context, db identity.DB) error {
	it := c.Item
	switch c.Kind {
	case ChangeCreated:
		if c.Type != nil {
			return onCreated(ctx, db, *c.Type, it)
		}
	case ChangeUpdated:
		if c.Before != nil && refID(it.Assignee) != refID(c.Before.Assignee) {
			return onAssigned(ctx, db, it)
		}
	case ChangeTransitioned:
		return notifyWatchers(ctx, db, it, notify.KindStatus, "moved it from "+c.From()+" to "+c.To())
	case ChangeDeleted:
		return notifyWatchers(ctx, db, it, notify.KindUpdated, "deleted it")
	case ChangeCommented:
		if c.Comment != nil {
			author := ""
			if c.Comment.Author != nil {
				author = c.Comment.Author.ID
			}
			return onComment(ctx, db, it, author, c.Comment.Body, c.CommentText)
		}
	}
	return nil
}

func (c ItemChange) auditEntry() audit.Entry {
	it := c.Item
	e := audit.Entry{ObjectType: "item", ObjectID: it.ID}
	switch c.Kind {
	case ChangeCreated:
		typ := it.TypeKey
		if c.Type != nil {
			typ = c.Type.Key
		}
		e.Action = "item.create"
		e.After = map[string]any{"key": it.Key, "type": typ, "title": it.Title, "status": it.StatusName}
	case ChangeUpdated:
		e.Action = "item.update"
		e.Metadata = map[string]any{"key": it.Key, "changes": c.Changes}
	case ChangeTransitioned:
		e.Action = "item.transition"
		e.Before = map[string]any{"status": c.From()}
		e.After = map[string]any{"status": c.To()}
		e.Metadata = map[string]any{"key": it.Key}
	case ChangeDeleted:
		e.Action = "item.delete"
		e.Before = map[string]any{"key": it.Key, "title": it.Title}
	case ChangeCommented:
		e.Action, e.ObjectType = "comment.create", "comment"
		if c.Comment != nil {
			e.ObjectID = c.Comment.ID
		}
		e.Metadata = map[string]any{"item": it.Key}
	}
	if c.Audit != nil {
		e.Action, e.Before, e.After, e.Metadata = c.Audit.Action, c.Audit.Before, c.Audit.After, c.Audit.Metadata
	}
	e.SpaceID = &it.SpaceID
	return e
}
