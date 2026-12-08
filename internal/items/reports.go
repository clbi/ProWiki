package items

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
)

// Reporting (spec 5.5): every signed-in member may report items of a
// reportable type, such as a security incident or a personal data breach,
// in a simple form, without access to the space that handles them. The
// reporter sees their own reports and their status, nothing else.

// ReportForm is a reportable type and the fields its form asks for.
type ReportForm struct {
	SpaceKey    string     `json:"spaceKey"`
	SpaceName   string     `json:"spaceName"`
	TypeKey     string     `json:"typeKey"`
	TypeName    string     `json:"typeName"`
	Description string     `json:"description"`
	Color       string     `json:"color"`
	Fields      []FieldDef `json:"fields"`
}

// reportFields are the fields a reporter may fill in: those marked for the
// report form that are not restricted to some groups.
func reportFields(t ItemType) []FieldDef {
	out := []FieldDef{}
	for _, f := range t.Fields {
		if f.OnReport && len(f.RestrictedGroups) == 0 {
			out = append(out, f)
		}
	}
	return out
}

// ReportForms lists the reportable types in all active spaces.
func ReportForms(ctx context.Context, db identity.DB) ([]ReportForm, error) {
	rows, err := db.Query(ctx, `SELECT s.id, s.key, s.name FROM spaces s
		WHERE `+authz.ActiveSpace("s")+` AND EXISTS (SELECT 1 FROM item_types t WHERE t.space_id = s.id AND t.reporting)
		ORDER BY lower(s.name)`)
	if err != nil {
		return nil, err
	}
	type space struct{ id, key, name string }
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (space, error) {
		var s space
		return s, r.Scan(&s.id, &s.key, &s.name)
	})
	if err != nil {
		return nil, err
	}
	out := []ReportForm{}
	for _, s := range list {
		types, err := ListTypes(ctx, db, s.id)
		if err != nil {
			return nil, err
		}
		for _, t := range types {
			if t.Reporting {
				out = append(out, ReportForm{SpaceKey: s.key, SpaceName: s.name, TypeKey: t.Key, TypeName: t.Name,
					Description: t.Description, Color: t.Color, Fields: reportFields(t)})
			}
		}
	}
	return out, nil
}

// NewReport is what a reporter sends. Description is plain text.
type NewReport struct {
	SpaceKey    string                     `json:"spaceKey"`
	Type        string                     `json:"type"`
	Title       string                     `json:"title"`
	Description string                     `json:"description"`
	Fields      map[string]json.RawMessage `json:"fields"`
}

// Report is a report as its reporter sees it.
type Report struct {
	Key            string    `json:"key"`
	Title          string    `json:"title"`
	SpaceName      string    `json:"spaceName"`
	TypeName       string    `json:"typeName"`
	TypeColor      string    `json:"typeColor"`
	StatusName     string    `json:"statusName"`
	StatusCategory string    `json:"statusCategory"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// CreateReport files a report of a reportable type for the reporter.
func CreateReport(ctx context.Context, db identity.DB, reporterID string, n NewReport) (Report, error) {
	var spaceID, spaceName string
	err := db.QueryRow(ctx, `SELECT id, name FROM spaces WHERE key = upper($1) AND `+authz.ActiveSpace("spaces"), n.SpaceKey).Scan(&spaceID, &spaceName)
	if errors.Is(err, pgx.ErrNoRows) {
		return Report{}, fmt.Errorf("%w: nothing can be reported there", identity.ErrInvalid)
	}
	if err != nil {
		return Report{}, err
	}
	typ, err := GetType(ctx, db, spaceID, n.Type)
	if err != nil || !typ.Reporting {
		if err == nil || errors.Is(err, identity.ErrNotFound) {
			err = fmt.Errorf("%w: nothing can be reported there", identity.ErrInvalid)
		}
		return Report{}, err
	}
	allowed := reportFields(typ)
	for k := range n.Fields {
		if !slices.ContainsFunc(allowed, func(f FieldDef) bool { return f.Key == k }) {
			return Report{}, fmt.Errorf("%w: the field %q is not part of the report form", identity.ErrInvalid, k)
		}
	}
	it, err := Create(ctx, db, spaceID, reporterID, New{Type: typ.Key, Title: n.Title, Description: docFromText(n.Description), Fields: n.Fields})
	if err != nil {
		return Report{}, err
	}
	return Report{Key: it.Key, Title: it.Title, SpaceName: spaceName, TypeName: it.TypeName, TypeColor: it.TypeColor,
		StatusName: it.StatusName, StatusCategory: it.StatusCategory, CreatedAt: it.CreatedAt, UpdatedAt: it.UpdatedAt}, nil
}

// MyReports lists the items of reportable types that the user reported,
// newest first.
func MyReports(ctx context.Context, db identity.DB, userID string) ([]Report, error) {
	rows, err := db.Query(ctx, `
		SELECT s.key || '-' || i.number, i.title, s.name, t.name, t.color, st.name, st.category, i.created_at, i.updated_at
		FROM items i JOIN spaces s ON s.id = i.space_id JOIN item_types t ON t.id = i.type_id JOIN statuses st ON st.id = i.status_id
		WHERE i.reporter_id = $1 AND t.reporting AND i.deleted_at IS NULL
		ORDER BY i.created_at DESC LIMIT 200`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Report, error) {
		var x Report
		return x, r.Scan(&x.Key, &x.Title, &x.SpaceName, &x.TypeName, &x.TypeColor, &x.StatusName, &x.StatusCategory, &x.CreatedAt, &x.UpdatedAt)
	})
}

// docFromText turns plain text into a description document: paragraphs at
// blank lines, line breaks kept. Empty text gives no description.
func docFromText(s string) json.RawMessage {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if s == "" {
		return nil
	}
	type node map[string]any
	var paras []node
	for _, p := range strings.Split(s, "\n\n") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		var content []node
		for i, line := range strings.Split(p, "\n") {
			if i > 0 {
				content = append(content, node{"type": "hardBreak"})
			}
			if line = strings.TrimSpace(line); line != "" {
				content = append(content, node{"type": "text", "text": line})
			}
		}
		paras = append(paras, node{"type": "paragraph", "content": content})
	}
	b, _ := json.Marshal(node{"type": "doc", "content": paras})
	return b
}
