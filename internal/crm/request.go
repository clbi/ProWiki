package crm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/jackc/pgx/v5"
)

// Erase erases a contact's personal data under a case reference, acting as
// p. When requestItem names an item, such as a data subject request in a
// PIMS space, p must be able to edit it, the erasure links to it and the
// item gets a comment saying what was erased (without naming the person).
// Run it inside one transaction so the erasure and the comment land together.
//
// The caller checks that p may erase in the space (authz.CRMErase).
func Erase(ctx context.Context, tx pgx.Tx, p auth.Principal, spaceID, spaceKey, contactID, caseReference, requestItem string) (Erasure, error) {
	var req *items.Opened
	if key := strings.ToUpper(strings.TrimSpace(requestItem)); key != "" {
		o, err := items.As(p).Open(ctx, tx, key)
		if errors.Is(err, identity.ErrNotFound) {
			return Erasure{}, fmt.Errorf("%w: request item %s not found", identity.ErrInvalid, key)
		}
		if err != nil {
			return Erasure{}, err
		}
		if !o.CanEdit() {
			return Erasure{}, fmt.Errorf("%w: you cannot edit %s", authz.ErrDenied, key)
		}
		req = &o
	}
	input := ErasureInput{CaseReference: caseReference}
	if req != nil {
		input.RequestItemID = req.Item.ID
	}
	e, err := EraseContact(ctx, tx, spaceID, contactID, input, p.User.ID)
	if err != nil || req == nil {
		return e, err
	}
	_, err = req.Comment(ctx, tx, erasureComment(spaceKey, e))
	return e, err
}

// erasureComment is the note left on the request item. It names the case
// and the counts, never the person.
func erasureComment(spaceKey string, e Erasure) json.RawMessage {
	lines := []string{
		fmt.Sprintf("Personal data erased from the CRM in %s (case %s).", spaceKey, e.CaseReference),
		fmt.Sprintf("The contact was deleted with %d activities only about them. %d links from deals and shared activities were removed, "+
			"%d texts had the name, email or phone blanked and %d audit entries were redacted.",
			e.ActivitiesDeleted, e.LinksRemoved, e.TextsScrubbed, e.AuditEntriesRedacted),
	}
	var paras []any
	for _, l := range lines {
		paras = append(paras, map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": l}}})
	}
	b, _ := json.Marshal(map[string]any{"type": "doc", "content": paras})
	return b
}
