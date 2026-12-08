package controls

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/recurrences"
)

// A Caller is a person working with controls. Its methods apply the space
// roles (ADR 0004) and keep scheduled control tests in step with the
// control. REST handlers and MCP go through it.
type Caller struct {
	p auth.Principal
}

// As returns the Caller for a principal.
func As(p auth.Principal) *Caller { return &Caller{p: p} }

// Opened is a control the caller may see, with their role in its space.
type Opened struct {
	Control
	Role authz.Role
	c    *Caller
}

// CanEdit reports whether the caller may change the control.
func (o Opened) CanEdit() bool { return o.Role.Allows(authz.EditContent) }

func denied(spaceKey string) error {
	return fmt.Errorf("%w: you do not have permission to change controls in %s", authz.ErrDenied, spaceKey)
}

// Open finds a control by id. Controls in spaces the caller may not see
// are identity.ErrNotFound.
func (c *Caller) Open(ctx context.Context, db identity.DB, id string) (Opened, error) {
	ctl, err := Get(ctx, db, id)
	if err != nil {
		return Opened{}, err
	}
	role, err := authz.SpaceRole(ctx, db, c.p, ctl.SpaceID)
	if err != nil {
		return Opened{}, err
	}
	if !role.Allows(authz.ViewSpace) {
		return Opened{}, identity.ErrNotFound
	}
	return Opened{Control: ctl, Role: role, c: c}, nil
}

// Create adds a control to a space and schedules its tests if asked.
func (c *Caller) Create(ctx context.Context, tx pgx.Tx, spaceID string, in Input, today time.Time) (Control, error) {
	role, err := authz.SpaceRole(ctx, tx, c.p, spaceID)
	if err != nil {
		return Control{}, err
	}
	if !role.Allows(authz.ViewSpace) {
		return Control{}, identity.ErrNotFound
	}
	if !role.Allows(authz.EditContent) {
		var key string
		_ = tx.QueryRow(ctx, `SELECT key FROM spaces WHERE id = $1`, spaceID).Scan(&key)
		return Control{}, denied(key)
	}
	ctl, err := Create(ctx, tx, spaceID, c.p.User.ID, in)
	if err != nil {
		return Control{}, err
	}
	if err := recurrences.SyncControlTests(ctx, tx, ctl.ID, in.ScheduleTests, c.p.User.ID, today); err != nil {
		return Control{}, err
	}
	return Get(ctx, tx, ctl.ID)
}

// Update replaces the control's attributes and requirement mapping.
func (o Opened) Update(ctx context.Context, tx pgx.Tx, in Input, today time.Time) (Control, error) {
	if !o.CanEdit() {
		return Control{}, denied(o.SpaceKey)
	}
	if _, err := Update(ctx, tx, o.Control, in); err != nil {
		return Control{}, err
	}
	if err := recurrences.SyncControlTests(ctx, tx, o.ID, in.ScheduleTests, o.c.p.User.ID, today); err != nil {
		return Control{}, err
	}
	return Get(ctx, tx, o.ID)
}

// Patch is a partial update of a control: keys of Input that are present
// replace the current values (a JSON null clears the owner, test frequency
// or last tested date), and addRequirementIds and removeRequirementIds
// change the requirement mapping without replacing it.
type Patch map[string]json.RawMessage

// Patch changes only what the patch names.
func (o Opened) Patch(ctx context.Context, tx pgx.Tx, patch Patch, today time.Time) (Control, Input, error) {
	in := InputOf(o.Control)
	var add, remove []string
	rest := map[string]json.RawMessage{}
	for k, v := range patch {
		var err error
		switch k {
		case "addRequirementIds":
			err = json.Unmarshal(v, &add)
		case "removeRequirementIds":
			err = json.Unmarshal(v, &remove)
		default:
			rest[k] = v
		}
		if err != nil {
			return Control{}, in, fmt.Errorf("%w: %s must be a list of requirement ids", identity.ErrInvalid, k)
		}
	}
	raw, _ := json.Marshal(rest)
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return Control{}, in, fmt.Errorf("%w: %v", identity.ErrInvalid, err)
	}
	if _, ok := rest["requirementIds"]; ok && (len(add) > 0 || len(remove) > 0) {
		return Control{}, in, fmt.Errorf("%w: use either requirementIds or addRequirementIds and removeRequirementIds", identity.ErrInvalid)
	}
	in.RequirementIDs = slices.DeleteFunc(in.RequirementIDs, func(id string) bool { return slices.Contains(remove, id) })
	for _, id := range add {
		if !slices.Contains(in.RequirementIDs, id) {
			in.RequirementIDs = append(in.RequirementIDs, id)
		}
	}
	ctl, err := o.Update(ctx, tx, in, today)
	return ctl, in, err
}

// InputOf is the input that would save c unchanged.
func InputOf(c Control) Input {
	in := Input{Ref: c.Ref, Title: c.Title, Description: c.Description, Status: c.Status, Effectiveness: c.Effectiveness,
		TestFrequencyMonths: c.TestFrequencyMonths, LastTestedAt: c.LastTestedAt, Evidence: c.Evidence,
		EvidenceFrequencyMonths: c.EvidenceFrequencyMonths, LastEvidenceAt: c.LastEvidenceAt,
		ScheduleTests: c.TestsScheduled, RequirementIDs: []string{}}
	if c.Owner != nil {
		in.OwnerID = &c.Owner.ID
	}
	for _, r := range c.Requirements {
		in.RequirementIDs = append(in.RequirementIDs, r.ID)
	}
	return in
}

// Delete removes the control. It returns its evidence files kept outside
// Postgres, to purge after commit.
func (o Opened) Delete(ctx context.Context, tx pgx.Tx) ([]attachments.Object, error) {
	if !o.CanEdit() {
		return nil, denied(o.SpaceKey)
	}
	return Delete(ctx, tx, o.Control)
}

// Link links the control to an item (by key) or a page the caller may see.
// A target the caller may not see is reported as not found.
func (o Opened) Link(ctx context.Context, tx pgx.Tx, kind, itemKey, pageID string) error {
	if !o.CanEdit() {
		return denied(o.SpaceKey)
	}
	var itemID, page *string
	switch {
	case itemKey != "" && pageID == "":
		it, err := items.As(o.c.p).Open(ctx, tx, strings.ToUpper(strings.TrimSpace(itemKey)))
		if errors.Is(err, identity.ErrNotFound) {
			return fmt.Errorf("%w: item %s not found", identity.ErrInvalid, itemKey)
		}
		if err != nil {
			return err
		}
		itemID = &it.Item.ID
	case pageID != "" && itemKey == "":
		access, err := authz.PageAccessFor(ctx, tx, o.c.p, pageID)
		if err != nil && !errors.Is(err, identity.ErrNotFound) {
			return err
		}
		if err != nil || !access.CanView {
			return fmt.Errorf("%w: page not found", identity.ErrInvalid)
		}
		page = &pageID
	default:
		return fmt.Errorf("%w: give either an item key or a page id", identity.ErrInvalid)
	}
	return AddLink(ctx, tx, o.Control, kind, itemID, page, o.c.p.User.ID)
}

// Unlink removes one of the control's links.
func (o Opened) Unlink(ctx context.Context, tx pgx.Tx, linkID string) error {
	if !o.CanEdit() {
		return denied(o.SpaceKey)
	}
	return RemoveLink(ctx, tx, o.Control, linkID)
}

// VisibleLinks drops links to items and pages the caller cannot see.
func (c *Caller) VisibleLinks(ctx context.Context, db identity.DB, list []Control) error {
	roles := map[string]bool{}
	var pageIDs, itemIDs []string
	for _, ctl := range list {
		for _, l := range ctl.Links {
			if l.PageID != nil {
				pageIDs = append(pageIDs, *l.PageID)
			}
			if l.ItemID != nil {
				itemIDs = append(itemIDs, *l.ItemID)
			}
			if _, done := roles[l.SpaceID]; !done {
				role, err := authz.SpaceRole(ctx, db, c.p, l.SpaceID)
				if err != nil {
					return err
				}
				roles[l.SpaceID] = role.Allows(authz.ViewSpace)
			}
		}
	}
	pagesOK, err := authz.VisiblePages(ctx, db, c.p, pageIDs)
	if err != nil {
		return err
	}
	itemsOK, err := authz.VisibleItems(ctx, db, c.p, itemIDs)
	if err != nil {
		return err
	}
	for i := range list {
		kept := list[i].Links[:0]
		for _, l := range list[i].Links {
			if roles[l.SpaceID] && (l.PageID == nil || pagesOK[*l.PageID]) && (l.ItemID == nil || itemsOK[*l.ItemID]) {
				kept = append(kept, l)
			}
		}
		list[i].Links = kept
	}
	return nil
}

// RunDueTests creates the control's test items that are already due, so a
// newly scheduled test shows up without waiting for the hourly run. Call
// it after the transaction that scheduled the tests has committed.
func RunDueTests(ctx context.Context, pool *pgxpool.Pool, controlID string, today time.Time) error {
	var id string
	err := pool.QueryRow(ctx, `SELECT id FROM recurrences WHERE control_id = $1 AND active`, controlID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	rec, err := recurrences.Get(ctx, pool, id, today)
	if err != nil {
		return err
	}
	_, err = recurrences.RunNow(ctx, pool, rec, today)
	return err
}
