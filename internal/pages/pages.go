// Package pages stores wiki pages, their versions and restrictions (spec 4.3).
//
// Functions here do not check permissions; callers use package authz first.
package pages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/outbound"
)

// Page is a wiki page with its current content.
type Page struct {
	ID        string          `json:"id"`
	SpaceID   string          `json:"spaceId"`
	ParentID  *string         `json:"parentId"`
	Position  int             `json:"position"`
	Title     string          `json:"title"`
	Body      json.RawMessage `json:"body"`
	BodyText  string          `json:"-"`
	Version   int             `json:"version"`
	Labels    []string        `json:"labels"`
	CreatedBy *string         `json:"createdBy,omitempty"`
	UpdatedBy *string         `json:"updatedBy,omitempty"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

// TreeNode is a page in the navigation tree, without content.
type TreeNode struct {
	ID         string  `json:"id"`
	ParentID   *string `json:"parentId"`
	Position   int     `json:"position"`
	Title      string  `json:"title"`
	CanEdit    bool    `json:"canEdit"`
	Restricted bool    `json:"restricted"`
}

const columns = `id, space_id, parent_id, position, title, body, body_text, current_version, labels, created_by, updated_by, created_at, updated_at`

func scan(row pgx.Row) (Page, error) {
	var p Page
	err := row.Scan(&p.ID, &p.SpaceID, &p.ParentID, &p.Position, &p.Title, &p.Body, &p.BodyText, &p.Version, &p.Labels,
		&p.CreatedBy, &p.UpdatedBy, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, identity.ErrNotFound
	}
	return p, err
}

func validTitle(t string) (string, error) {
	t = strings.TrimSpace(t)
	if t == "" || len(t) > 300 {
		return "", fmt.Errorf("%w: title must be 1 to 300 characters", identity.ErrInvalid)
	}
	return t, nil
}

// Tree returns the pages of a space that the principal can view, ordered
// for display (by parent, then position). role is the principal's space role.
func Tree(ctx context.Context, db identity.DB, p auth.Principal, spaceID string, role authz.Role) ([]TreeNode, error) {
	bypass := role == authz.RoleAdmin
	canEditSpace := role.Allows(authz.EditContent)
	rows, err := db.Query(ctx, `
		WITH RECURSIVE t AS (
			SELECT p.id, p.parent_id, p.position, p.title,
				($4 OR NOT `+authz.BlockedSQL("p.id", "view", "$2", "$3")+`) AS can_view,
				($4 OR NOT `+authz.BlockedSQL("p.id", "edit", "$2", "$3")+`) AS edit_ok,
				EXISTS (SELECT 1 FROM page_restrictions r WHERE r.page_id = p.id) AS restricted
			FROM pages p WHERE p.space_id = $1 AND p.parent_id IS NULL AND p.deleted_at IS NULL
			UNION ALL
			SELECT c.id, c.parent_id, c.position, c.title,
				t.can_view AND ($4 OR NOT `+authz.BlockedSQL("c.id", "view", "$2", "$3")+`),
				t.edit_ok AND ($4 OR NOT `+authz.BlockedSQL("c.id", "edit", "$2", "$3")+`),
				t.restricted OR EXISTS (SELECT 1 FROM page_restrictions r WHERE r.page_id = c.id)
			FROM pages c JOIN t ON c.parent_id = t.id
			WHERE c.deleted_at IS NULL AND t.can_view
		)
		SELECT id, parent_id, position, title, edit_ok, restricted FROM t WHERE can_view
		ORDER BY parent_id NULLS FIRST, position, lower(title)`,
		spaceID, p.User.ID, groupIDs(p), bypass)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TreeNode, error) {
		var n TreeNode
		var editOK bool
		err := r.Scan(&n.ID, &n.ParentID, &n.Position, &n.Title, &editOK, &n.Restricted)
		n.CanEdit = editOK && canEditSpace
		return n, err
	})
}

// New holds the fields for Create.
type New struct {
	ParentID *string         `json:"parentId"`
	Title    string          `json:"title"`
	Body     json.RawMessage `json:"body"`
	// TemplateID starts the page from a template: its title (unless Title
	// is set), body (unless Body is set) and properties. The template must
	// be built-in, global or from the same space.
	TemplateID string `json:"templateId"`
	// Labels are free-form tags (see CleanLabels).
	Labels []string `json:"labels"`
}

// Create adds a page as the last child of its parent (or last root page).
func Create(ctx context.Context, db identity.DB, spaceID, authorID string, n New) (Page, error) {
	var tmpl *Template
	if n.TemplateID != "" {
		t, err := GetTemplate(ctx, db, n.TemplateID)
		if err != nil || (t.SpaceID != nil && *t.SpaceID != spaceID) {
			return Page{}, fmt.Errorf("%w: unknown template", identity.ErrInvalid)
		}
		var spaceName, userName string
		if err := db.QueryRow(ctx, `SELECT (SELECT name FROM spaces WHERE id = $1), (SELECT display_name FROM users WHERE id = $2)`,
			spaceID, authorID).Scan(&spaceName, &userName); err != nil {
			return Page{}, err
		}
		title, body, err := Instantiate(t, map[string]string{"date": time.Now().Format(time.DateOnly), "user": userName, "space": spaceName})
		if err != nil {
			return Page{}, err
		}
		if strings.TrimSpace(n.Title) == "" {
			n.Title = title
			if strings.TrimSpace(n.Title) == "" {
				n.Title = t.Name
			}
		}
		if len(n.Body) == 0 || string(n.Body) == "null" {
			n.Body = body
		}
		tmpl = &t
	}
	title, err := validTitle(n.Title)
	if err != nil {
		return Page{}, err
	}
	body, text, err := ParseBody(n.Body)
	if err != nil {
		return Page{}, err
	}
	labels, err := CleanLabels(n.Labels)
	if err != nil {
		return Page{}, err
	}
	if n.ParentID != nil {
		if err := checkParent(ctx, db, spaceID, *n.ParentID); err != nil {
			return Page{}, err
		}
	}
	pg, err := scan(db.QueryRow(ctx, `
		INSERT INTO pages (space_id, parent_id, position, title, body, body_text, created_by, updated_by, labels)
		VALUES ($1, $2, (SELECT coalesce(max(position) + 1, 0) FROM pages
			WHERE space_id = $1 AND parent_id IS NOT DISTINCT FROM $2 AND deleted_at IS NULL), $3, $4, $5, $6, $6, $7)
		RETURNING `+columns, spaceID, n.ParentID, title, body, text, authorID, labels))
	if err != nil {
		return Page{}, fmt.Errorf("create page: %w", err)
	}
	if err := insertVersion(ctx, db, pg, authorID); err != nil {
		return Page{}, err
	}
	if tmpl != nil {
		tp := tmpl.Properties
		if _, err := db.Exec(ctx, `UPDATE pages SET owner_id = $2, status = $3, classification = $4, review_interval_months = $5,
			review_date = CASE WHEN $5::int IS NULL THEN NULL ELSE (current_date + make_interval(months => $5::int))::date END,
			properties = $6 WHERE id = $1`, pg.ID, authorID, tp.Status, tp.Classification, tp.ReviewIntervalMonths, tp.Custom); err != nil {
			return Page{}, fmt.Errorf("apply template properties: %w", err)
		}
	}
	if err := emitPage(ctx, db, pg, "page.created"); err != nil {
		return Page{}, err
	}
	if err := onPageSaved(ctx, db, pg, authorID, nil, true); err != nil {
		return Page{}, err
	}
	return pg, audit.Record(ctx, db, audit.Entry{Action: "page.create", ObjectType: "page", ObjectID: pg.ID, SpaceID: &spaceID,
		After: map[string]any{"title": pg.Title, "parentId": pg.ParentID, "templateId": n.TemplateID, "labels": pg.Labels}})
}

// Get returns a page that is not deleted.
func Get(ctx context.Context, db identity.DB, id string) (Page, error) {
	return scan(db.QueryRow(ctx, `SELECT `+columns+` FROM pages WHERE id = $1 AND deleted_at IS NULL`, id))
}

// Crumb is an ancestor in a page's breadcrumb.
type Crumb struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Ancestors returns the page's ancestors from the root down.
func Ancestors(ctx context.Context, db identity.DB, id string) ([]Crumb, error) {
	rows, err := db.Query(ctx, `
		WITH RECURSIVE chain AS (
			SELECT parent_id, 0 AS depth FROM pages WHERE id = $1
			UNION ALL
			SELECT p.parent_id, c.depth + 1 FROM pages p JOIN chain c ON p.id = c.parent_id
		)
		SELECT p.id, p.title FROM chain c JOIN pages p ON p.id = c.parent_id ORDER BY c.depth DESC`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Crumb])
}

// ErrVersionConflict is returned when a page changed since the editor loaded it.
var ErrVersionConflict = fmt.Errorf("%w: the page was changed by someone else; reload to see the latest version", identity.ErrConflict)

// Edit holds the fields for Update.
type Edit struct {
	Title       string          `json:"title"`
	Body        json.RawMessage `json:"body"`
	BaseVersion int             `json:"baseVersion"`
}

// Update saves a new version if the page is still at e.BaseVersion.
func Update(ctx context.Context, db identity.DB, id, authorID string, e Edit) (Page, error) {
	title, err := validTitle(e.Title)
	if err != nil {
		return Page{}, err
	}
	body, text, err := ParseBody(e.Body)
	if err != nil {
		return Page{}, err
	}
	before, err := Get(ctx, db, id)
	if err != nil {
		return Page{}, err
	}
	pg, err := scan(db.QueryRow(ctx, `
		UPDATE pages SET title = $3, body = $4, body_text = $5, current_version = current_version + 1,
			updated_by = $6, updated_at = now()
		WHERE id = $1 AND current_version = $2 AND deleted_at IS NULL
		RETURNING `+columns, id, e.BaseVersion, title, body, text, authorID))
	if errors.Is(err, identity.ErrNotFound) {
		return Page{}, ErrVersionConflict
	}
	if err != nil {
		return Page{}, err
	}
	if err := insertVersion(ctx, db, pg, authorID); err != nil {
		return Page{}, err
	}
	if err := emitPage(ctx, db, pg, "page.updated"); err != nil {
		return Page{}, err
	}
	if err := onPageSaved(ctx, db, pg, authorID, before.Body, false); err != nil {
		return Page{}, err
	}
	return pg, audit.Record(ctx, db, audit.Entry{Action: "page.update", ObjectType: "page", ObjectID: pg.ID, SpaceID: &pg.SpaceID,
		Before: map[string]any{"title": before.Title, "version": before.Version},
		After:  map[string]any{"title": pg.Title, "version": pg.Version}})
}

func insertVersion(ctx context.Context, db identity.DB, pg Page, authorID string) error {
	_, err := db.Exec(ctx, `INSERT INTO page_versions (page_id, version, title, body, body_text, author_id)
		VALUES ($1, $2, $3, $4, $5, $6)`, pg.ID, pg.Version, pg.Title, pg.Body, pg.BodyText, authorID)
	if err != nil {
		return fmt.Errorf("save version: %w", err)
	}
	return nil
}

// Move places a page under newParent (nil for root) at index among its new
// siblings. Moving a page under itself or a descendant is rejected.
func Move(ctx context.Context, db identity.DB, id string, newParent *string, index int) error {
	pg, err := Get(ctx, db, id)
	if err != nil {
		return err
	}
	if newParent != nil {
		if err := checkParent(ctx, db, pg.SpaceID, *newParent); err != nil {
			return err
		}
		var cycle bool
		err := db.QueryRow(ctx, `
			WITH RECURSIVE chain AS (
				SELECT id, parent_id FROM pages WHERE id = $1
				UNION ALL
				SELECT p.id, p.parent_id FROM pages p JOIN chain c ON p.id = c.parent_id
			)
			SELECT EXISTS (SELECT 1 FROM chain WHERE id = $2)`, *newParent, id).Scan(&cycle)
		if err != nil {
			return err
		}
		if cycle {
			return fmt.Errorf("%w: a page cannot be moved under itself", identity.ErrInvalid)
		}
	}

	// Lock and reorder the new siblings.
	rows, err := db.Query(ctx, `SELECT id FROM pages WHERE space_id = $1 AND parent_id IS NOT DISTINCT FROM $2
		AND deleted_at IS NULL AND id <> $3 ORDER BY position, lower(title) FOR UPDATE`, pg.SpaceID, newParent, id)
	if err != nil {
		return err
	}
	siblings, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	index = max(0, min(index, len(siblings)))
	order := slices.Insert(siblings, index, id)
	if _, err := db.Exec(ctx, `UPDATE pages SET parent_id = $2, updated_at = now() WHERE id = $1`, id, newParent); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE pages p SET position = o.ord - 1 FROM unnest($1::uuid[]) WITH ORDINALITY AS o(id, ord)
		WHERE p.id = o.id`, order); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "page.move", ObjectType: "page", ObjectID: id, SpaceID: &pg.SpaceID,
		Before: map[string]any{"parentId": pg.ParentID}, After: map[string]any{"parentId": newParent, "index": index}})
}

// Delete soft-deletes a page and all its descendants.
func Delete(ctx context.Context, db identity.DB, id string) error {
	pg, err := Get(ctx, db, id)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `
		WITH RECURSIVE sub AS (
			SELECT id FROM pages WHERE id = $1
			UNION ALL
			SELECT p.id FROM pages p JOIN sub s ON p.parent_id = s.id WHERE p.deleted_at IS NULL
		)
		UPDATE pages SET deleted_at = now() WHERE id IN (SELECT id FROM sub)`, id)
	if err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "page.delete", ObjectType: "page", ObjectID: id, SpaceID: &pg.SpaceID,
		Before: map[string]any{"title": pg.Title}})
}

func checkParent(ctx context.Context, db identity.DB, spaceID, parentID string) error {
	var ok bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pages WHERE id::text = $1 AND space_id = $2 AND deleted_at IS NULL)`,
		parentID, spaceID).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: parent page not found in this space", identity.ErrInvalid)
	}
	return nil
}

func groupIDs(p auth.Principal) []string {
	if p.GroupIDs == nil {
		return []string{}
	}
	return p.GroupIDs
}

// emitPage sends a page event to outbound webhooks. Pages with view
// restrictions on themselves or an ancestor are left out, since a webhook
// cannot tell who may read them.
func emitPage(ctx context.Context, db identity.DB, pg Page, event string) error {
	var restricted bool
	if err := db.QueryRow(ctx, `
		WITH RECURSIVE chain AS (
			SELECT id, parent_id FROM pages WHERE id = $1
			UNION ALL
			SELECT p.id, p.parent_id FROM pages p JOIN chain c ON p.id = c.parent_id
		)
		SELECT EXISTS (SELECT 1 FROM page_restrictions r JOIN chain c ON c.id = r.page_id WHERE r.kind = 'view')`, pg.ID).Scan(&restricted); err != nil {
		return err
	}
	if restricted {
		return nil
	}
	return outbound.Emit(ctx, db, pg.SpaceID, event, map[string]any{"page": map[string]any{
		"id": pg.ID, "title": pg.Title, "parentId": pg.ParentID, "version": pg.Version, "labels": pg.Labels, "text": pg.BodyText}})
}
