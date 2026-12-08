package spaces

import (
	"context"
	"errors"
	"fmt"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
)

// ErrArchived is returned when a change is refused only because the space
// is archived. It is also an authz.ErrDenied, so callers that do not care
// about the reason show it as a refusal.
var ErrArchived = errors.New("archived")

// ArchivedError is the ErrArchived for one space, with the message to show.
type ArchivedError struct{ Key string }

func (e ArchivedError) Error() string {
	return e.Key + " is archived and read-only; restore it to make changes"
}

func (e ArchivedError) Is(target error) bool {
	return target == ErrArchived || target == authz.ErrDenied
}

// Access is what one principal may do with spaces. Everything that opens a
// space on someone's behalf (REST handlers, AI tools, exports) goes through
// it, so the rules for viewing, changing, archiving and deleting a space
// live in one place.
type Access struct{ p auth.Principal }

// As returns the space access of p.
func As(p auth.Principal) Access { return Access{p: p} }

// Opened is a space opened by a principal who may view it, with what they
// may do there.
type Opened struct {
	Space
	// Role is the principal's effective role: at most viewer while the
	// space is archived.
	Role authz.Role `json:"myRole"`
	// CanArchive is true for space admins and global admins, who may
	// archive and restore the space even while it is read-only.
	CanArchive bool `json:"canArchive"`
	// CanDelete is true for superadmins, who may delete the space for good.
	CanDelete bool `json:"canDelete"`

	member authz.Role
	p      auth.Principal
}

// Open returns the space with key. Spaces the principal may not view are
// reported as authz.ErrForbidden, which callers show as not found.
func (a Access) Open(ctx context.Context, db identity.DB, key string) (Opened, error) {
	s, err := GetByKey(ctx, db, key)
	if err != nil {
		return Opened{}, err
	}
	return a.open(ctx, db, s)
}

// OpenID is Open for a space id.
func (a Access) OpenID(ctx context.Context, db identity.DB, id string) (Opened, error) {
	s, err := scan(db.QueryRow(ctx, `SELECT `+columns+` FROM spaces WHERE id::text = $1`, id))
	if err != nil {
		return Opened{}, err
	}
	return a.open(ctx, db, s)
}

// Wrap opens a space the caller has already loaded, such as one from a list.
func (a Access) Wrap(ctx context.Context, db identity.DB, s Space) (Opened, error) {
	return a.open(ctx, db, s)
}

func (a Access) open(ctx context.Context, db identity.DB, s Space) (Opened, error) {
	member, archived, err := authz.MemberRole(ctx, db, a.p, s.ID)
	if err != nil {
		return Opened{}, err
	}
	o := Opened{Space: s, member: member, p: a.p}
	o.Role = readOnly(member, archived)
	if !o.Role.Allows(authz.ViewSpace) {
		return Opened{}, authz.ErrForbidden
	}
	o.CanArchive = member == authz.RoleAdmin && !a.p.ReadOnly
	o.CanDelete = a.p.User.IsSuperadmin() && !a.p.ReadOnly
	return o, nil
}

func readOnly(r authz.Role, archived bool) authz.Role {
	if archived && r > authz.RoleViewer {
		return authz.RoleViewer
	}
	return r
}

// Require returns an error unless the principal may do action here:
// ErrArchived when only the archive stands in the way, otherwise
// authz.ErrDenied.
func (o Opened) Require(action authz.Action) error {
	if o.Role.Allows(action) {
		return nil
	}
	if o.ArchivedAt != nil && o.member.Allows(action) {
		return ArchivedError{o.Key}
	}
	return fmt.Errorf("%w: you do not have permission to do this in %s", authz.ErrDenied, o.Key)
}

// RequireCRM returns an error unless the space is a CRM space and the
// principal may do action in its CRM. Other spaces have no CRM and are
// reported as not found.
func (o Opened) RequireCRM(action authz.CRMAction) error {
	if o.Type != authz.CRMSpaceType {
		return identity.ErrNotFound
	}
	err := authz.RequireCRM(o.Role, action)
	if err != nil && o.ArchivedAt != nil && authz.RequireCRM(o.member, action) == nil {
		return ArchivedError{o.Key}
	}
	return err
}

// Archive makes the space read-only and hides it from lists.
func (o Opened) Archive(ctx context.Context, db identity.DB) (Opened, error) {
	return o.setArchived(ctx, db, Archive)
}

// Unarchive restores an archived space.
func (o Opened) Unarchive(ctx context.Context, db identity.DB) (Opened, error) {
	return o.setArchived(ctx, db, Unarchive)
}

func (o Opened) setArchived(ctx context.Context, db identity.DB, change func(context.Context, identity.DB, Space) (Space, error)) (Opened, error) {
	if !o.CanArchive {
		return o, fmt.Errorf("%w: only space admins can archive or restore %s", authz.ErrDenied, o.Key)
	}
	s, err := change(ctx, db, o.Space)
	if err != nil {
		return o, err
	}
	o.Space = s
	o.Role = readOnly(o.member, s.ArchivedAt != nil)
	return o, nil
}

// RequireDelete returns authz.ErrDenied unless the principal may delete
// the space.
func (o Opened) RequireDelete() error {
	if !o.CanDelete {
		return fmt.Errorf("%w: only superadmins can delete spaces, and not with a read-only token", authz.ErrDenied)
	}
	return nil
}

// Contents counts what the space holds, for the delete dialog. Only those
// who may delete the space see it.
func (o Opened) Contents(ctx context.Context, db identity.DB) (Contents, error) {
	if err := o.RequireDelete(); err != nil {
		return Contents{}, err
	}
	return Count(ctx, db, o.ID)
}

// Delete removes the space and everything in it for good; confirm must
// repeat the key. It returns the stored files to purge once the
// transaction commits.
func (o Opened) Delete(ctx context.Context, db identity.DB, confirm string) ([]attachments.Object, error) {
	if err := o.RequireDelete(); err != nil {
		return nil, err
	}
	return Delete(ctx, db, o.Space, confirm)
}
