package pages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

// Template is a starting point for new pages (backlog P-07). Scope is
// builtin (ships with ProWiki, read-only), global (all spaces) or space.
type Template struct {
	ID          string             `json:"id"`
	SpaceID     *string            `json:"spaceId"`
	Scope       string             `json:"scope"`
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Title       string             `json:"title"`
	Body        json.RawMessage    `json:"body"`
	Properties  TemplateProperties `json:"properties"`
	UpdatedAt   *time.Time         `json:"updatedAt"`
}

// TemplateProperties are the properties a page created from the template
// starts with. The creator becomes the owner.
type TemplateProperties struct {
	Status               string            `json:"status"`
	Classification       string            `json:"classification"`
	ReviewIntervalMonths *int              `json:"reviewIntervalMonths"`
	Custom               map[string]string `json:"custom"`
}

// TemplateInput creates or changes a template.
type TemplateInput struct {
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Title       string             `json:"title"`
	Body        json.RawMessage    `json:"body"`
	Properties  TemplateProperties `json:"properties"`
}

const templateColumns = `id, space_id, name, description, title, body, properties, updated_at`

func scanTemplate(row pgx.CollectableRow) (Template, error) {
	var t Template
	var updated time.Time
	if err := row.Scan(&t.ID, &t.SpaceID, &t.Name, &t.Description, &t.Title, &t.Body, &t.Properties, &updated); err != nil {
		return t, err
	}
	t.UpdatedAt = &updated
	t.Scope = "global"
	if t.SpaceID != nil {
		t.Scope = "space"
	}
	if t.Properties.Custom == nil {
		t.Properties.Custom = map[string]string{}
	}
	return t, nil
}

// Templates returns the templates usable in a space: the space's own,
// then global ones, then the built-in ones.
func Templates(ctx context.Context, db identity.DB, spaceID string) ([]Template, error) {
	rows, err := db.Query(ctx, `SELECT `+templateColumns+` FROM page_templates
		WHERE space_id = $1 OR space_id IS NULL ORDER BY space_id IS NULL, lower(name)`, spaceID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanTemplate)
	if err != nil {
		return nil, err
	}
	return append(list, builtinTemplates()...), nil
}

// GetTemplate returns a template by id, built-in ones included.
func GetTemplate(ctx context.Context, db identity.DB, id string) (Template, error) {
	if strings.HasPrefix(id, "builtin-") {
		for _, t := range builtinTemplates() {
			if t.ID == id {
				return t, nil
			}
		}
		return Template{}, identity.ErrNotFound
	}
	rows, err := db.Query(ctx, `SELECT `+templateColumns+` FROM page_templates WHERE id::text = $1`, id)
	if err != nil {
		return Template{}, err
	}
	t, err := pgx.CollectExactlyOneRow(rows, scanTemplate)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, identity.ErrNotFound
	}
	return t, err
}

func (in *TemplateInput) validate() (json.RawMessage, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.Title = strings.TrimSpace(in.Title)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 100 {
		return nil, fmt.Errorf("%w: template name must be 1 to 100 characters", identity.ErrInvalid)
	}
	if utf8.RuneCountInString(in.Description) > 500 || utf8.RuneCountInString(in.Title) > 300 {
		return nil, fmt.Errorf("%w: description is at most 500 characters and title at most 300", identity.ErrInvalid)
	}
	body, _, err := ParseBody(in.Body)
	if err != nil {
		return nil, err
	}
	p := PropertiesInput{Status: in.Properties.Status, Classification: in.Properties.Classification,
		ReviewIntervalMonths: in.Properties.ReviewIntervalMonths, Custom: in.Properties.Custom}
	if err := p.validate(); err != nil {
		return nil, err
	}
	in.Properties.Custom = p.Custom
	return body, nil
}

// SaveTemplate creates a template (id empty) or changes one. spaceID nil
// means a global template.
func SaveTemplate(ctx context.Context, db identity.DB, spaceID *string, id, userID string, in TemplateInput) (Template, error) {
	body, err := in.validate()
	if err != nil {
		return Template{}, err
	}
	var rows pgx.Rows
	action := "template.create"
	if id == "" {
		rows, err = db.Query(ctx, `INSERT INTO page_templates (space_id, name, description, title, body, properties, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING `+templateColumns,
			spaceID, in.Name, in.Description, in.Title, body, in.Properties, userID)
	} else {
		action = "template.update"
		rows, err = db.Query(ctx, `UPDATE page_templates SET name = $2, description = $3, title = $4, body = $5, properties = $6,
			updated_at = now() WHERE id::text = $1 RETURNING `+templateColumns,
			id, in.Name, in.Description, in.Title, body, in.Properties)
	}
	if err != nil {
		return Template{}, err
	}
	t, err := pgx.CollectExactlyOneRow(rows, scanTemplate)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, identity.ErrNotFound
	}
	if err != nil {
		if strings.Contains(err.Error(), "page_templates_name_idx") {
			return t, fmt.Errorf("%w: a template named %q already exists", identity.ErrConflict, in.Name)
		}
		return t, err
	}
	return t, audit.Record(ctx, db, audit.Entry{Action: action, ObjectType: "page_template", ObjectID: t.ID, SpaceID: spaceID,
		After: map[string]any{"name": t.Name}})
}

// DeleteTemplate removes a template. Pages made from it are not affected.
func DeleteTemplate(ctx context.Context, db identity.DB, t Template) error {
	if _, err := db.Exec(ctx, `DELETE FROM page_templates WHERE id = $1`, t.ID); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "template.delete", ObjectType: "page_template", ObjectID: t.ID, SpaceID: t.SpaceID,
		Before: map[string]any{"name": t.Name}})
}

// Instantiate fills the placeholders {{date}}, {{user}} and {{space}} in
// the template's title and text.
func Instantiate(t Template, vars map[string]string) (string, json.RawMessage, error) {
	pairs := make([]string, 0, len(vars)*2)
	for k, v := range vars {
		pairs = append(pairs, "{{"+k+"}}", v)
	}
	r := strings.NewReplacer(pairs...)
	var doc any
	if err := json.Unmarshal(t.Body, &doc); err != nil {
		return "", nil, err
	}
	var walk func(v any)
	walk = func(v any) {
		switch n := v.(type) {
		case map[string]any:
			if s, ok := n["text"].(string); ok {
				n["text"] = r.Replace(s)
			}
			for _, c := range n {
				walk(c)
			}
		case []any:
			for _, c := range n {
				walk(c)
			}
		}
	}
	walk(doc)
	body, err := json.Marshal(doc)
	return r.Replace(t.Title), body, err
}
