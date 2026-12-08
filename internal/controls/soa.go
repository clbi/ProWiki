package controls

import (
	"context"
	"encoding/csv"
	"io"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

// Coverage of a requirement in a space.
const (
	CoverageCovered       = "covered"        // an implemented control that is not ineffective
	CoveragePartial       = "partial"        // controls are mapped but none is implemented and working
	CoverageGap           = "gap"            // applicable, no control
	CoverageNotApplicable = "not_applicable" // excluded in the SoA
)

// SoARow is one requirement in a Statement of Applicability.
type SoARow struct {
	Requirement
	Applicable    bool         `json:"applicable"`
	Justification string       `json:"justification"`
	Coverage      string       `json:"coverage"`
	Controls      []ControlRef `json:"controls"`
}

// Summary counts requirements by coverage.
type Summary struct {
	Total         int `json:"total"`
	Applicable    int `json:"applicable"`
	Covered       int `json:"covered"`
	Partial       int `json:"partial"`
	Gap           int `json:"gap"`
	NotApplicable int `json:"notApplicable"`
}

func (s *Summary) add(coverage string) {
	s.Total++
	switch coverage {
	case CoverageCovered:
		s.Covered++
	case CoveragePartial:
		s.Partial++
	case CoverageGap:
		s.Gap++
	case CoverageNotApplicable:
		s.NotApplicable++
	}
	if coverage != CoverageNotApplicable {
		s.Applicable++
	}
}

func coverageOf(applicable bool, controls []ControlRef, working map[string]bool) string {
	if !applicable {
		return CoverageNotApplicable
	}
	active := 0
	for _, c := range controls {
		if c.Status == "not_applicable" {
			continue
		}
		active++
		if working[c.ID] {
			return CoverageCovered
		}
	}
	if active == 0 {
		return CoverageGap
	}
	return CoveragePartial
}

// SoA builds the Statement of Applicability for a framework in a space.
func SoA(ctx context.Context, db identity.DB, spaceID, frameworkID string) ([]SoARow, Summary, error) {
	var sum Summary
	reqs, err := Requirements(ctx, db, frameworkID)
	if err != nil {
		return nil, sum, err
	}
	type entry struct {
		applicable    bool
		justification string
	}
	entries := map[string]entry{}
	rows, err := db.Query(ctx, `SELECT e.requirement_id, e.applicable, e.justification FROM soa_entries e
		JOIN requirements r ON r.id = e.requirement_id WHERE e.space_id = $1 AND r.framework_id = $2`, spaceID, frameworkID)
	if err != nil {
		return nil, sum, err
	}
	for rows.Next() {
		var id string
		var e entry
		if err := rows.Scan(&id, &e.applicable, &e.justification); err != nil {
			rows.Close()
			return nil, sum, err
		}
		entries[id] = e
	}
	rows.Close()
	mapped := map[string][]ControlRef{}
	working := map[string]bool{}
	rows, err = db.Query(ctx, `SELECT cr.requirement_id, c.id, c.ref, c.title, s.key, c.status,
			c.status = 'implemented' AND c.effectiveness <> 'ineffective'
		FROM control_requirements cr JOIN controls c ON c.id = cr.control_id JOIN spaces s ON s.id = c.space_id
		JOIN requirements r ON r.id = cr.requirement_id
		WHERE c.space_id = $1 AND r.framework_id = $2 ORDER BY c.ref`, spaceID, frameworkID)
	if err != nil {
		return nil, sum, err
	}
	for rows.Next() {
		var rid string
		var c ControlRef
		var ok bool
		if err := rows.Scan(&rid, &c.ID, &c.Ref, &c.Title, &c.SpaceKey, &c.Status, &ok); err != nil {
			rows.Close()
			return nil, sum, err
		}
		mapped[rid] = append(mapped[rid], c)
		working[c.ID] = ok
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, sum, err
	}
	out := make([]SoARow, 0, len(reqs))
	for _, r := range reqs {
		e, ok := entries[r.ID]
		if !ok {
			e.applicable = true
		}
		cs := mapped[r.ID]
		if cs == nil {
			cs = []ControlRef{}
		}
		row := SoARow{Requirement: r, Applicable: e.applicable, Justification: e.justification, Controls: cs}
		row.Coverage = coverageOf(row.Applicable, cs, working)
		sum.add(row.Coverage)
		out = append(out, row)
	}
	return out, sum, nil
}

// SetApplicability records whether a requirement applies in a space and why.
func SetApplicability(ctx context.Context, tx pgx.Tx, spaceID, requirementID string, applicable bool, justification, userID string) error {
	justification = strings.TrimSpace(justification)
	if len(justification) > 5000 {
		return invalid("justification is limited to 5000 characters")
	}
	if !applicable && justification == "" {
		return invalid("explain why the requirement does not apply")
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM requirements WHERE id::text = $1)`, requirementID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return identity.ErrNotFound
	}
	if _, err := tx.Exec(ctx, `INSERT INTO soa_entries (space_id, requirement_id, applicable, justification, updated_by)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (space_id, requirement_id) DO UPDATE SET applicable = $3, justification = $4, updated_by = $5, updated_at = now()`,
		spaceID, requirementID, applicable, justification, userID); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Entry{Action: "soa.update", ObjectType: "requirement", ObjectID: requirementID, SpaceID: &spaceID,
		After: map[string]any{"applicable": applicable, "justification": justification}})
}

// WriteSoACSV writes a Statement of Applicability as CSV.
func WriteSoACSV(w io.Writer, rows []SoARow) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"Ref", "Title", "Section", "Applicable", "Justification", "Coverage", "Controls"}); err != nil {
		return err
	}
	for _, r := range rows {
		applicable := "Yes"
		if !r.Applicable {
			applicable = "No"
		}
		var cs []string
		for _, c := range r.Controls {
			cs = append(cs, c.Ref+" "+c.Title+" ("+strings.ReplaceAll(c.Status, "_", " ")+")")
		}
		if err := cw.Write([]string{csvSafe(r.Ref), csvSafe(r.Title), csvSafe(r.Section), applicable, csvSafe(r.Justification),
			strings.ReplaceAll(r.Coverage, "_", " "), csvSafe(strings.Join(cs, "; "))}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// csvSafe stops spreadsheet programs from running cell text as a formula.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// Posture is a framework's coverage in one space, for the compliance overview.
type Posture struct {
	SpaceKey      string  `json:"spaceKey"`
	SpaceName     string  `json:"spaceName"`
	FrameworkKey  string  `json:"frameworkKey"`
	FrameworkName string  `json:"frameworkName"`
	Summary       Summary `json:"summary"`
	Controls      int     `json:"controls"`
	TestsOverdue  int     `json:"testsOverdue"`
	// EvidenceOverdue counts controls whose evidence is overdue.
	EvidenceOverdue int `json:"evidenceOverdue"`
}

// Overview lists, for each space matching cond (an authz.SpaceFilter on
// alias s), the frameworks it works with: those it maps controls to or has
// SoA entries for.
func Overview(ctx context.Context, db identity.DB, cond string, args []any) ([]Posture, error) {
	rows, err := db.Query(ctx, `SELECT DISTINCT s.id, s.key, s.name, f.id, f.key, f.name FROM spaces s JOIN frameworks f ON
			EXISTS (SELECT 1 FROM control_requirements cr JOIN controls c ON c.id = cr.control_id JOIN requirements r ON r.id = cr.requirement_id
				WHERE c.space_id = s.id AND r.framework_id = f.id)
			OR EXISTS (SELECT 1 FROM soa_entries e JOIN requirements r ON r.id = e.requirement_id WHERE e.space_id = s.id AND r.framework_id = f.id)
		WHERE `+cond+` ORDER BY s.name, f.name`, args...)
	if err != nil {
		return nil, err
	}
	type pair struct{ spaceID, frameworkID string }
	var pairs []pair
	var out []Posture
	for rows.Next() {
		var p pair
		var po Posture
		if err := rows.Scan(&p.spaceID, &po.SpaceKey, &po.SpaceName, &p.frameworkID, &po.FrameworkKey, &po.FrameworkName); err != nil {
			rows.Close()
			return nil, err
		}
		pairs = append(pairs, p)
		out = append(out, po)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, p := range pairs {
		if _, out[i].Summary, err = SoA(ctx, db, p.spaceID, p.frameworkID); err != nil {
			return nil, err
		}
		if err := db.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE last_tested_at + make_interval(months => test_frequency_months) < current_date
				OR (test_frequency_months IS NOT NULL AND last_tested_at IS NULL AND status = 'implemented')),
				count(*) FILTER (WHERE `+EvidenceOverdueSQL+`)
			FROM controls c WHERE c.space_id = $1 AND EXISTS (SELECT 1 FROM control_requirements cr JOIN requirements r ON r.id = cr.requirement_id
				WHERE cr.control_id = c.id AND r.framework_id = $2)`, p.spaceID, p.frameworkID).Scan(&out[i].Controls, &out[i].TestsOverdue, &out[i].EvidenceOverdue); err != nil {
			return nil, err
		}
	}
	return out, nil
}
