// Package risks holds the risk matrix and the risk register (spec 5.2,
// backlog G-01..G-03). Risks are items whose type is marked as a risk; the
// risk attributes live in their own table so they can be scored, rolled up
// across spaces and approved.
package risks

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

// Matrix is the organization's risk matrix. Scores are likelihood x impact.
type Matrix struct {
	// Likelihood and Impact label each step from 1 (lowest) up; both have
	// the matrix size (3 to 6).
	Likelihood []string `json:"likelihood"`
	Impact     []string `json:"impact"`
	// Levels split scores into bands, lowest first; each starts at Min.
	Levels []Level `json:"levels"`
	// Appetite is the highest residual score the organization accepts
	// without escalation. Accepting a risk above it needs an admin.
	Appetite int `json:"appetite"`
	// Approver of risk acceptance at or below appetite: space_admin or admin.
	Approver string `json:"approver"`
}

// Level is a band of scores, e.g. High from 10.
type Level struct {
	Name  string `json:"name"`
	Color string `json:"color"`
	Min   int    `json:"min"`
}

// DefaultMatrix is a 5x5 matrix.
func DefaultMatrix() Matrix {
	return Matrix{
		Likelihood: []string{"Rare", "Unlikely", "Possible", "Likely", "Almost certain"},
		Impact:     []string{"Insignificant", "Minor", "Moderate", "Major", "Severe"},
		Levels: []Level{
			{Name: "Low", Color: "#16a34a", Min: 1},
			{Name: "Medium", Color: "#eab308", Min: 5},
			{Name: "High", Color: "#f97316", Min: 10},
			{Name: "Critical", Color: "#dc2626", Min: 17},
		},
		Appetite: 9,
		Approver: "space_admin",
	}
}

// Size is the number of steps on each axis.
func (m Matrix) Size() int { return len(m.Likelihood) }

// LevelFor returns the band of a score.
func (m Matrix) LevelFor(score int) Level {
	var l Level
	for _, x := range m.Levels {
		if score >= x.Min {
			l = x
		}
	}
	return l
}

var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (m *Matrix) validate() error {
	bad := func(msg string) error { return fmt.Errorf("%w: %s", identity.ErrInvalid, msg) }
	n := len(m.Likelihood)
	if n < 3 || n > 6 || len(m.Impact) != n {
		return bad("the matrix must be square, 3x3 to 6x6")
	}
	for _, labels := range [][]string{m.Likelihood, m.Impact} {
		for i, l := range labels {
			labels[i] = strings.TrimSpace(l)
			if labels[i] == "" || len(labels[i]) > 40 {
				return bad("axis labels must be 1 to 40 characters")
			}
		}
	}
	if len(m.Levels) < 2 || len(m.Levels) > 6 {
		return bad("use 2 to 6 levels")
	}
	prev := 0
	for i, l := range m.Levels {
		m.Levels[i].Name = strings.TrimSpace(l.Name)
		if m.Levels[i].Name == "" || len(m.Levels[i].Name) > 30 || !colorPattern.MatchString(l.Color) {
			return bad("each level needs a name and a color like #dc2626")
		}
		if i == 0 && l.Min != 1 {
			return bad("the first level must start at 1")
		}
		if i > 0 && l.Min <= prev {
			return bad("levels must start at increasing scores")
		}
		prev = l.Min
	}
	if prev > n*n {
		return bad(fmt.Sprintf("the highest level must start at or below %d", n*n))
	}
	if m.Appetite < 1 || m.Appetite > n*n {
		return bad(fmt.Sprintf("risk appetite must be 1 to %d", n*n))
	}
	if m.Approver != "space_admin" && m.Approver != "admin" {
		return bad("approver must be space_admin or admin")
	}
	return nil
}

// GetMatrix returns the configured matrix, or the default one.
func GetMatrix(ctx context.Context, db identity.DB) (Matrix, error) {
	var m Matrix
	err := db.QueryRow(ctx, `SELECT config FROM risk_matrix`).Scan(&m)
	if errors.Is(err, pgx.ErrNoRows) {
		return DefaultMatrix(), nil
	}
	return m, err
}

// SaveMatrix replaces the matrix. Shrinking it is refused while risks use
// steps that would no longer exist.
func SaveMatrix(ctx context.Context, db identity.DB, m Matrix, userID string) (Matrix, error) {
	if err := m.validate(); err != nil {
		return m, err
	}
	var over int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM risks WHERE greatest(likelihood, impact, residual_likelihood, residual_impact) > $1`,
		m.Size()).Scan(&over); err != nil {
		return m, err
	}
	if over > 0 {
		return m, fmt.Errorf("%w: %d risks are scored above %d; rescore them before shrinking the matrix", identity.ErrInvalid, over, m.Size())
	}
	before, err := GetMatrix(ctx, db)
	if err != nil {
		return m, err
	}
	if _, err := db.Exec(ctx, `INSERT INTO risk_matrix (id, config, updated_by) VALUES (true, $1, $2)
		ON CONFLICT (id) DO UPDATE SET config = $1, updated_by = $2, updated_at = now()`, m, userID); err != nil {
		return m, err
	}
	return m, audit.Record(ctx, db, audit.Entry{Action: "risk_matrix.update", ObjectType: "risk_matrix", ObjectID: "org",
		Before: before, After: m})
}
