package search

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
)

// LabelCount is a label and how many visible pages and items carry it.
type LabelCount struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

// Labels lists the labels on pages and items the principal can see that
// start with prefix, most used first. spaceKey limits it to one space.
func Labels(ctx context.Context, db identity.DB, p auth.Principal, prefix, spaceKey string, limit int) ([]LabelCount, error) {
	pattern := likePrefix(strings.ToLower(strings.TrimSpace(prefix)))
	q := Query{SpaceKey: spaceKey}
	counts := map[string]int{}

	filter, args := itemScope(p, q, []any{pattern})
	rows, err := db.Query(ctx, `
		SELECT l, count(*)::int FROM items i JOIN spaces s ON s.id = i.space_id, unnest(i.labels) l
		WHERE i.deleted_at IS NULL AND l LIKE $1 AND `+filter+` GROUP BY l`, args...)
	if err != nil {
		return nil, err
	}
	if err := collectCounts(rows, counts); err != nil {
		return nil, err
	}

	// Pages: check page restrictions on the pages that carry a match.
	filter, args = scope(p, q, []any{pattern})
	rows, err = db.Query(ctx, `
		SELECT pg.id::text, pg.labels FROM pages pg JOIN spaces s ON s.id = pg.space_id
		WHERE pg.deleted_at IS NULL AND `+filter+`
			AND EXISTS (SELECT 1 FROM unnest(pg.labels) l WHERE l LIKE $1)
		ORDER BY pg.updated_at DESC LIMIT 1000`, args...)
	if err != nil {
		return nil, err
	}
	type pageLabels struct {
		ID     string
		Labels []string
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pageLabels])
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(list))
	for i, pl := range list {
		ids[i] = pl.ID
	}
	visible, err := authz.VisiblePages(ctx, db, p, ids)
	if err != nil {
		return nil, err
	}
	prefix = strings.ToLower(strings.TrimSpace(prefix))
	for _, pl := range list {
		if !visible[pl.ID] {
			continue
		}
		for _, l := range pl.Labels {
			if strings.HasPrefix(l, prefix) {
				counts[l]++
			}
		}
	}

	out := make([]LabelCount, 0, len(counts))
	for l, n := range counts {
		out = append(out, LabelCount{l, n})
	}
	slices.SortFunc(out, func(a, b LabelCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Label, b.Label))
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func collectCounts(rows pgx.Rows, counts map[string]int) error {
	defer rows.Close()
	for rows.Next() {
		var l string
		var n int
		if err := rows.Scan(&l, &n); err != nil {
			return err
		}
		counts[l] += n
	}
	return rows.Err()
}

// likePrefix escapes s for LIKE and appends a wildcard.
func likePrefix(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s) + "%"
}
