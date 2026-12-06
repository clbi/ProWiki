package risks

import (
	"context"
	"fmt"
	"strings"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
)

// Row is a risk in the register, with its item.
type Row struct {
	Key            string `json:"key"`
	Title          string `json:"title"`
	SpaceKey       string `json:"spaceKey"`
	SpaceName      string `json:"spaceName"`
	Status         string `json:"status"`
	StatusCategory string `json:"statusCategory"`
	Risk
}

// Filter narrows the register.
type Filter struct {
	SpaceID string // "" for every space the caller can see
	Open    bool   // leave out risks whose status is done
}

// Register lists risks in the spaces the principal can see, highest
// effective score first. Items of risk types without assessment are listed
// too, so nothing hides from the register.
func Register(ctx context.Context, db identity.DB, m Matrix, p auth.Principal, f Filter) ([]Row, error) {
	cond, args := authz.ItemFilter(p, "i", "s", 0)
	where := []string{"i.deleted_at IS NULL", cond}
	if f.SpaceID != "" {
		args = append(args, f.SpaceID)
		where = append(where, fmt.Sprintf("s.id = $%d", len(args)))
	} else {
		where = append(where, authz.ActiveSpace("s"))
	}
	if f.Open {
		where = append(where, "st.category <> 'done'")
	}
	rows, err := db.Query(ctx, `SELECT i.id, s.key || '-' || i.number, i.title, s.key, s.name, st.name, st.category, `+riskColumns+`
		FROM items i JOIN item_types t ON t.id = i.type_id AND t.is_risk
		JOIN spaces s ON s.id = i.space_id JOIN statuses st ON st.id = i.status_id
		LEFT JOIN risks r ON r.item_id = i.id`+riskJoins+`
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY coalesce(r.residual_score, r.inherent_score, 0) DESC, s.key, i.number`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Row
	for rows.Next() {
		var row Row
		var id string
		risk, err := scanRisk(rows, m, &id, &row.Key, &row.Title, &row.SpaceKey, &row.SpaceName, &row.Status, &row.StatusCategory)
		if err != nil {
			return nil, err
		}
		risk.ItemID = id
		row.Risk = risk
		out = append(out, row)
	}
	return out, rows.Err()
}

// HeatMap counts risks per likelihood (row) and impact (column), both
// 1-based in the matrix, for inherent and residual scores.
type HeatMap struct {
	Inherent [][]int `json:"inherent"`
	Residual [][]int `json:"residual"`
}

// Heat builds heat maps from register rows.
func Heat(m Matrix, rows []Row) HeatMap {
	n := m.Size()
	grid := func() [][]int {
		g := make([][]int, n)
		for i := range g {
			g[i] = make([]int, n)
		}
		return g
	}
	h := HeatMap{Inherent: grid(), Residual: grid()}
	for _, r := range rows {
		if r.Likelihood != nil && r.Impact != nil && *r.Likelihood <= n && *r.Impact <= n {
			h.Inherent[*r.Likelihood-1][*r.Impact-1]++
		}
		if r.ResidualLikelihood != nil && r.ResidualImpact != nil && *r.ResidualLikelihood <= n && *r.ResidualImpact <= n {
			h.Residual[*r.ResidualLikelihood-1][*r.ResidualImpact-1]++
		}
	}
	return h
}
