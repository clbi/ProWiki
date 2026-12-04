// Package items stores item types, custom fields, workflows and items
// (spec 4.4, 4.5).
//
// Functions here do not check space permissions; callers use package authz
// first. Transition conditions are checked here because they depend on the
// workflow definition.
package items

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

// Status categories group statuses across workflows.
const (
	CategoryTodo       = "todo"
	CategoryInProgress = "in_progress"
	CategoryDone       = "done"
)

// Status is a step in a workflow.
type Status struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Position int    `json:"position"`
	WIPLimit *int   `json:"wipLimit"`
}

// Transition allows moving an item from one status to another. From and To
// are status names; an empty From means "from any status".
type Transition struct {
	From           string   `json:"from"`
	To             string   `json:"to"`
	Name           string   `json:"name"`
	RequiredRole   *string  `json:"requiredRole"`
	RequiredFields []string `json:"requiredFields"`
}

// Workflow is a set of statuses and the transitions between them. The first
// status is where new items start.
type Workflow struct {
	ID          string       `json:"id"`
	SpaceID     string       `json:"spaceId"`
	Name        string       `json:"name"`
	Statuses    []Status     `json:"statuses"`
	Transitions []Transition `json:"transitions"`
}

// StatusByID returns the status with the given id.
func (w Workflow) StatusByID(id string) (Status, bool) {
	for _, s := range w.Statuses {
		if s.ID == id {
			return s, true
		}
	}
	return Status{}, false
}

// Allowed returns the transition that permits moving from one status to
// another, preferring an exact rule over a "from any" rule.
func (w Workflow) Allowed(fromName, toName string) (Transition, bool) {
	var anyRule *Transition
	for i, t := range w.Transitions {
		if !strings.EqualFold(t.To, toName) {
			continue
		}
		if strings.EqualFold(t.From, fromName) {
			return t, true
		}
		if t.From == "" {
			anyRule = &w.Transitions[i]
		}
	}
	if anyRule != nil {
		return *anyRule, true
	}
	return Transition{}, false
}

var validCategories = map[string]bool{CategoryTodo: true, CategoryInProgress: true, CategoryDone: true}

func (w *Workflow) validate() error {
	w.Name = strings.TrimSpace(w.Name)
	if w.Name == "" || len(w.Name) > 100 {
		return fmt.Errorf("%w: workflow name must be 1 to 100 characters", identity.ErrInvalid)
	}
	if len(w.Statuses) == 0 {
		return fmt.Errorf("%w: a workflow needs at least one status", identity.ErrInvalid)
	}
	names := map[string]bool{}
	for i := range w.Statuses {
		s := &w.Statuses[i]
		s.Name = strings.TrimSpace(s.Name)
		s.Position = i
		if s.Name == "" || len(s.Name) > 60 {
			return fmt.Errorf("%w: status names must be 1 to 60 characters", identity.ErrInvalid)
		}
		if !validCategories[s.Category] {
			return fmt.Errorf("%w: status %q needs a category of todo, in_progress or done", identity.ErrInvalid, s.Name)
		}
		if s.WIPLimit != nil && *s.WIPLimit <= 0 {
			s.WIPLimit = nil
		}
		k := strings.ToLower(s.Name)
		if names[k] {
			return fmt.Errorf("%w: status %q appears twice", identity.ErrInvalid, s.Name)
		}
		names[k] = true
	}
	seen := map[string]bool{}
	for i := range w.Transitions {
		t := &w.Transitions[i]
		t.From, t.To, t.Name = strings.TrimSpace(t.From), strings.TrimSpace(t.To), strings.TrimSpace(t.Name)
		if t.From == "*" {
			t.From = ""
		}
		if (t.From != "" && !names[strings.ToLower(t.From)]) || !names[strings.ToLower(t.To)] {
			return fmt.Errorf("%w: transition %q → %q refers to an unknown status", identity.ErrInvalid, t.From, t.To)
		}
		if strings.EqualFold(t.From, t.To) {
			return fmt.Errorf("%w: a transition must go to a different status", identity.ErrInvalid)
		}
		if t.RequiredRole != nil && *t.RequiredRole != "editor" && *t.RequiredRole != "admin" {
			return fmt.Errorf("%w: required role must be editor or admin", identity.ErrInvalid)
		}
		if t.RequiredFields == nil {
			t.RequiredFields = []string{}
		}
		k := strings.ToLower(t.From) + "\x00" + strings.ToLower(t.To)
		if seen[k] {
			return fmt.Errorf("%w: transition %q → %q appears twice", identity.ErrInvalid, t.From, t.To)
		}
		seen[k] = true
	}
	return nil
}

// ListWorkflows returns the workflows of a space with statuses and transitions.
func ListWorkflows(ctx context.Context, db identity.DB, spaceID string) ([]Workflow, error) {
	rows, err := db.Query(ctx, `SELECT id, space_id, name FROM workflows WHERE space_id = $1 ORDER BY lower(name)`, spaceID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Workflow, error) {
		var w Workflow
		return w, r.Scan(&w.ID, &w.SpaceID, &w.Name)
	})
	if err != nil {
		return nil, err
	}
	for i := range list {
		if err := loadWorkflowParts(ctx, db, &list[i]); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// GetWorkflow returns one workflow.
func GetWorkflow(ctx context.Context, db identity.DB, id string) (Workflow, error) {
	var w Workflow
	err := db.QueryRow(ctx, `SELECT id, space_id, name FROM workflows WHERE id = $1`, id).Scan(&w.ID, &w.SpaceID, &w.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return w, identity.ErrNotFound
	}
	if err != nil {
		return w, err
	}
	return w, loadWorkflowParts(ctx, db, &w)
}

func loadWorkflowParts(ctx context.Context, db identity.DB, w *Workflow) error {
	rows, err := db.Query(ctx, `SELECT id, name, category, position, wip_limit FROM statuses
		WHERE workflow_id = $1 ORDER BY position, lower(name)`, w.ID)
	if err != nil {
		return err
	}
	w.Statuses, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Status])
	if err != nil {
		return err
	}
	rows, err = db.Query(ctx, `SELECT coalesce(f.name, ''), s.name, t.name, t.required_role, t.required_fields
		FROM transitions t JOIN statuses s ON s.id = t.to_status_id LEFT JOIN statuses f ON f.id = t.from_status_id
		WHERE t.workflow_id = $1 ORDER BY f.position NULLS FIRST, s.position`, w.ID)
	if err != nil {
		return err
	}
	w.Transitions, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Transition])
	return err
}

// CreateWorkflow adds a workflow to a space.
func CreateWorkflow(ctx context.Context, db identity.DB, spaceID string, w Workflow) (Workflow, error) {
	if err := w.validate(); err != nil {
		return Workflow{}, err
	}
	err := db.QueryRow(ctx, `INSERT INTO workflows (space_id, name) VALUES ($1, $2) RETURNING id`, spaceID, w.Name).Scan(&w.ID)
	if err := uniqueErr(err, "a workflow with this name already exists"); err != nil {
		return Workflow{}, err
	}
	w.SpaceID = spaceID
	for i := range w.Statuses {
		w.Statuses[i].ID = ""
	}
	if err := saveParts(ctx, db, &w); err != nil {
		return Workflow{}, err
	}
	return w, audit.Record(ctx, db, audit.Entry{Action: "workflow.create", ObjectType: "workflow", ObjectID: w.ID, SpaceID: &spaceID, After: w})
}

// UpdateWorkflow replaces a workflow's name, statuses and transitions.
// Statuses keep their identity by id, so renaming a status keeps its items.
// Removing a status that still has items is rejected.
func UpdateWorkflow(ctx context.Context, db identity.DB, id string, w Workflow) (Workflow, error) {
	if err := w.validate(); err != nil {
		return Workflow{}, err
	}
	before, err := GetWorkflow(ctx, db, id)
	if err != nil {
		return Workflow{}, err
	}
	w.ID, w.SpaceID = before.ID, before.SpaceID
	if _, err := db.Exec(ctx, `UPDATE workflows SET name = $2, updated_at = now() WHERE id = $1`, id, w.Name); err != nil {
		if err := uniqueErr(err, "a workflow with this name already exists"); err != nil {
			return Workflow{}, err
		}
	}

	keep := map[string]bool{}
	for i := range w.Statuses {
		if _, ok := before.StatusByID(w.Statuses[i].ID); ok {
			keep[w.Statuses[i].ID] = true
		} else {
			w.Statuses[i].ID = ""
		}
	}
	for _, s := range before.Statuses {
		if keep[s.ID] {
			continue
		}
		var used bool
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM items WHERE status_id = $1)`, s.ID).Scan(&used); err != nil {
			return Workflow{}, err
		}
		if used {
			return Workflow{}, fmt.Errorf("%w: status %q still has items; move them to another status first", identity.ErrInvalid, s.Name)
		}
	}
	// Clear names first so renames that swap names do not collide.
	if _, err := db.Exec(ctx, `DELETE FROM transitions WHERE workflow_id = $1`, id); err != nil {
		return Workflow{}, err
	}
	if _, err := db.Exec(ctx, `DELETE FROM statuses WHERE workflow_id = $1 AND NOT (id = ANY($2::uuid[]))`, id, keys(keep)); err != nil {
		return Workflow{}, err
	}
	if _, err := db.Exec(ctx, `UPDATE statuses SET name = id::text WHERE workflow_id = $1`, id); err != nil {
		return Workflow{}, err
	}
	if err := saveParts(ctx, db, &w); err != nil {
		return Workflow{}, err
	}
	return w, audit.Record(ctx, db, audit.Entry{Action: "workflow.update", ObjectType: "workflow", ObjectID: id, SpaceID: &w.SpaceID,
		Before: before, After: w})
}

// saveParts writes statuses (insert when ID is empty, else update) and inserts transitions.
func saveParts(ctx context.Context, db identity.DB, w *Workflow) error {
	ids := map[string]string{}
	for i := range w.Statuses {
		s := &w.Statuses[i]
		var err error
		if s.ID == "" {
			err = db.QueryRow(ctx, `INSERT INTO statuses (workflow_id, name, category, position, wip_limit)
				VALUES ($1, $2, $3, $4, $5) RETURNING id`, w.ID, s.Name, s.Category, s.Position, s.WIPLimit).Scan(&s.ID)
		} else {
			_, err = db.Exec(ctx, `UPDATE statuses SET name = $2, category = $3, position = $4, wip_limit = $5 WHERE id = $1`,
				s.ID, s.Name, s.Category, s.Position, s.WIPLimit)
		}
		if err != nil {
			return fmt.Errorf("save status %q: %w", s.Name, err)
		}
		ids[strings.ToLower(s.Name)] = s.ID
	}
	for _, t := range w.Transitions {
		var from *string
		if t.From != "" {
			id := ids[strings.ToLower(t.From)]
			from = &id
		}
		if _, err := db.Exec(ctx, `INSERT INTO transitions (workflow_id, from_status_id, to_status_id, name, required_role, required_fields)
			VALUES ($1, $2, $3, $4, $5, $6)`, w.ID, from, ids[strings.ToLower(t.To)], t.Name, t.RequiredRole, t.RequiredFields); err != nil {
			return fmt.Errorf("save transition: %w", err)
		}
	}
	return nil
}

// DeleteWorkflow removes a workflow that no item type uses.
func DeleteWorkflow(ctx context.Context, db identity.DB, id string) error {
	w, err := GetWorkflow(ctx, db, id)
	if err != nil {
		return err
	}
	var used bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM item_types WHERE workflow_id = $1)`, id).Scan(&used); err != nil {
		return err
	}
	if used {
		return fmt.Errorf("%w: item types still use this workflow", identity.ErrInvalid)
	}
	if _, err := db.Exec(ctx, `DELETE FROM workflows WHERE id = $1`, id); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "workflow.delete", ObjectType: "workflow", ObjectID: id, SpaceID: &w.SpaceID, Before: w})
}

func uniqueErr(err error, msg string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return fmt.Errorf("%w: %s", identity.ErrConflict, msg)
	}
	return err
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
