package pages

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

// Version is a saved version of a page.
type Version struct {
	Version    int             `json:"version"`
	Title      string          `json:"title"`
	Body       json.RawMessage `json:"body,omitempty"`
	Text       string          `json:"text,omitempty"`
	AuthorID   *string         `json:"authorId,omitempty"`
	AuthorName string          `json:"authorName"`
	CreatedAt  time.Time       `json:"createdAt"`
	// ApprovedByName is set for versions published through approval.
	ApprovedByName string     `json:"approvedByName,omitempty"`
	ApprovedAt     *time.Time `json:"approvedAt,omitempty"`
}

// Versions lists a page's versions, newest first, without content.
func Versions(ctx context.Context, db identity.DB, pageID string) ([]Version, error) {
	rows, err := db.Query(ctx, `
		SELECT v.version, v.title, v.author_id, coalesce(u.display_name, ''), v.created_at, coalesce(ap.display_name, ''), v.approved_at
		FROM page_versions v LEFT JOIN users u ON u.id = v.author_id LEFT JOIN users ap ON ap.id = v.approved_by
		WHERE v.page_id = $1 ORDER BY v.version DESC`, pageID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Version, error) {
		var v Version
		err := r.Scan(&v.Version, &v.Title, &v.AuthorID, &v.AuthorName, &v.CreatedAt, &v.ApprovedByName, &v.ApprovedAt)
		return v, err
	})
}

// GetVersion returns one version with its content and plain text.
func GetVersion(ctx context.Context, db identity.DB, pageID string, version int) (Version, error) {
	var v Version
	err := db.QueryRow(ctx, `
		SELECT v.version, v.title, v.body, v.body_text, v.author_id, coalesce(u.display_name, ''), v.created_at
		FROM page_versions v LEFT JOIN users u ON u.id = v.author_id
		WHERE v.page_id = $1 AND v.version = $2`, pageID, version).
		Scan(&v.Version, &v.Title, &v.Body, &v.Text, &v.AuthorID, &v.AuthorName, &v.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, identity.ErrNotFound
	}
	return v, err
}

// Restore saves the content of an old version as a new version.
func Restore(ctx context.Context, db identity.DB, pageID string, version int, authorID string) (Page, error) {
	old, err := GetVersion(ctx, db, pageID, version)
	if err != nil {
		return Page{}, err
	}
	cur, err := Get(ctx, db, pageID)
	if err != nil {
		return Page{}, err
	}
	pg, err := Update(ctx, db, pageID, authorID, Edit{Title: old.Title, Body: old.Body, BaseVersion: cur.Version})
	if err != nil {
		return Page{}, err
	}
	return pg, audit.Record(ctx, db, audit.Entry{Action: "page.restore", ObjectType: "page", ObjectID: pageID,
		SpaceID: &pg.SpaceID, After: map[string]any{"restoredVersion": version, "version": pg.Version}})
}
