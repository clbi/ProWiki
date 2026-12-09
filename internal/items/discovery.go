package items

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
)

// actorID returns the user id of the actor in ctx, or "" for system actors.
func actorID(ctx context.Context) string {
	if a, ok := audit.ActorFrom(ctx); ok && a.ID != nil {
		return *a.ID
	}
	return ""
}

// createFollowUps creates the linked items that yes/no fields ask for when
// they change to yes, such as a DPIA task when an idea processes personal
// data (spec 5.1, compliance screening). prev is nil for a new item.
func createFollowUps(ctx context.Context, db identity.DB, typ ItemType, it Item, prev map[string]any, reporterID string) error {
	for _, f := range typ.Fields {
		if f.Type != "yes_no" || f.CreatesType == "" || it.Fields[f.Key] != true || prev[f.Key] == true {
			continue
		}
		title := strings.NewReplacer("{{title}}", it.Title, "{{key}}", it.Key).Replace(f.CreatesTitle)
		if len(title) > 500 {
			title = title[:500]
		}
		ctxDeeper := WithDepth(ctx, Depth(ctx)+1)
		if Depth(ctx) >= MaxDepth {
			continue
		}
		created, err := Create(ctxDeeper, db, it.SpaceID, reporterID, New{Type: f.CreatesType, Title: title, Priority: it.Priority})
		if err != nil {
			return fmt.Errorf("create follow-up for %q: %w", f.Name, err)
		}
		if _, err := AddLink(ctx, db, created, it, "relates_to", reporterID); err != nil {
			return err
		}
	}
	return nil
}

// Promote turns an idea into a delivery item of another type, such as an
// epic (spec 5.1), in the space with id toSpaceID ("" is the idea's own
// space; ideas spaces promote to a product space). The new item gets the
// idea's title, description, priority and labels, copies of its links, and
// an "implements" link to the idea. When the idea's workflow has a status
// named "Promoted", the idea moves there, and promotion is allowed only
// where that move is.
func Promote(ctx context.Context, db identity.DB, id, toSpaceID, toType string, role authz.Role) (Item, error) {
	idea, err := Get(ctx, db, id)
	if err != nil {
		return Item{}, err
	}
	if idea.PromotedToKey != nil {
		return Item{}, fmt.Errorf("%w: %s was already promoted to %s", identity.ErrConflict, idea.Key, *idea.PromotedToKey)
	}
	if toType == "" {
		toType = "epic"
	}
	if toSpaceID == "" {
		toSpaceID = idea.SpaceID
	}
	target, err := GetType(ctx, db, toSpaceID, toType)
	if err != nil {
		if toSpaceID == idea.SpaceID {
			return Item{}, fmt.Errorf("%w: this space has no item type %q; choose a space to promote to", identity.ErrInvalid, toType)
		}
		return Item{}, fmt.Errorf("%w: unknown item type %q", identity.ErrInvalid, toType)
	}
	if target.ID == idea.TypeID {
		return Item{}, fmt.Errorf("%w: choose another type than %s", identity.ErrInvalid, idea.TypeName)
	}
	// When the workflow has a Promoted status, the idea must be able to move
	// there now (for example only from Approved).
	wf, err := workflowFor(ctx, db, idea.TypeID)
	if err != nil {
		return Item{}, err
	}
	promoted := ""
	for _, s := range wf.Statuses {
		if strings.EqualFold(s.Name, "Promoted") {
			promoted = s.Name
		}
	}
	if promoted != "" {
		tr, ok := wf.Allowed(idea.StatusName, promoted)
		if !ok {
			return Item{}, fmt.Errorf("%w: %s cannot be promoted from %s", identity.ErrInvalid, idea.Key, idea.StatusName)
		}
		if missing := missingForTransition(idea, tr.RequiredFields); len(missing) > 0 {
			return Item{}, fmt.Errorf("%w: fill in %s before promoting", identity.ErrInvalid, strings.Join(missing, ", "))
		}
	}
	who := actorID(ctx)
	desc := idea.Description
	if string(desc) == "null" {
		desc = nil
	}
	created, err := Create(ctx, db, toSpaceID, who, New{
		Type: target.Key, Title: idea.Title, Description: json.RawMessage(desc),
		Priority: idea.Priority, Labels: idea.Labels,
	})
	if err != nil {
		return Item{}, err
	}
	// Copy the idea's links (evidence, research, related work) to the new item.
	if _, err := db.Exec(ctx, `
		INSERT INTO item_links (source_id, target_id, type, created_by)
		SELECT CASE WHEN source_id = $1 THEN $2 ELSE source_id END,
		       CASE WHEN target_id = $1 THEN $2 ELSE target_id END, type, NULLIF($3, '')::uuid
		FROM item_links WHERE (source_id = $1 OR target_id = $1)
		ON CONFLICT DO NOTHING`, idea.ID, created.ID, who); err != nil {
		return Item{}, err
	}
	if _, err := AddLink(ctx, db, created, idea, "implements", who); err != nil {
		return Item{}, err
	}
	if _, err := db.Exec(ctx, `UPDATE items SET promoted_to = $2, version = version + 1, updated_at = now() WHERE id = $1`, idea.ID, created.ID); err != nil {
		return Item{}, err
	}
	if err := addHistory(ctx, db, idea.ID, []Change{{Field: "promoted", To: created.Key}}); err != nil {
		return Item{}, err
	}
	if promoted != "" {
		if _, err := Move(ctx, db, idea.ID, promoted, role); err != nil {
			return Item{}, err
		}
	}
	if err := audit.Record(ctx, db, audit.Entry{Action: "item.promote", ObjectType: "item", ObjectID: idea.ID, SpaceID: &idea.SpaceID,
		Metadata: map[string]any{"key": idea.Key, "to": created.Key}}); err != nil {
		return Item{}, err
	}
	return Get(ctx, db, created.ID)
}
