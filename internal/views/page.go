package views

import (
	"context"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/pages"
)

// PageView is a page as its page shows it.
type PageView struct {
	pages.Page
	SpaceKey   string           `json:"spaceKey"`
	Ancestors  []pages.Crumb    `json:"ancestors"`
	CanEdit    bool             `json:"canEdit"`
	Restricted bool             `json:"restricted"`
	Watching   bool             `json:"watching"`
	Watchers   int              `json:"watchers"`
	Properties pages.Properties `json:"properties"`
	Approval   ApprovalView     `json:"approval"`
}

// ApprovalView is a page's approval policy and draft as p sees them.
type ApprovalView struct {
	pages.Approval
	CanApprove bool `json:"canApprove"`
	CanManage  bool `json:"canManage"`
}

// OpenPage is p's access to page id. A page p may not view is
// authz.ErrForbidden, which callers report as not found.
func OpenPage(ctx context.Context, db identity.DB, p auth.Principal, id string) (authz.PageAccess, error) {
	acc, err := authz.PageAccessFor(ctx, db, p, id)
	if err != nil {
		return acc, err
	}
	if !acc.CanView {
		return acc, authz.ErrForbidden
	}
	return acc, nil
}

// Page is the view of page id, which p can view with access acc.
func Page(ctx context.Context, db identity.DB, p auth.Principal, id string, acc authz.PageAccess) (PageView, error) {
	var v PageView
	pg, err := pages.Get(ctx, db, id)
	if err != nil {
		return v, err
	}
	crumbs, err := pages.Ancestors(ctx, db, id)
	if err != nil {
		return v, err
	}
	var key string
	if err := db.QueryRow(ctx, `SELECT key FROM spaces WHERE id = $1`, pg.SpaceID).Scan(&key); err != nil {
		return v, err
	}
	v = PageView{Page: pg, SpaceKey: key, Ancestors: nonNil(crumbs), CanEdit: acc.CanEdit, Restricted: acc.Restricted}
	if v.Watching, v.Watchers, err = pages.Watching(ctx, db, pg, p.User.ID); err != nil {
		return v, err
	}
	if v.Properties, err = pages.GetProperties(ctx, db, pg.ID); err != nil {
		return v, err
	}
	v.Approval, err = Approval(ctx, db, p, pg, acc)
	return v, err
}

// Approval is pg's approval state as p sees it: only those who can edit
// or approve the page see that a draft exists.
func Approval(ctx context.Context, db identity.DB, p auth.Principal, pg pages.Page, acc authz.PageAccess) (ApprovalView, error) {
	var v ApprovalView
	var err error
	if v.Approval, err = pages.GetApproval(ctx, db, pg); err != nil {
		return v, err
	}
	v.CanManage = acc.CanEdit && (acc.SpaceRole >= authz.RoleAdmin || p.User.IsAdmin())
	if v.CanApprove, err = pages.CanApprove(ctx, db, pg, p.User.ID, p.User.IsAdmin()); err != nil {
		return v, err
	}
	v.CanApprove = v.CanApprove && !acc.Archived // archived spaces are read-only
	if !acc.CanEdit && !v.CanApprove {
		v.Draft = nil
	}
	return v, nil
}
