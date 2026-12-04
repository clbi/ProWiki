package items

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/identity"
)

// ExternalLink connects an item to an object in another system, such as a
// GitLab merge request.
type ExternalLink struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	ExternalID string    `json:"externalId"`
	URL        string    `json:"url"`
	Title      string    `json:"title"`
	State      string    `json:"state"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// ExternalLinks returns an item's external links, most recently updated first.
func ExternalLinks(ctx context.Context, db identity.DB, itemID string) ([]ExternalLink, error) {
	rows, err := db.Query(ctx, `SELECT id, kind, external_id, url, title, state, updated_at FROM external_links
		WHERE item_id = $1 ORDER BY updated_at DESC LIMIT 200`, itemID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ExternalLink])
}

// UpsertExternalLink creates or updates the link of an item to an external
// object. It reports whether the link is new.
func UpsertExternalLink(ctx context.Context, db identity.DB, itemID string, integrationID *string, l ExternalLink) (bool, error) {
	var inserted bool
	err := db.QueryRow(ctx, `
		INSERT INTO external_links (item_id, integration_id, kind, external_id, url, title, state)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (item_id, kind, external_id) DO UPDATE SET
			url = CASE WHEN EXCLUDED.url = '' THEN external_links.url ELSE EXCLUDED.url END,
			title = CASE WHEN EXCLUDED.title = '' THEN external_links.title ELSE EXCLUDED.title END,
			state = EXCLUDED.state, updated_at = now()
		RETURNING xmax = 0`, itemID, integrationID, l.Kind, l.ExternalID, l.URL, l.Title, l.State).Scan(&inserted)
	return inserted, err
}

// ItemsLinkedTo returns the ids of items linked to an external object.
func ItemsLinkedTo(ctx context.Context, db identity.DB, integrationID, kind, externalID string) ([]string, error) {
	rows, err := db.Query(ctx, `SELECT l.item_id FROM external_links l JOIN items i ON i.id = l.item_id
		WHERE l.integration_id = $1 AND l.kind = $2 AND l.external_id = $3 AND i.deleted_at IS NULL`, integrationID, kind, externalID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
