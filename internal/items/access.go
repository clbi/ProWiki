package items

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
)

// A Caller is a person (or a token or AI client acting for one) working
// with items. Its methods apply every rule that limits what the person may
// see and change (ADR 0004): space roles, item and type restrictions, and
// restricted fields. REST handlers, MCP and the assistant go through a
// Caller; package-level functions such as Create and Update are for
// ProWiki's own writers (automation, recurrences, imports), which act as
// the system.
type Caller struct {
	p      auth.Principal
	hidden map[string]map[string]bool // custom fields hidden from p, by type id; nil until loaded
}

// As returns the Caller for a principal.
func As(p auth.Principal) *Caller { return &Caller{p: p} }

// readOnly is the error when the caller may see items in a space but not
// change them. It wraps authz.ErrDenied.
func readOnly(spaceKey string) error {
	return fmt.Errorf("%w: you cannot edit items in %s", authz.ErrDenied, spaceKey)
}

// Opened is an item the caller may see, with their role in its space.
// Changes to it go through its methods, which check the caller may edit.
type Opened struct {
	Item Item
	Role authz.Role
	c    *Caller
}

// CanEdit reports whether the caller may change the item.
func (o Opened) CanEdit() bool { return o.Role.Allows(authz.EditContent) }

// Open finds an item by key, such as ISMS-12. An item the caller may not
// see is reported as identity.ErrNotFound, so its existence is not
// revealed.
func (c *Caller) Open(ctx context.Context, db identity.DB, key string) (Opened, error) {
	it, err := GetByKey(ctx, db, key)
	if err != nil {
		return Opened{}, err
	}
	role, err := authz.SpaceRole(ctx, db, c.p, it.SpaceID)
	if err != nil {
		return Opened{}, err
	}
	if !role.Allows(authz.ViewSpace) {
		return Opened{}, identity.ErrNotFound
	}
	visible, err := authz.CanViewItem(ctx, db, c.p, it.ID)
	if err != nil {
		return Opened{}, err
	}
	if !visible {
		return Opened{}, identity.ErrNotFound
	}
	return Opened{Item: it, Role: role, c: c}, nil
}

// Create adds an item to a space as the caller: they must be able to edit
// the space and use the item type, and may not fill in fields hidden from
// them.
func (c *Caller) Create(ctx context.Context, db identity.DB, spaceID string, n New) (Item, error) {
	role, err := authz.SpaceRole(ctx, db, c.p, spaceID)
	if err != nil {
		return Item{}, err
	}
	if !role.Allows(authz.ViewSpace) {
		return Item{}, identity.ErrNotFound
	}
	if !role.Allows(authz.EditContent) {
		return Item{}, readOnly(spaceKeyOf(ctx, db, spaceID))
	}
	// An unknown type is left to Create to report.
	if typ, err := GetType(ctx, db, spaceID, n.Type); err == nil {
		ok, err := authz.CanUseType(ctx, db, c.p, role, typ.ID)
		if err != nil {
			return Item{}, err
		}
		if !ok {
			return Item{}, fmt.Errorf("%w: you cannot create %s items in this space", identity.ErrInvalid, typ.Name)
		}
		if err := c.checkFields(ctx, db, typ.ID, n.Fields); err != nil {
			return Item{}, err
		}
	} else if !errors.Is(err, identity.ErrNotFound) {
		return Item{}, err
	}
	return Create(ctx, db, spaceID, c.p.User.ID, n)
}

// Update applies a patch. Fields hidden from the caller cannot be changed.
func (o Opened) Update(ctx context.Context, db identity.DB, patch Patch) (Item, error) {
	if !o.CanEdit() {
		return Item{}, readOnly(o.Item.SpaceKey)
	}
	if raw, ok := patch["fields"]; ok {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		if err := o.c.checkFields(ctx, db, o.Item.TypeID, fields); err != nil {
			return Item{}, err
		}
	}
	return Update(ctx, db, o.Item.ID, patch)
}

// Move moves the item to a status, with the transition rules for the
// caller's role.
func (o Opened) Move(ctx context.Context, db identity.DB, status string) (Item, error) {
	if !o.CanEdit() {
		return Item{}, readOnly(o.Item.SpaceKey)
	}
	return Move(ctx, db, o.Item.ID, status, o.Role)
}

// Promote turns the idea into a delivery item of type toType in the space
// with id toSpaceID ("" is the idea's own space). The caller must be able
// to edit both spaces and use the type.
func (o Opened) Promote(ctx context.Context, db identity.DB, toSpaceID, toType string) (Item, error) {
	if !o.CanEdit() {
		return Item{}, readOnly(o.Item.SpaceKey)
	}
	if toSpaceID == "" {
		toSpaceID = o.Item.SpaceID
	}
	role := o.Role
	if toSpaceID != o.Item.SpaceID {
		var err error
		if role, err = authz.SpaceRole(ctx, db, o.c.p, toSpaceID); err != nil {
			return Item{}, err
		}
		if !role.Allows(authz.ViewSpace) {
			return Item{}, identity.ErrNotFound
		}
		if !role.Allows(authz.EditContent) {
			return Item{}, readOnly(spaceKeyOf(ctx, db, toSpaceID))
		}
	}
	if toType == "" {
		toType = "epic"
	}
	if typ, err := GetType(ctx, db, toSpaceID, toType); err == nil {
		ok, err := authz.CanUseType(ctx, db, o.c.p, role, typ.ID)
		if err != nil {
			return Item{}, err
		}
		if !ok {
			return Item{}, fmt.Errorf("%w: you cannot create %s items in that space", identity.ErrInvalid, typ.Name)
		}
	}
	return Promote(ctx, db, o.Item.ID, toSpaceID, toType, o.Role)
}

// Rank places the item between two neighbours in its column.
func (o Opened) Rank(ctx context.Context, db identity.DB, after, before string) error {
	if !o.CanEdit() {
		return readOnly(o.Item.SpaceKey)
	}
	return Rank(ctx, db, o.Item.ID, after, before)
}

// Delete soft-deletes the item.
func (o Opened) Delete(ctx context.Context, db identity.DB) error {
	if !o.CanEdit() {
		return readOnly(o.Item.SpaceKey)
	}
	return Delete(ctx, db, o.Item.ID)
}

// Comment adds a comment by the caller.
func (o Opened) Comment(ctx context.Context, db identity.DB, body json.RawMessage) (Comment, error) {
	if !o.CanEdit() {
		return Comment{}, readOnly(o.Item.SpaceKey)
	}
	return AddComment(ctx, db, o.Item, o.c.p.User.ID, body)
}

// History is the item's history without changes to fields hidden from the
// caller.
func (o Opened) History(ctx context.Context, db identity.DB) ([]HistoryEntry, error) {
	list, err := History(ctx, db, o.Item.ID)
	if err != nil {
		return nil, err
	}
	hidden, err := o.c.Hidden(ctx, db)
	if err != nil {
		return nil, err
	}
	keys := hidden[o.Item.TypeID]
	if len(keys) == 0 {
		return list, nil
	}
	kept := list[:0]
	for _, h := range list {
		changes := h.Changes[:0]
		for _, ch := range h.Changes {
			if k, ok := strings.CutPrefix(ch.Field, "fields."); !ok || !keys[k] {
				changes = append(changes, ch)
			}
		}
		if h.Changes = changes; len(changes) > 0 {
			kept = append(kept, h)
		}
	}
	return kept, nil
}

// Hidden returns, per item type id, the custom field keys whose values the
// caller may not see or change.
func (c *Caller) Hidden(ctx context.Context, db identity.DB) (map[string]map[string]bool, error) {
	if c.hidden == nil {
		h, err := authz.HiddenFields(ctx, db, c.p)
		if err != nil {
			return nil, err
		}
		c.hidden = h
	}
	return c.hidden, nil
}

// Redact removes custom field values the caller may not see from items.
func (c *Caller) Redact(ctx context.Context, db identity.DB, list []Item) error {
	hidden, err := c.Hidden(ctx, db)
	if err != nil {
		return err
	}
	for i := range list {
		keys := hidden[list[i].TypeID]
		if len(keys) == 0 || len(list[i].Fields) == 0 {
			continue
		}
		kept := map[string]any{}
		for k, v := range list[i].Fields {
			if !keys[k] {
				kept[k] = v
			}
		}
		list[i].Fields = kept
	}
	return nil
}

func (c *Caller) checkFields(ctx context.Context, db identity.DB, typeID string, fields map[string]json.RawMessage) error {
	if len(fields) == 0 {
		return nil
	}
	hidden, err := c.Hidden(ctx, db)
	if err != nil {
		return err
	}
	for k := range fields {
		if hidden[typeID][k] {
			return fmt.Errorf("%w: you cannot change the field %q", identity.ErrInvalid, k)
		}
	}
	return nil
}

func spaceKeyOf(ctx context.Context, db identity.DB, spaceID string) string {
	var key string
	_ = db.QueryRow(ctx, `SELECT key FROM spaces WHERE id = $1`, spaceID).Scan(&key)
	return key
}

// Link links the item to another item the caller may see. A target the
// caller may not see is reported as not found (identity.ErrInvalid).
func (o Opened) Link(ctx context.Context, db identity.DB, linkType, targetKey string) (string, error) {
	if !o.CanEdit() {
		return "", readOnly(o.Item.SpaceKey)
	}
	target, err := o.c.Open(ctx, db, strings.TrimSpace(targetKey))
	if errors.Is(err, identity.ErrNotFound) {
		return "", fmt.Errorf("%w: item %s not found", identity.ErrInvalid, targetKey)
	}
	if err != nil {
		return "", err
	}
	return AddLink(ctx, db, o.Item, target.Item, linkType, o.c.p.User.ID)
}

// Unlink removes one of the item's links.
func (o Opened) Unlink(ctx context.Context, db identity.DB, linkID string) error {
	if !o.CanEdit() {
		return readOnly(o.Item.SpaceKey)
	}
	return RemoveLink(ctx, db, o.Item, linkID)
}
