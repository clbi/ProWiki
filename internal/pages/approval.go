package pages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/notify"
)

// Page approval (backlog G-12): on a page that requires approval, saving
// creates a draft. An approver who is not the author approves it, which
// publishes it as a new version, or sends it back with a comment.

// ErrSelfApproval is returned when the author of a draft tries to approve it.
var ErrSelfApproval = fmt.Errorf("%w: you cannot approve your own changes", identity.ErrInvalid)

// Draft is a page's unpublished changes.
type Draft struct {
	Title           string          `json:"title"`
	Body            json.RawMessage `json:"body,omitempty"`
	Text            string          `json:"-"`
	AuthorID        *string         `json:"authorId"`
	AuthorName      string          `json:"authorName"`
	BaseVersion     int             `json:"baseVersion"`
	State           string          `json:"state"`
	DecidedByName   string          `json:"decidedByName"`
	DecisionComment string          `json:"decisionComment"`
	SubmittedAt     time.Time       `json:"submittedAt"`
	DecidedAt       *time.Time      `json:"decidedAt"`
}

// Approval is a page's approval settings and draft.
type Approval struct {
	Required  bool        `json:"required"`
	Approvers []Principal `json:"approvers"`
	Draft     *Draft      `json:"draft"`
}

// GetApproval returns the approval settings and the draft, without its body.
func GetApproval(ctx context.Context, db identity.DB, pg Page) (Approval, error) {
	a := Approval{Approvers: []Principal{}}
	if err := db.QueryRow(ctx, `SELECT requires_approval FROM pages WHERE id = $1`, pg.ID).Scan(&a.Required); err != nil {
		return a, err
	}
	rows, err := db.Query(ctx, `
		SELECT a.principal_type, a.principal_id, coalesce(u.display_name, g.name, '(deleted)')
		FROM page_approvers a
		LEFT JOIN users u ON a.principal_type = 'user' AND u.id = a.principal_id
		LEFT JOIN groups g ON a.principal_type = 'group' AND g.id = a.principal_id
		WHERE a.page_id = $1 ORDER BY a.principal_type DESC, 3`, pg.ID)
	if err != nil {
		return a, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Principal, error) {
		var p Principal
		return p, r.Scan(&p.Type, &p.ID, &p.Name)
	})
	if err != nil {
		return a, err
	}
	a.Approvers = append(a.Approvers, list...)
	d, err := GetDraft(ctx, db, pg.ID)
	if err == nil {
		d.Body = nil
		a.Draft = &d
	} else if !errors.Is(err, identity.ErrNotFound) {
		return a, err
	}
	return a, nil
}

// GetDraft returns a page's draft with its content.
func GetDraft(ctx context.Context, db identity.DB, pageID string) (Draft, error) {
	var d Draft
	err := db.QueryRow(ctx, `
		SELECT d.title, d.body, d.body_text, d.author_id, coalesce(a.display_name, ''), d.base_version, d.state,
			coalesce(x.display_name, ''), d.decision_comment, d.submitted_at, d.decided_at
		FROM page_drafts d LEFT JOIN users a ON a.id = d.author_id LEFT JOIN users x ON x.id = d.decided_by
		WHERE d.page_id = $1`, pageID).
		Scan(&d.Title, &d.Body, &d.Text, &d.AuthorID, &d.AuthorName, &d.BaseVersion, &d.State, &d.DecidedByName, &d.DecisionComment,
			&d.SubmittedAt, &d.DecidedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, identity.ErrNotFound
	}
	return d, err
}

// SetApproval turns approval on or off and sets the approvers. Turning it
// off with a draft waiting keeps the draft, so its author can still publish
// it by saving again.
func SetApproval(ctx context.Context, db identity.DB, pg Page, required bool, approvers []Principal) error {
	before, err := GetApproval(ctx, db, pg)
	if err != nil {
		return err
	}
	if len(approvers) > 20 {
		return fmt.Errorf("%w: at most 20 approvers", identity.ErrInvalid)
	}
	if _, err := db.Exec(ctx, `UPDATE pages SET requires_approval = $2 WHERE id = $1`, pg.ID, required); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `DELETE FROM page_approvers WHERE page_id = $1`, pg.ID); err != nil {
		return err
	}
	for _, p := range approvers {
		if err := CheckPrincipal(ctx, db, p); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, `INSERT INTO page_approvers (page_id, principal_type, principal_id) VALUES ($1, $2, $3)
			ON CONFLICT DO NOTHING`, pg.ID, p.Type, p.ID); err != nil {
			return err
		}
	}
	return audit.Record(ctx, db, audit.Entry{Action: "page.approval_set", ObjectType: "page", ObjectID: pg.ID, SpaceID: &pg.SpaceID,
		Before: map[string]any{"required": before.Required, "approvers": before.Approvers},
		After:  map[string]any{"required": required, "approvers": approvers}})
}

// RequiresApproval reports whether saving the page needs approval.
func RequiresApproval(ctx context.Context, db identity.DB, pageID string) (bool, error) {
	var on bool
	err := db.QueryRow(ctx, `SELECT requires_approval FROM pages WHERE id = $1`, pageID).Scan(&on)
	return on, err
}

// Approvers returns the users who may approve the page's drafts: the listed
// users and members of listed groups, or the space admins when none are
// listed.
func Approvers(ctx context.Context, db identity.DB, pg Page) ([]string, error) {
	rows, err := db.Query(ctx, `
		WITH listed AS (SELECT principal_type, principal_id FROM page_approvers WHERE page_id = $1)
		SELECT id::text FROM (SELECT principal_id AS id FROM listed WHERE principal_type = 'user'
		UNION SELECT gm.user_id FROM group_members gm JOIN listed l ON l.principal_type = 'group' AND l.principal_id = gm.group_id
		UNION SELECT m.principal_id FROM space_members m
			WHERE NOT EXISTS (SELECT 1 FROM listed) AND m.space_id = $2 AND m.role = 'admin' AND m.principal_type = 'user'
		UNION SELECT gm.user_id FROM space_members m JOIN group_members gm ON gm.group_id = m.principal_id
			WHERE NOT EXISTS (SELECT 1 FROM listed) AND m.space_id = $2 AND m.role = 'admin' AND m.principal_type = 'group') q
		WHERE NOT `+authz.UserDeniedSQL("$2", "q.id")+`
		OR EXISTS (SELECT 1 FROM users u WHERE u.id = q.id AND u.global_role IN ('admin', 'superadmin'))`,
		pg.ID, pg.SpaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// CanApprove reports whether the user may approve the page's drafts.
// Global admins always may.
func CanApprove(ctx context.Context, db identity.DB, pg Page, userID string, globalAdmin bool) (bool, error) {
	if globalAdmin {
		return true, nil
	}
	ids, err := Approvers(ctx, db, pg)
	if err != nil {
		return false, err
	}
	for _, id := range ids {
		if id == userID {
			return true, nil
		}
	}
	return false, nil
}

// SubmitDraft saves an edit as the page's draft and asks the approvers to
// review it. The edit must start from the published version.
func SubmitDraft(ctx context.Context, db identity.DB, pg Page, authorID string, e Edit) (Draft, error) {
	title, err := validTitle(e.Title)
	if err != nil {
		return Draft{}, err
	}
	body, text, err := ParseBody(e.Body)
	if err != nil {
		return Draft{}, err
	}
	if e.BaseVersion != pg.Version {
		return Draft{}, ErrVersionConflict
	}
	if _, err := db.Exec(ctx, `
		INSERT INTO page_drafts (page_id, title, body, body_text, author_id, base_version)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (page_id) DO UPDATE SET title = $2, body = $3, body_text = $4, author_id = $5, base_version = $6,
			state = 'pending', decided_by = NULL, decision_comment = '', submitted_at = now(), decided_at = NULL`,
		pg.ID, title, body, text, authorID, pg.Version); err != nil {
		return Draft{}, err
	}
	if _, err := db.Exec(ctx, `UPDATE pages SET status = 'in_review' WHERE id = $1 AND status IN ('', 'draft', 'approved')`, pg.ID); err != nil {
		return Draft{}, err
	}
	approvers, err := Approvers(ctx, db, pg)
	if err != nil {
		return Draft{}, err
	}
	if _, err := send(ctx, db, pg, notify.KindStatus, authorID, "asked you to approve changes to the page", approvers); err != nil {
		return Draft{}, err
	}
	if err := Watch(ctx, db, pg, authorID); err != nil {
		return Draft{}, err
	}
	d, err := GetDraft(ctx, db, pg.ID)
	if err != nil {
		return d, err
	}
	return d, audit.Record(ctx, db, audit.Entry{Action: "page.draft_submitted", ObjectType: "page", ObjectID: pg.ID, SpaceID: &pg.SpaceID,
		After: map[string]any{"title": title, "baseVersion": pg.Version}})
}

// Approve publishes the pending draft as a new version, authored by the
// draft's author and approved by approverID.
func Approve(ctx context.Context, db identity.DB, pg Page, approverID, comment string) (Page, error) {
	d, err := pendingDraft(ctx, db, pg)
	if err != nil {
		return Page{}, err
	}
	if d.AuthorID != nil && *d.AuthorID == approverID {
		return Page{}, ErrSelfApproval
	}
	author := ""
	if d.AuthorID != nil {
		author = *d.AuthorID
	}
	out, err := Update(ctx, db, pg.ID, author, Edit{Title: d.Title, Body: d.Body, BaseVersion: d.BaseVersion})
	if err != nil {
		return Page{}, err
	}
	if _, err := db.Exec(ctx, `UPDATE page_versions SET approved_by = $3, approved_at = now() WHERE page_id = $1 AND version = $2`,
		pg.ID, out.Version, approverID); err != nil {
		return Page{}, err
	}
	if _, err := db.Exec(ctx, `DELETE FROM page_drafts WHERE page_id = $1`, pg.ID); err != nil {
		return Page{}, err
	}
	if _, err := db.Exec(ctx, `UPDATE pages SET status = 'approved' WHERE id = $1 AND status IN ('', 'draft', 'in_review')`, pg.ID); err != nil {
		return Page{}, err
	}
	msg := fmt.Sprintf("approved your changes (version %d)", out.Version)
	if c := strings.TrimSpace(comment); c != "" {
		msg += ": " + c
	}
	if _, err := send(ctx, db, out, notify.KindStatus, approverID, msg, []string{author}); err != nil {
		return Page{}, err
	}
	return out, audit.Record(ctx, db, audit.Entry{Action: "page.approved", ObjectType: "page", ObjectID: pg.ID, SpaceID: &pg.SpaceID,
		After: map[string]any{"version": out.Version, "author": author, "comment": strings.TrimSpace(comment)}})
}

// Reject sends the pending draft back to its author with a comment.
func Reject(ctx context.Context, db identity.DB, pg Page, approverID, comment string) error {
	comment = strings.TrimSpace(comment)
	if comment == "" || len(comment) > 2000 {
		return fmt.Errorf("%w: say what needs to change (up to 2000 characters)", identity.ErrInvalid)
	}
	d, err := pendingDraft(ctx, db, pg)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE page_drafts SET state = 'rejected', decided_by = $2, decision_comment = $3, decided_at = now()
		WHERE page_id = $1`, pg.ID, approverID, comment); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE pages SET status = 'draft' WHERE id = $1 AND status = 'in_review'`, pg.ID); err != nil {
		return err
	}
	var author []string
	if d.AuthorID != nil {
		author = []string{*d.AuthorID}
	}
	if _, err := send(ctx, db, pg, notify.KindStatus, approverID, "sent your changes back: "+comment, author); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "page.rejected", ObjectType: "page", ObjectID: pg.ID, SpaceID: &pg.SpaceID,
		After: map[string]any{"comment": comment}})
}

// DiscardDraft deletes the page's draft.
func DiscardDraft(ctx context.Context, db identity.DB, pg Page) error {
	tag, err := db.Exec(ctx, `DELETE FROM page_drafts WHERE page_id = $1`, pg.ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return identity.ErrNotFound
	}
	if _, err := db.Exec(ctx, `UPDATE pages SET status = 'approved' WHERE id = $1 AND status = 'in_review' AND current_version > 1`, pg.ID); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "page.draft_discarded", ObjectType: "page", ObjectID: pg.ID, SpaceID: &pg.SpaceID})
}

func pendingDraft(ctx context.Context, db identity.DB, pg Page) (Draft, error) {
	d, err := GetDraft(ctx, db, pg.ID)
	if errors.Is(err, identity.ErrNotFound) {
		return d, fmt.Errorf("%w: there are no changes waiting for approval", identity.ErrConflict)
	}
	if err != nil {
		return d, err
	}
	if d.State != "pending" {
		return d, fmt.Errorf("%w: these changes were sent back to the author", identity.ErrConflict)
	}
	if d.BaseVersion != pg.Version {
		return d, ErrVersionConflict
	}
	return d, nil
}

// PendingApproval is a draft the user may approve.
type PendingApproval struct {
	PageID      string    `json:"pageId"`
	Title       string    `json:"title"`
	SpaceKey    string    `json:"spaceKey"`
	AuthorName  string    `json:"authorName"`
	SubmittedAt time.Time `json:"submittedAt"`
}

// PendingApprovals lists the changes waiting for p's approval: pending
// drafts on pages p can see, written by someone else, that p may approve,
// oldest first.
func PendingApprovals(ctx context.Context, db identity.DB, p auth.Principal) ([]PendingApproval, error) {
	rows, err := db.Query(ctx, `SELECT page_id::text FROM page_drafts WHERE state = 'pending'`)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	visible, err := authz.VisiblePages(ctx, db, p, ids)
	if err != nil {
		return nil, err
	}
	var seen []string
	for _, id := range ids {
		if visible[id] {
			seen = append(seen, id)
		}
	}
	return PendingFor(ctx, db, seen, p.User.ID, p.User.IsAdmin())
}

// PendingFor lists pending drafts on the given pages that the user did not
// write and may approve, oldest first.
func PendingFor(ctx context.Context, db identity.DB, pageIDs []string, userID string, globalAdmin bool) ([]PendingApproval, error) {
	rows, err := db.Query(ctx, `
		SELECT p.id, p.space_id, d.title, s.key, coalesce(u.display_name, ''), d.submitted_at
		FROM page_drafts d JOIN pages p ON p.id = d.page_id JOIN spaces s ON s.id = p.space_id
		LEFT JOIN users u ON u.id = d.author_id
		WHERE d.state = 'pending' AND p.deleted_at IS NULL AND `+authz.ActiveSpace("s")+` AND p.id = ANY($1) AND d.author_id IS DISTINCT FROM $2::uuid
		ORDER BY d.submitted_at`, pageIDs, userID)
	if err != nil {
		return nil, err
	}
	type row struct {
		PendingApproval
		spaceID string
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.PageID, &x.spaceID, &x.Title, &x.SpaceKey, &x.AuthorName, &x.SubmittedAt)
	})
	if err != nil {
		return nil, err
	}
	out := []PendingApproval{}
	for _, x := range list {
		ok, err := CanApprove(ctx, db, Page{ID: x.PageID, SpaceID: x.spaceID}, userID, globalAdmin)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, x.PendingApproval)
		}
	}
	return out, nil
}
