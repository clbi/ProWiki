package authz

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/identity"
)

// The sales CRM lives in CRM spaces (space type "crm"). Each CRM space has
// its own records, and the space role decides what a person may do there:
// viewers read, editors add and change records, admins also delete records
// and change the pipeline. AI clients act as their user, so they reach a
// CRM space only through that user's role, and only where AI is on.

// CRMSpaceType is the space type that holds a CRM.
const CRMSpaceType = "crm"

// CRMAction is something a person does in a CRM space.
type CRMAction int

const (
	// CRMView reads records, the pipeline and the people with access.
	CRMView CRMAction = iota + 1
	// CRMEdit adds and changes records, and deletes activities.
	CRMEdit
	// CRMDelete deletes organizations, contacts and deals.
	CRMDelete
	// CRMPipeline creates, changes and deletes pipeline stages.
	CRMPipeline
	// CRMErase erases a contact's personal data (GDPR right to erasure)
	// and reads the space's erasure log.
	CRMErase
)

// crmMinRole is the CRM permission matrix: the lowest space role for each
// action.
var crmMinRole = map[CRMAction]Role{
	CRMView:     RoleViewer,
	CRMEdit:     RoleEditor,
	CRMDelete:   RoleAdmin,
	CRMPipeline: RoleAdmin,
	CRMErase:    RoleAdmin,
}

// CRMAllows reports whether a person with the space role may do the action
// in a CRM space.
func CRMAllows(r Role, a CRMAction) bool {
	min, ok := crmMinRole[a]
	return ok && r > RoleNone && r >= min
}

// RequireCRM returns nil when the principal may do the action in the CRM
// space with role r. A role below viewer is ErrForbidden (the space stays
// hidden); otherwise a refusal is an ErrDenied that says why.
func RequireCRM(r Role, a CRMAction) error {
	switch {
	case CRMAllows(r, a):
		return nil
	case !r.Allows(ViewSpace):
		return ErrForbidden
	default:
		return fmt.Errorf("%w: your role in this CRM space does not allow this", ErrDenied)
	}
}

// BestCRMRole returns the principal's highest role in any active CRM space,
// or RoleNone when they reach none. Tool lists use it to decide which CRM
// tools to offer; each call still checks the role in its own space.
func BestCRMRole(ctx context.Context, db identity.DB, p auth.Principal) (Role, error) {
	if p.User.ID == "" {
		return RoleNone, nil
	}
	filter, args := SpaceFilter(p, "s", 1)
	rows, err := db.Query(ctx, `SELECT s.id FROM spaces s WHERE s.type = $1 AND `+ActiveSpace("s")+` AND `+filter,
		append([]any{CRMSpaceType}, args...)...)
	if err != nil {
		return RoleNone, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return RoleNone, err
	}
	best := RoleNone
	for _, id := range ids {
		r, err := SpaceRole(ctx, db, p, id)
		if err != nil {
			return RoleNone, err
		}
		best = max(best, r)
	}
	return best, nil
}
