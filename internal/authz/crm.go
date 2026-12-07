package authz

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/identity"
)

// The sales CRM has its own access list (crm_access), separate from
// spaces. Nobody, admins included, reaches it until a superadmin grants
// them a CRM role. AI clients act as their user, so they reach the CRM
// only through that user's role.

// CRM roles, from least to most.
const (
	// CRMViewer reads everything in the CRM.
	CRMViewer = "viewer"
	// CRMEditor also adds and changes organizations, contacts, deals and
	// activities, and deletes activities.
	CRMEditor = "editor"
	// CRMManager also deletes organizations, contacts and deals and
	// changes the pipeline stages.
	CRMManager = "manager"
)

// CRMAction is something a person does in the CRM.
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
)

// crmMinRole is the CRM permission matrix: the lowest role for each action.
var crmMinRole = map[CRMAction]string{
	CRMView:     CRMViewer,
	CRMEdit:     CRMEditor,
	CRMDelete:   CRMManager,
	CRMPipeline: CRMManager,
}

// ValidCRMRole reports whether r is a CRM role.
func ValidCRMRole(r string) bool { return crmRank(r) > 0 }

// CRMAllows reports whether a person with the CRM role may do the action.
// An empty role is no access.
func CRMAllows(role string, a CRMAction) bool {
	min, ok := crmMinRole[a]
	return ok && crmRank(role) > 0 && crmRank(role) >= crmRank(min)
}

func crmRank(r string) int {
	switch r {
	case CRMViewer:
		return 1
	case CRMEditor:
		return 2
	case CRMManager:
		return 3
	}
	return 0
}

// CRMRole returns the principal's CRM role, or "" when they have none.
// Disabled users have none.
func CRMRole(ctx context.Context, db identity.DB, p auth.Principal) (string, error) {
	if p.User.ID == "" {
		return "", nil
	}
	var role string
	err := db.QueryRow(ctx, `SELECT a.role FROM crm_access a JOIN users u ON u.id = a.user_id
		WHERE a.user_id = $1 AND u.status = 'active'`, p.User.ID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return role, err
}

// RequireCRM returns nil when the principal may do the action in the CRM,
// and otherwise an ErrDenied that says why.
func RequireCRM(ctx context.Context, db identity.DB, p auth.Principal, a CRMAction) error {
	role, err := CRMRole(ctx, db, p)
	if err != nil {
		return err
	}
	switch {
	case CRMAllows(role, a):
		return nil
	case role == "":
		return fmt.Errorf("%w: CRM access required; a superadmin grants it", ErrDenied)
	default:
		return fmt.Errorf("%w: your CRM role does not allow this", ErrDenied)
	}
}
