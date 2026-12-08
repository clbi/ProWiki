// Package authz decides what a principal may do (ADR 0004).
//
// Every permission check in ProWiki goes through this package, so the UI,
// REST API, MCP, AI and search apply the same rules. Handlers must not query
// protected data without it.
package authz

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/identity"
)

// Role is a space role. Higher values include the lower ones.
type Role int

const (
	RoleNone Role = iota
	RoleViewer
	RoleEditor
	RoleAdmin
)

// String returns the role name used in the API and database.
func (r Role) String() string {
	switch r {
	case RoleViewer:
		return "viewer"
	case RoleEditor:
		return "editor"
	case RoleAdmin:
		return "admin"
	default:
		return "none"
	}
}

// MarshalText encodes the role as its name.
func (r Role) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

// ParseRole parses a space role name. "none" is not accepted.
func ParseRole(s string) (Role, error) {
	switch s {
	case "viewer":
		return RoleViewer, nil
	case "editor":
		return RoleEditor, nil
	case "admin":
		return RoleAdmin, nil
	}
	return RoleNone, fmt.Errorf("%w: role must be viewer, editor or admin", identity.ErrInvalid)
}

// Action is something a principal can do in a space.
type Action int

const (
	// ViewSpace allows reading the space, its pages and items.
	ViewSpace Action = iota
	// EditContent allows creating and editing pages and items.
	EditContent
	// AdminSpace allows managing members, settings, workflows and templates.
	AdminSpace
)

// Allows reports whether role r permits action a.
func (r Role) Allows(a Action) bool {
	switch a {
	case ViewSpace:
		return r >= RoleViewer
	case EditContent:
		return r >= RoleEditor
	case AdminSpace:
		return r >= RoleAdmin
	}
	return false
}

// ErrForbidden is returned when the principal lacks permission. Callers
// that must not reveal whether an object exists should map it to 404.
var ErrForbidden = errors.New("forbidden")

// ErrDenied is returned when the principal may see an object but not do
// what they asked. Unlike ErrForbidden it is shown as a refusal (403), with
// the message that wraps it.
var ErrDenied = errors.New("not allowed")

// SpaceRole returns the principal's effective role in a space: global admins
// are admins everywhere; others get the highest role granted to them or to
// one of their groups, unless one of their groups is denied the space, which
// wins over every grant. Archived spaces are read-only, so the role there is
// at most viewer; use MemberRole to manage the archive itself.
func SpaceRole(ctx context.Context, db identity.DB, p auth.Principal, spaceID string) (Role, error) {
	r, archived, err := MemberRole(ctx, db, p, spaceID)
	if archived && r > RoleViewer {
		r = RoleViewer
	}
	return r, err
}

// MemberRole is SpaceRole without the read-only limit of archived spaces,
// and reports whether the space is archived. Only archive management, such
// as restoring a space, and restriction bypass for space admins use it.
func MemberRole(ctx context.Context, db identity.DB, p auth.Principal, spaceID string) (Role, bool, error) {
	var aiOn, archived bool
	err := db.QueryRow(ctx, `SELECT ai_enabled, archived_at IS NOT NULL FROM spaces WHERE id = $1`, spaceID).Scan(&aiOn, &archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return RoleNone, false, nil
	}
	if err != nil {
		return RoleNone, false, err
	}
	if p.AI && !aiOn {
		return RoleNone, archived, nil
	}
	if p.User.IsAdmin() {
		return RoleAdmin, archived, nil
	}
	var denied bool
	if err := db.QueryRow(ctx, `SELECT `+DeniedSQL("$1", "$2"), spaceID, groupIDs(p)).Scan(&denied); err != nil {
		return RoleNone, archived, err
	}
	if denied {
		return RoleNone, archived, nil
	}
	var name *string
	err = db.QueryRow(ctx, `
		SELECT role FROM space_members
		WHERE space_id = $1 AND (
			(principal_type = 'user' AND principal_id = $2) OR
			(principal_type = 'group' AND principal_id = ANY($3::uuid[])))
		ORDER BY CASE role WHEN 'admin' THEN 3 WHEN 'editor' THEN 2 ELSE 1 END DESC
		LIMIT 1`, spaceID, p.User.ID, groupIDs(p)).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return RoleNone, archived, nil
	}
	if err != nil {
		return RoleNone, archived, err
	}
	r, _ := ParseRole(*name)
	return effective(p, r), archived, nil
}

// DeniedSQL returns a SQL condition that is true when one of the groups in
// the uuid[] expression groups is denied the space spaceExpr. A deny wins
// over every grant; global admins are not affected, so callers skip the
// check for them.
func DeniedSQL(spaceExpr, groups string) string {
	return fmt.Sprintf(`EXISTS (SELECT 1 FROM space_denied_groups d WHERE d.space_id = %s AND d.group_id = ANY(%s::uuid[]))`, spaceExpr, groups)
}

// UserDeniedSQL is DeniedSQL for a user given by the uuid expression user,
// for queries that pick recipients such as notifications and approvers.
func UserDeniedSQL(spaceExpr, user string) string {
	return fmt.Sprintf(`EXISTS (SELECT 1 FROM space_denied_groups d JOIN group_members dgm ON dgm.group_id = d.group_id
		WHERE d.space_id = %s AND dgm.user_id = %s)`, spaceExpr, user)
}

// ActiveSpace returns a SQL condition that is true when the space aliased
// as alias is not archived. Lists and search that span spaces add it, so
// archived spaces stay out of the way until someone opens them directly.
func ActiveSpace(alias string) string { return alias + ".archived_at IS NULL" }

// effective applies limits from the credential: read-only tokens never act
// above viewer.
func effective(p auth.Principal, r Role) Role {
	if p.ReadOnly && r > RoleViewer {
		return RoleViewer
	}
	return r
}

// Require returns ErrForbidden unless the principal may do a in the space.
func Require(ctx context.Context, db identity.DB, p auth.Principal, spaceID string, a Action) (Role, error) {
	r, err := SpaceRole(ctx, db, p, spaceID)
	if err != nil {
		return RoleNone, err
	}
	if !r.Allows(a) {
		return r, ErrForbidden
	}
	return r, nil
}

// SpaceFilter returns a SQL condition, with its arguments numbered from
// argOffset+1, that is true for spaces (aliased as alias) the principal may
// view. Use it in list and search queries so hidden spaces are never loaded.
func SpaceFilter(p auth.Principal, alias string, argOffset int) (string, []any) {
	ai := ""
	if p.AI {
		ai = " AND " + alias + ".ai_enabled"
	}
	if p.User.IsAdmin() {
		return "TRUE" + ai, nil
	}
	cond := fmt.Sprintf(`EXISTS (SELECT 1 FROM space_members m WHERE m.space_id = %s.id AND (
		(m.principal_type = 'user' AND m.principal_id = $%d) OR
		(m.principal_type = 'group' AND m.principal_id = ANY($%d::uuid[]))))`, alias, argOffset+1, argOffset+2)
	cond += " AND NOT " + DeniedSQL(alias+".id", fmt.Sprintf("$%d", argOffset+2))
	return cond + ai, []any{p.User.ID, groupIDs(p)}
}

// CanCreateSpace reports whether the principal may create spaces.
func CanCreateSpace(p auth.Principal, membersMayCreate bool) bool {
	if p.ReadOnly {
		return false
	}
	switch p.User.GlobalRole {
	case identity.RoleSuperadmin, identity.RoleAdmin:
		return true
	case identity.RoleMember:
		return membersMayCreate
	}
	return false
}

func groupIDs(p auth.Principal) []string {
	if p.GroupIDs == nil {
		return []string{}
	}
	return p.GroupIDs
}

// MayCreateSpaceType reports whether someone may create a space of the type
// key: superadmins any type, others only types not turned off in the
// system settings (disabled). Existing spaces of a turned-off type are not
// affected.
func MayCreateSpaceType(key string, disabled []string, superadmin bool) bool {
	return superadmin || !slices.Contains(disabled, key)
}
