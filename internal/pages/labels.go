package pages

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

// MaxLabels is the most labels a page or item can have.
const MaxLabels = 20

// CleanLabels normalizes labels the same way for pages and items: lowercase
// single words up to 50 characters, without duplicates, sorted.
func CleanLabels(in []string) ([]string, error) {
	out := []string{}
	for _, l := range in {
		l = strings.ToLower(strings.TrimSpace(l))
		if l == "" {
			continue
		}
		if len(l) > 50 || strings.ContainsAny(l, " ,\t\n") {
			return nil, fmt.Errorf("%w: labels are single words up to 50 characters", identity.ErrInvalid)
		}
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	if len(out) > MaxLabels {
		return nil, fmt.Errorf("%w: at most %d labels", identity.ErrInvalid, MaxLabels)
	}
	slices.Sort(out)
	return out, nil
}

// SetLabels replaces a page's labels. Labels are metadata: they do not
// create a page version, but changes are audited and sent to webhooks.
func SetLabels(ctx context.Context, db identity.DB, pg Page, labels []string) (Page, error) {
	labels, err := CleanLabels(labels)
	if err != nil {
		return Page{}, err
	}
	if slices.Equal(labels, pg.Labels) {
		return pg, nil
	}
	after, err := scan(db.QueryRow(ctx, `UPDATE pages SET labels = $2 WHERE id = $1 AND deleted_at IS NULL RETURNING `+columns, pg.ID, labels))
	if err != nil {
		return Page{}, err
	}
	if err := emitPage(ctx, db, after, "page.updated"); err != nil {
		return Page{}, err
	}
	return after, audit.Record(ctx, db, audit.Entry{Action: "page.labels", ObjectType: "page", ObjectID: pg.ID, SpaceID: &pg.SpaceID,
		Before: map[string]any{"labels": pg.Labels}, After: map[string]any{"labels": after.Labels}})
}
