// Package mstemplates holds management system space templates (backlog
// G-11, spec 5.5). A template is data: extra workflows and item types
// (structured registers such as ROPA, assets and vendors), a page tree of
// policies and procedures, and recurring work. Shipped templates live in
// library/*.yaml; more standards can be added as files.
package mstemplates

import (
	"context"
	"embed"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/pages"
	"github.com/clbi/prowiki/internal/recurrences"
	"github.com/jackc/pgx/v5"
	"gopkg.in/yaml.v3"
)

//go:embed library/*.yaml
var library embed.FS

// Template is a management system template.
type Template struct {
	Key         string       `yaml:"key" json:"key"`
	Name        string       `yaml:"name" json:"name"`
	Standard    string       `yaml:"standard" json:"standard"`
	Description string       `yaml:"description" json:"description"`
	Includes    []string     `yaml:"-" json:"includes"`
	Workflows   []Workflow   `yaml:"workflows" json:"-"`
	Types       []ItemType   `yaml:"types" json:"-"`
	Pages       []Page       `yaml:"pages" json:"-"`
	Recurring   []Recurrence `yaml:"recurring" json:"-"`
}

// Workflow is a workflow a template adds.
type Workflow struct {
	Name     string `yaml:"name"`
	Statuses []struct {
		Name     string `yaml:"name"`
		Category string `yaml:"category"`
	} `yaml:"statuses"`
	Transitions []struct {
		From           string   `yaml:"from"`
		To             string   `yaml:"to"`
		Name           string   `yaml:"name"`
		RequiredFields []string `yaml:"requiredFields"`
	} `yaml:"transitions"`
}

// ItemType is an item type a template adds. Workflow names a workflow of
// the template or of the space; empty means the space's Process workflow.
type ItemType struct {
	Key         string `yaml:"key"`
	Name        string `yaml:"name"`
	Color       string `yaml:"color"`
	Description string `yaml:"description"`
	Workflow    string `yaml:"workflow"`
	DueInDays   int    `yaml:"dueInDays"`
	// Level puts the type in the parent hierarchy; items of lower levels
	// can be its children.
	Level     int     `yaml:"level"`
	Reporting bool    `yaml:"reporting"`
	Fields    []Field `yaml:"fields"`
}

// Field is a custom field of a template item type.
type Field struct {
	Key          string   `yaml:"key"`
	Name         string   `yaml:"name"`
	Type         string   `yaml:"type"`
	Options      []string `yaml:"options"`
	Required     bool     `yaml:"required"`
	CreatesType  string   `yaml:"createsType"`
	CreatesTitle string   `yaml:"createsTitle"`
	OnReport     bool     `yaml:"onReport"`
}

// Page is a page a template creates, with its children. Body is the small
// Markdown subset of pages.DocFromMarkdown.
type Page struct {
	Title          string `yaml:"title"`
	Body           string `yaml:"body"`
	Status         string `yaml:"status"`
	Classification string `yaml:"classification"`
	ReviewMonths   int    `yaml:"reviewMonths"`
	Children       []Page `yaml:"children"`
}

// Recurrence is recurring work a template schedules.
type Recurrence struct {
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
	Category    string `yaml:"category"`
	Type        string `yaml:"type"`
	RRule       string `yaml:"rrule"`
	LeadDays    int    `yaml:"leadDays"`
}

// Parse reads a template from YAML and checks that it hangs together.
func Parse(b []byte) (Template, error) {
	var t Template
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true)
	if err := dec.Decode(&t); err != nil {
		return t, err
	}
	if t.Key == "" || t.Name == "" {
		return t, fmt.Errorf("template needs a key and a name")
	}
	wfs := map[string]bool{"Process": true}
	for _, w := range t.Workflows {
		wfs[w.Name] = true
	}
	types := map[string]bool{"task": true, "nonconformity": true, "audit-finding": true, "risk": true, "control-test": true}
	for _, ty := range t.Types {
		types[ty.Key] = true
	}
	for _, ty := range t.Types {
		if ty.Workflow != "" && !wfs[ty.Workflow] {
			return t, fmt.Errorf("type %s: unknown workflow %q", ty.Key, ty.Workflow)
		}
		for _, f := range ty.Fields {
			if f.CreatesType != "" && !types[f.CreatesType] {
				return t, fmt.Errorf("type %s field %s: unknown type %q", ty.Key, f.Key, f.CreatesType)
			}
		}
	}
	for _, r := range t.Recurring {
		if !types[r.Type] {
			return t, fmt.Errorf("recurring %q: unknown type %q", r.Title, r.Type)
		}
		if _, err := recurrences.ParseRule(r.RRule); err != nil {
			return t, fmt.Errorf("recurring %q: %v", r.Title, err)
		}
	}
	t.Includes = summary(t)
	return t, nil
}

func summary(t Template) []string {
	var names []string
	for _, ty := range t.Types {
		names = append(names, ty.Name)
	}
	n := 0
	var count func(ps []Page)
	count = func(ps []Page) {
		for _, p := range ps {
			n++
			count(p.Children)
		}
	}
	count(t.Pages)
	out := []string{}
	if len(names) > 0 {
		out = append(out, "Registers and workflows: "+strings.Join(names, ", "))
	}
	if n > 0 {
		out = append(out, fmt.Sprintf("%d pages of policies and procedures to adapt", n))
	}
	if len(t.Recurring) > 0 {
		out = append(out, fmt.Sprintf("%d recurring activities for the annual wheel", len(t.Recurring)))
	}
	return out
}

// Library returns the shipped templates.
func Library() ([]Template, error) {
	entries, err := library.ReadDir("library")
	if err != nil {
		return nil, err
	}
	var out []Template
	for _, e := range entries {
		b, err := library.ReadFile(path.Join("library", e.Name()))
		if err != nil {
			return nil, err
		}
		t, err := Parse(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b Template) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// Get returns a shipped template by key.
func Get(key string) (Template, error) {
	all, err := Library()
	if err != nil {
		return Template{}, err
	}
	for _, t := range all {
		if t.Key == key {
			return t, nil
		}
	}
	return Template{}, fmt.Errorf("%w: unknown space template %q", identity.ErrInvalid, key)
}

// Apply adds a template's workflows, item types, pages and recurring work
// to a management-system space that has its default workflow and types.
// Types and workflows the space already has are kept as they are.
func Apply(ctx context.Context, tx pgx.Tx, t Template, spaceID, spaceKey, userID string, today time.Time) error {
	existing, err := items.ListWorkflows(ctx, tx, spaceID)
	if err != nil {
		return err
	}
	wfIDs := map[string]string{}
	for _, w := range existing {
		wfIDs[w.Name] = w.ID
	}
	for _, w := range t.Workflows {
		if wfIDs[w.Name] != "" {
			continue
		}
		wf := items.Workflow{Name: w.Name}
		for _, s := range w.Statuses {
			wf.Statuses = append(wf.Statuses, items.Status{Name: s.Name, Category: s.Category})
		}
		for _, tr := range w.Transitions {
			wf.Transitions = append(wf.Transitions, items.Transition{From: tr.From, To: tr.To, Name: tr.Name, RequiredFields: tr.RequiredFields})
		}
		created, err := items.CreateWorkflow(ctx, tx, spaceID, wf)
		if err != nil {
			return fmt.Errorf("workflow %s: %w", w.Name, err)
		}
		wfIDs[w.Name] = created.ID
	}
	process := wfIDs["Process"]
	if process == "" && len(existing) > 0 {
		process = existing[0].ID
	}
	// Types whose fields create items of other types go after those types.
	ordered := slices.Clone(t.Types)
	creates := func(ty ItemType) bool {
		return slices.ContainsFunc(ty.Fields, func(f Field) bool { return f.CreatesType != "" })
	}
	slices.SortStableFunc(ordered, func(a, b ItemType) int {
		switch {
		case creates(a) == creates(b):
			return 0
		case creates(a):
			return 1
		default:
			return -1
		}
	})
	for _, ty := range ordered {
		if _, err := items.GetType(ctx, tx, spaceID, ty.Key); err == nil {
			continue
		}
		it := items.ItemType{Key: ty.Key, Name: ty.Name, Color: ty.Color, Description: strings.TrimSpace(ty.Description), WorkflowID: process, DueInDays: ty.DueInDays,
			Level: ty.Level, Reporting: ty.Reporting}
		if ty.Workflow != "" {
			it.WorkflowID = wfIDs[ty.Workflow]
		}
		for _, f := range ty.Fields {
			it.Fields = append(it.Fields, items.FieldDef{Key: f.Key, Name: f.Name, Type: f.Type, Options: f.Options, Required: f.Required,
				CreatesType: f.CreatesType, CreatesTitle: f.CreatesTitle, OnReport: f.OnReport})
		}
		if _, err := items.CreateType(ctx, tx, spaceID, it); err != nil {
			return fmt.Errorf("item type %s: %w", ty.Key, err)
		}
	}
	var addPages func(ps []Page, parent *string) error
	addPages = func(ps []Page, parent *string) error {
		for _, p := range ps {
			pg, err := pages.Create(ctx, tx, spaceID, userID, pages.New{ParentID: parent, Title: p.Title, Body: pages.DocFromMarkdown(p.Body, spaceKey)})
			if err != nil {
				return fmt.Errorf("page %q: %w", p.Title, err)
			}
			if p.Status != "" || p.Classification != "" || p.ReviewMonths > 0 {
				in := pages.PropertiesInput{OwnerID: &userID, Status: p.Status, Classification: p.Classification}
				if p.ReviewMonths > 0 {
					m := p.ReviewMonths
					d := today.AddDate(0, m, 0).Format(time.DateOnly)
					in.ReviewIntervalMonths, in.ReviewDate = &m, &d
				}
				if _, err := pages.SetProperties(ctx, tx, pg, in); err != nil {
					return fmt.Errorf("page %q properties: %w", p.Title, err)
				}
				// Controlled documents need approval before changes are published (G-12).
				if _, err := tx.Exec(ctx, `UPDATE pages SET requires_approval = true WHERE id = $1`, pg.ID); err != nil {
					return err
				}
			}
			if err := addPages(p.Children, &pg.ID); err != nil {
				return err
			}
		}
		return nil
	}
	if err := addPages(t.Pages, nil); err != nil {
		return err
	}
	for _, r := range t.Recurring {
		lead := r.LeadDays
		if lead == 0 {
			lead = 14
		}
		start := firstOfNextMonth(today)
		if _, err := recurrences.Create(ctx, tx, spaceID, userID, recurrences.Input{Title: r.Title, Description: strings.TrimSpace(r.Description),
			Type: r.Type, Category: r.Category, RRule: r.RRule, StartDate: start.Format(time.DateOnly), LeadDays: lead, OwnerID: &userID,
			Priority: "medium", Active: true}, today); err != nil {
			return fmt.Errorf("recurring %q: %w", r.Title, err)
		}
	}
	_, err = tx.Exec(ctx, `UPDATE spaces SET template = $2 WHERE id = $1`, spaceID, t.Key)
	return err
}

func firstOfNextMonth(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, time.UTC)
}
