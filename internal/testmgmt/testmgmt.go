// Package testmgmt runs test management spaces: test cases with
// step-by-step scripts, test cycles that execute them with a result per
// step, defects raised while testing, and the coverage of stories and
// requirements by the test cases that test them.
//
// Test cases, cycles, plans and bugs are items (types in items.TestKit);
// the script, the runs and their defects live in tables of their own.
// Every check of what a person may see or change goes through
// items.Caller: a run can be seen by whoever sees its cycle and test case,
// and changed by whoever may edit its cycle.
package testmgmt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/pages"
)

// SpaceType is the key of the test management space type.
const SpaceType = "test"

// LinkTests is the link type from a test case to what it tests.
const LinkTests = "tests"

// Results of a run and of each step in it.
const (
	NotExecuted = "not_executed"
	InProgress  = "in_progress"
	Pass        = "pass"
	Fail        = "fail"
	Blocked     = "blocked"
)

// Statuses lists the results in the order the UI shows them.
var Statuses = []string{NotExecuted, InProgress, Pass, Fail, Blocked}

// MaxSteps bounds a script.
const MaxSteps = 200

// Step is one step of a test script.
type Step struct {
	Action   string `json:"action"`
	Data     string `json:"data"`
	Expected string `json:"expected"`
}

// StepResult is a step as it was executed in a run.
type StepResult struct {
	Step
	Status string `json:"status"`
	Actual string `json:"actual"`
}

// Ref is an item another one refers to.
type Ref struct {
	Key            string `json:"key"`
	Title          string `json:"title"`
	StatusName     string `json:"statusName"`
	StatusCategory string `json:"statusCategory"`
	TypeKey        string `json:"typeKey"`
	TypeName       string `json:"typeName"`
	TypeColor      string `json:"typeColor"`
}

// Caller works with test management as a person.
type Caller struct {
	p     auth.Principal
	items *items.Caller
}

// As returns the Caller for a principal.
func As(p auth.Principal) *Caller { return &Caller{p: p, items: items.As(p)} }

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func validUUID(s string) bool { return uuidPattern.MatchString(s) }

func validStatus(s string) bool { return slices.Contains(Statuses, s) }

func editable(o items.Opened) error {
	if !o.CanEdit() {
		return fmt.Errorf("%w: you cannot edit items in %s", authz.ErrDenied, o.Item.SpaceKey)
	}
	return nil
}

func requireType(o items.Opened, typeKey, what string) error {
	if o.Item.TypeKey != typeKey {
		return fmt.Errorf("%w: %s is not %s", identity.ErrInvalid, o.Item.Key, what)
	}
	return nil
}

// Steps returns an item's test script.
func Steps(ctx context.Context, db identity.DB, itemID string) ([]Step, error) {
	rows, err := db.Query(ctx, `SELECT action, data, expected FROM test_steps WHERE item_id = $1 ORDER BY position`, itemID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Step])
	if out == nil {
		out = []Step{}
	}
	return out, err
}

// SaveSteps replaces the script of a test case the caller may edit.
func (c *Caller) SaveSteps(ctx context.Context, tx pgx.Tx, tc items.Opened, steps []Step) ([]Step, error) {
	if err := editable(tc); err != nil {
		return nil, err
	}
	if err := requireType(tc, items.TestCaseType, "a test case"); err != nil {
		return nil, err
	}
	if len(steps) > MaxSteps {
		return nil, fmt.Errorf("%w: a test case has at most %d steps", identity.ErrInvalid, MaxSteps)
	}
	clean := make([]Step, 0, len(steps))
	for _, s := range steps {
		s = Step{Action: strings.TrimSpace(s.Action), Data: strings.TrimSpace(s.Data), Expected: strings.TrimSpace(s.Expected)}
		if s.Action == "" && s.Data == "" && s.Expected == "" {
			continue
		}
		if s.Action == "" {
			return nil, fmt.Errorf("%w: every step needs an action", identity.ErrInvalid)
		}
		clean = append(clean, s)
	}
	before, err := Steps(ctx, tx, tc.Item.ID)
	if err != nil {
		return nil, err
	}
	if slices.Equal(before, clean) {
		return clean, nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM test_steps WHERE item_id = $1`, tc.Item.ID); err != nil {
		return nil, err
	}
	for i, s := range clean {
		if _, err := tx.Exec(ctx, `INSERT INTO test_steps (item_id, position, action, data, expected) VALUES ($1, $2, $3, $4, $5)`,
			tc.Item.ID, i, s.Action, s.Data, s.Expected); err != nil {
			return nil, err
		}
	}
	return clean, audit.Record(ctx, tx, audit.Entry{Action: "test.steps", ObjectType: "item", ObjectID: tc.Item.ID, SpaceID: &tc.Item.SpaceID,
		Before: before, After: clean})
}

// Run is a test case in a test cycle with its result.
type Run struct {
	ID          string          `json:"id"`
	Cycle       Ref             `json:"cycle"`
	Case        Ref             `json:"case"`
	CasePrio    string          `json:"casePriority"`
	Folder      string          `json:"folder"`
	Status      string          `json:"status"`
	Assignee    *items.UserRef  `json:"assignee"`
	ExecutedBy  *items.UserRef  `json:"executedBy"`
	ExecutedAt  *time.Time      `json:"executedAt"`
	Environment string          `json:"environment"`
	Comment     string          `json:"comment"`
	Steps       []StepResult    `json:"steps"`
	Defects     []Ref           `json:"defects"`
	UpdatedAt   time.Time       `json:"updatedAt"`
	cycleID     string          // the cycle item
	caseID      string          // the test case item
	stored      json.RawMessage // steps as stored, empty before the first result
}

// runSQL selects runs with their cycle (alias cy, space cs) and case
// (alias i, space s); conditions follow it.
const runSQL = `
	SELECT r.id, r.cycle_id, r.case_id, r.status, r.environment, r.comment, r.steps, r.executed_at, r.updated_at,
		cs.key || '-' || cy.number, cy.title, cst.name, cst.category, ct.key, ct.name, ct.color,
		s.key || '-' || i.number, i.title, ist.name, ist.category, it.key, it.name, it.color, i.priority, coalesce(i.fields->>'folder', ''),
		a.id, a.display_name, e.id, e.display_name
	FROM test_runs r
	JOIN items cy ON cy.id = r.cycle_id JOIN spaces cs ON cs.id = cy.space_id
	JOIN statuses cst ON cst.id = cy.status_id JOIN item_types ct ON ct.id = cy.type_id
	JOIN items i ON i.id = r.case_id JOIN spaces s ON s.id = i.space_id
	JOIN statuses ist ON ist.id = i.status_id JOIN item_types it ON it.id = i.type_id
	LEFT JOIN users a ON a.id = r.assignee_id
	LEFT JOIN users e ON e.id = r.executed_by
	WHERE cy.deleted_at IS NULL AND `

func scanRun(row pgx.CollectableRow) (Run, error) {
	var r Run
	var aID, aName, eID, eName *string
	err := row.Scan(&r.ID, &r.cycleID, &r.caseID, &r.Status, &r.Environment, &r.Comment, &r.stored, &r.ExecutedAt, &r.UpdatedAt,
		&r.Cycle.Key, &r.Cycle.Title, &r.Cycle.StatusName, &r.Cycle.StatusCategory, &r.Cycle.TypeKey, &r.Cycle.TypeName, &r.Cycle.TypeColor,
		&r.Case.Key, &r.Case.Title, &r.Case.StatusName, &r.Case.StatusCategory, &r.Case.TypeKey, &r.Case.TypeName, &r.Case.TypeColor, &r.CasePrio, &r.Folder,
		&aID, &aName, &eID, &eName)
	if aID != nil {
		r.Assignee = &items.UserRef{ID: *aID, DisplayName: *aName}
	}
	if eID != nil {
		r.ExecutedBy = &items.UserRef{ID: *eID, DisplayName: *eName}
	}
	return r, err
}

// runs loads runs matching cond (arguments from $1), keeping only those
// whose test case the caller may see, with steps and defects filled in.
func (c *Caller) runs(ctx context.Context, db identity.DB, cond string, args []any, order string) ([]Run, error) {
	vis, vargs := c.items.Visible(items.Scope{ArgOffset: len(args), IncludeArchived: true})
	rows, err := db.Query(ctx, runSQL+cond+" AND "+vis+" ORDER BY "+order, append(args, vargs...)...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanRun)
	if err != nil {
		return nil, err
	}
	hidden, err := c.items.Hidden(ctx, db)
	if err != nil {
		return nil, err
	}
	folderHidden := map[string]bool{}
	for typeID, keys := range hidden {
		if keys["folder"] {
			folderHidden[typeID] = true
		}
	}
	if len(folderHidden) > 0 {
		for i := range list {
			var typeID string
			if err := db.QueryRow(ctx, `SELECT type_id FROM items WHERE id = $1`, list[i].caseID).Scan(&typeID); err != nil {
				return nil, err
			}
			if folderHidden[typeID] {
				list[i].Folder = ""
			}
		}
	}
	return list, c.fill(ctx, db, list)
}

// fill sets each run's steps (the current script until the first result)
// and the defects the caller may see.
func (c *Caller) fill(ctx context.Context, db identity.DB, list []Run) error {
	scripts := map[string][]Step{}
	ids := make([]string, len(list))
	for i := range list {
		r := &list[i]
		ids[i] = r.ID
		var stored []StepResult
		_ = json.Unmarshal(r.stored, &stored)
		if len(stored) > 0 {
			r.Steps = stored
			continue
		}
		script, ok := scripts[r.caseID]
		if !ok {
			var err error
			if script, err = Steps(ctx, db, r.caseID); err != nil {
				return err
			}
			scripts[r.caseID] = script
		}
		r.Steps = make([]StepResult, len(script))
		for j, s := range script {
			r.Steps[j] = StepResult{Step: s, Status: NotExecuted}
		}
	}
	vis, vargs := c.items.Visible(items.Scope{ArgOffset: 1, IncludeArchived: true})
	defects := map[string][]Ref{}
	rows, err := db.Query(ctx, `
		SELECT d.run_id, s.key || '-' || i.number, i.title, st.name, st.category, t.key, t.name, t.color
		FROM test_run_defects d
		JOIN items i ON i.id = d.item_id JOIN spaces s ON s.id = i.space_id
		JOIN statuses st ON st.id = i.status_id JOIN item_types t ON t.id = i.type_id
		WHERE d.run_id = ANY($1::uuid[]) AND `+vis+` ORDER BY i.created_at`, append([]any{ids}, vargs...)...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var runID string
		var d Ref
		if err := rows.Scan(&runID, &d.Key, &d.Title, &d.StatusName, &d.StatusCategory, &d.TypeKey, &d.TypeName, &d.TypeColor); err != nil {
			rows.Close()
			return err
		}
		defects[runID] = append(defects[runID], d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range list {
		list[i].Defects = defects[list[i].ID]
		if list[i].Defects == nil {
			list[i].Defects = []Ref{}
		}
	}
	return nil
}

// CycleRuns lists the runs of a test cycle in the order they were added.
func (c *Caller) CycleRuns(ctx context.Context, db identity.DB, cycle items.Opened) ([]Run, error) {
	if err := requireType(cycle, items.TestCycleType, "a test cycle"); err != nil {
		return nil, err
	}
	return c.runs(ctx, db, "r.cycle_id = $1", []any{cycle.Item.ID}, "r.position, i.number")
}

// CaseRuns lists the runs of a test case in the cycles the caller may see,
// latest first: the test case's execution history.
func (c *Caller) CaseRuns(ctx context.Context, db identity.DB, tc items.Opened) ([]Run, error) {
	list, err := c.runs(ctx, db, "r.case_id = $1", []any{tc.Item.ID}, "r.executed_at DESC NULLS LAST, r.created_at DESC")
	if err != nil {
		return nil, err
	}
	return c.visibleCycles(ctx, db, list)
}

// visibleCycles drops runs whose cycle the caller may not see.
func (c *Caller) visibleCycles(ctx context.Context, db identity.DB, list []Run) ([]Run, error) {
	if len(list) == 0 {
		return list, nil
	}
	ids := make([]string, len(list))
	for i, r := range list {
		ids[i] = r.cycleID
	}
	vis, vargs := c.items.Visible(items.Scope{ArgOffset: 1, IncludeArchived: true})
	rows, err := db.Query(ctx, `SELECT i.id FROM items i JOIN spaces s ON s.id = i.space_id WHERE i.id = ANY($1::uuid[]) AND `+vis,
		append([]any{ids}, vargs...)...)
	if err != nil {
		return nil, err
	}
	seen, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(list, func(r Run) bool { return !slices.Contains(seen, r.cycleID) }), nil
}

// AddCases adds test cases to a cycle the caller may edit. Cases already
// in the cycle are skipped. It returns how many were added.
func (c *Caller) AddCases(ctx context.Context, tx pgx.Tx, cycle items.Opened, keys []string) (int, error) {
	if err := editable(cycle); err != nil {
		return 0, err
	}
	if err := requireType(cycle, items.TestCycleType, "a test cycle"); err != nil {
		return 0, err
	}
	if len(keys) > 500 {
		return 0, fmt.Errorf("%w: add at most 500 test cases at a time", identity.ErrInvalid)
	}
	var pos int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(position) + 1, 0) FROM test_runs WHERE cycle_id = $1`, cycle.Item.ID).Scan(&pos); err != nil {
		return 0, err
	}
	added := 0
	var addedKeys []string
	for _, k := range keys {
		tc, err := c.items.Open(ctx, tx, strings.TrimSpace(k))
		if errors.Is(err, identity.ErrNotFound) {
			return 0, fmt.Errorf("%w: item %s not found", identity.ErrInvalid, k)
		}
		if err != nil {
			return 0, err
		}
		if err := requireType(tc, items.TestCaseType, "a test case"); err != nil {
			return 0, err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO test_runs (cycle_id, case_id, position) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
			cycle.Item.ID, tc.Item.ID, pos)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() > 0 {
			added++
			pos++
			addedKeys = append(addedKeys, tc.Item.Key)
		}
	}
	if added == 0 {
		return 0, nil
	}
	return added, audit.Record(ctx, tx, audit.Entry{Action: "test.cycle.add", ObjectType: "item", ObjectID: cycle.Item.ID, SpaceID: &cycle.Item.SpaceID,
		After: map[string]any{"cases": addedKeys}})
}

// OpenedRun is a run the caller may see, with its cycle.
type OpenedRun struct {
	Run   Run
	Cycle items.Opened
	c     *Caller
}

// OpenRun finds a run the caller may see: they must see both its cycle
// and its test case.
func (c *Caller) OpenRun(ctx context.Context, db identity.DB, id string) (OpenedRun, error) {
	if !validUUID(id) {
		return OpenedRun{}, identity.ErrNotFound
	}
	var cycleKey string
	err := db.QueryRow(ctx, `SELECT s.key || '-' || i.number FROM test_runs r JOIN items i ON i.id = r.cycle_id JOIN spaces s ON s.id = i.space_id
		WHERE r.id = $1`, id).Scan(&cycleKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return OpenedRun{}, identity.ErrNotFound
	}
	if err != nil {
		return OpenedRun{}, err
	}
	cycle, err := c.items.Open(ctx, db, cycleKey)
	if err != nil {
		return OpenedRun{}, err
	}
	list, err := c.runs(ctx, db, "r.id = $1", []any{id}, "r.id")
	if err != nil {
		return OpenedRun{}, err
	}
	if len(list) == 0 {
		return OpenedRun{}, identity.ErrNotFound
	}
	return OpenedRun{Run: list[0], Cycle: cycle, c: c}, nil
}

// Patch changes a run. Nil fields stay as they are.
type Patch struct {
	Status      *string `json:"status"`
	Comment     *string `json:"comment"`
	Environment *string `json:"environment"`
	// AssigneeID "" clears the assignee.
	AssigneeID *string `json:"assigneeId"`
	// Steps are the step results, in the order of the run's steps: status
	// and actual result of each. Extra entries are ignored.
	Steps []struct {
		Status string `json:"status"`
		Actual string `json:"actual"`
	} `json:"steps"`
}

// Derive gives the result of a run from its step results: a failed step
// fails it, a blocked step blocks it, all steps passed passes it, and some
// results so far make it in progress.
func Derive(steps []StepResult) string {
	if len(steps) == 0 {
		return NotExecuted
	}
	done, pass, blocked := 0, 0, false
	for _, s := range steps {
		switch s.Status {
		case Fail:
			return Fail
		case Blocked:
			blocked = true
		case Pass:
			pass++
		}
		if s.Status != NotExecuted {
			done++
		}
	}
	if blocked {
		return Blocked
	}
	switch {
	case pass == len(steps):
		return Pass
	case done > 0:
		return InProgress
	}
	return NotExecuted
}

// Save records a result. Recording step results without a status derives
// the status from them. Results are kept with the steps as they were
// executed, so later changes to the script do not change past runs.
func (o OpenedRun) Save(ctx context.Context, tx pgx.Tx, p Patch, now time.Time) (Run, error) {
	if err := editable(o.Cycle); err != nil {
		return Run{}, err
	}
	r := o.Run
	before := r
	if p.Steps != nil {
		for i, s := range p.Steps {
			if i >= len(r.Steps) {
				break
			}
			if !validStatus(s.Status) {
				return Run{}, fmt.Errorf("%w: unknown step result %q", identity.ErrInvalid, s.Status)
			}
			r.Steps[i].Status = s.Status
			r.Steps[i].Actual = strings.TrimSpace(s.Actual)
		}
		if p.Status == nil {
			st := Derive(r.Steps)
			p.Status = &st
		}
	}
	if p.Status != nil {
		if !validStatus(*p.Status) {
			return Run{}, fmt.Errorf("%w: status must be one of %s", identity.ErrInvalid, strings.Join(Statuses, ", "))
		}
		r.Status = *p.Status
	}
	if p.Comment != nil {
		r.Comment = strings.TrimSpace(*p.Comment)
	}
	if p.Environment != nil {
		r.Environment = strings.TrimSpace(*p.Environment)
	}
	var assignee *string
	if r.Assignee != nil {
		assignee = &r.Assignee.ID
	}
	if p.AssigneeID != nil {
		assignee = nil
		if *p.AssigneeID != "" {
			if !validUUID(*p.AssigneeID) {
				return Run{}, fmt.Errorf("%w: unknown assignee", identity.ErrInvalid)
			}
			assignee = p.AssigneeID
		}
	}
	executed := p.Steps != nil || (p.Status != nil && *p.Status != before.Status)
	var steps any = before.stored
	if p.Steps != nil {
		steps = r.Steps
	}
	q := `UPDATE test_runs SET status = $2, comment = $3, environment = $4, assignee_id = $5, steps = $6, updated_at = $7`
	args := []any{r.ID, r.Status, r.Comment, r.Environment, assignee, steps, now}
	if executed {
		q += `, executed_by = $8, executed_at = $7`
		args = append(args, o.c.p.User.ID)
		if r.Status == NotExecuted {
			q = strings.Replace(q, `, executed_by = $8, executed_at = $7`, `, executed_by = NULL, executed_at = NULL`, 1)
			args = args[:7]
		}
	}
	if _, err := tx.Exec(ctx, q+` WHERE id = $1`, args...); err != nil {
		if strings.Contains(err.Error(), "test_runs_assignee_id_fkey") {
			return Run{}, fmt.Errorf("%w: unknown assignee", identity.ErrInvalid)
		}
		return Run{}, err
	}
	if err := audit.Record(ctx, tx, audit.Entry{Action: "test.run", ObjectType: "test_run", ObjectID: r.ID, SpaceID: &o.Cycle.Item.SpaceID,
		Before: map[string]any{"status": before.Status, "case": before.Case.Key, "cycle": before.Cycle.Key},
		After:  map[string]any{"status": r.Status, "case": r.Case.Key, "cycle": r.Cycle.Key, "comment": r.Comment, "environment": r.Environment}}); err != nil {
		return Run{}, err
	}
	return o.reload(ctx, tx)
}

func (o OpenedRun) reload(ctx context.Context, db identity.DB) (Run, error) {
	list, err := o.c.runs(ctx, db, "r.id = $1", []any{o.Run.ID}, "r.id")
	if err != nil {
		return Run{}, err
	}
	if len(list) == 0 {
		return Run{}, identity.ErrNotFound
	}
	return list[0], nil
}

// Remove takes the test case out of the cycle, with its result.
func (o OpenedRun) Remove(ctx context.Context, tx pgx.Tx) error {
	if err := editable(o.Cycle); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM test_runs WHERE id = $1`, o.Run.ID); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Entry{Action: "test.cycle.remove", ObjectType: "item", ObjectID: o.Cycle.Item.ID, SpaceID: &o.Cycle.Item.SpaceID,
		Before: map[string]any{"case": o.Run.Case.Key, "status": o.Run.Status}})
}

// LinkDefect records an existing item the caller may see as a defect
// found by the run.
func (o OpenedRun) LinkDefect(ctx context.Context, tx pgx.Tx, key string) (Run, error) {
	if err := editable(o.Cycle); err != nil {
		return Run{}, err
	}
	d, err := o.c.items.Open(ctx, tx, strings.TrimSpace(key))
	if errors.Is(err, identity.ErrNotFound) {
		return Run{}, fmt.Errorf("%w: item %s not found", identity.ErrInvalid, key)
	}
	if err != nil {
		return Run{}, err
	}
	if err := o.addDefect(ctx, tx, d.Item); err != nil {
		return Run{}, err
	}
	return o.reload(ctx, tx)
}

// RaiseDefect creates a bug in the cycle's space from the run, describing
// the failed steps, and records it as a defect of the run.
func (o OpenedRun) RaiseDefect(ctx context.Context, tx pgx.Tx, title string) (Run, error) {
	if err := editable(o.Cycle); err != nil {
		return Run{}, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Failed: " + o.Run.Case.Title
	}
	r := o.Run
	var b strings.Builder
	fmt.Fprintf(&b, "Found while running %s %s in test cycle %s %s.\n\n", r.Case.Key, r.Case.Title, r.Cycle.Key, r.Cycle.Title)
	if r.Environment != "" {
		fmt.Fprintf(&b, "Environment: %s\n\n", r.Environment)
	}
	for i, s := range r.Steps {
		if s.Status != Fail && s.Status != Blocked {
			continue
		}
		fmt.Fprintf(&b, "## Step %d: %s\n", i+1, s.Action)
		if s.Data != "" {
			fmt.Fprintf(&b, "- Test data: %s\n", s.Data)
		}
		if s.Expected != "" {
			fmt.Fprintf(&b, "- Expected: %s\n", s.Expected)
		}
		if s.Actual != "" {
			fmt.Fprintf(&b, "- Actual: %s\n", s.Actual)
		}
		b.WriteString("\n")
	}
	if r.Comment != "" {
		fmt.Fprintf(&b, "%s\n", r.Comment)
	}
	typ := items.BugType
	if _, err := items.GetType(ctx, tx, o.Cycle.Item.SpaceID, typ); errors.Is(err, identity.ErrNotFound) {
		typ = "task"
	} else if err != nil {
		return Run{}, err
	}
	bug, err := o.c.items.Create(ctx, tx, o.Cycle.Item.SpaceID, items.New{Type: typ, Title: title,
		Description: pages.DocFromMarkdown(b.String(), o.Cycle.Item.SpaceKey), Priority: "high"})
	if err != nil {
		return Run{}, err
	}
	if err := o.addDefect(ctx, tx, bug); err != nil {
		return Run{}, err
	}
	return o.reload(ctx, tx)
}

func (o OpenedRun) addDefect(ctx context.Context, tx pgx.Tx, d items.Item) error {
	if _, err := tx.Exec(ctx, `INSERT INTO test_run_defects (run_id, item_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, o.Run.ID, d.ID); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Entry{Action: "test.defect.add", ObjectType: "test_run", ObjectID: o.Run.ID, SpaceID: &o.Cycle.Item.SpaceID,
		After: map[string]any{"defect": d.Key, "case": o.Run.Case.Key, "cycle": o.Run.Cycle.Key}})
}

// UnlinkDefect removes a defect from the run; the item itself stays.
func (o OpenedRun) UnlinkDefect(ctx context.Context, tx pgx.Tx, key string) (Run, error) {
	if err := editable(o.Cycle); err != nil {
		return Run{}, err
	}
	d, err := items.GetByKey(ctx, tx, key)
	if err != nil {
		return Run{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM test_run_defects WHERE run_id = $1 AND item_id = $2`, o.Run.ID, d.ID); err != nil {
		return Run{}, err
	}
	if err := audit.Record(ctx, tx, audit.Entry{Action: "test.defect.remove", ObjectType: "test_run", ObjectID: o.Run.ID, SpaceID: &o.Cycle.Item.SpaceID,
		Before: map[string]any{"defect": d.Key}}); err != nil {
		return Run{}, err
	}
	return o.reload(ctx, tx)
}

// LastRun is the latest result of a test case.
type LastRun struct {
	Status     string     `json:"status"`
	CycleKey   string     `json:"cycleKey"`
	ExecutedAt *time.Time `json:"executedAt"`
}

// Case is a test case in the library.
type Case struct {
	Ref
	Priority  string   `json:"priority"`
	Labels    []string `json:"labels"`
	Folder    string   `json:"folder"`
	Component string   `json:"component"`
	Steps     int      `json:"steps"`
	// Covers are the items the test case tests.
	Covers  []Ref    `json:"covers"`
	LastRun *LastRun `json:"lastRun"`
	id      string
}

// Cases lists the test cases in a space the caller may see, with what they
// cover and their latest result in a cycle the caller may see.
func (c *Caller) Cases(ctx context.Context, db identity.DB, spaceID string) ([]Case, error) {
	vis, vargs := c.items.Visible(items.Scope{ArgOffset: 1, SpaceID: spaceID})
	rows, err := db.Query(ctx, `
		SELECT i.id, s.key || '-' || i.number, i.title, st.name, st.category, t.key, t.name, t.color, t.id, i.priority, i.labels, i.fields,
			(SELECT count(*) FROM test_steps x WHERE x.item_id = i.id)
		FROM items i JOIN spaces s ON s.id = i.space_id JOIN statuses st ON st.id = i.status_id JOIN item_types t ON t.id = i.type_id
		WHERE t.key = $1 AND `+vis+` ORDER BY i.number`, append([]any{items.TestCaseType}, vargs...)...)
	if err != nil {
		return nil, err
	}
	hidden, err := c.items.Hidden(ctx, db)
	if err != nil {
		return nil, err
	}
	var list []Case
	for rows.Next() {
		var x Case
		var typeID string
		var fields map[string]any
		if err := rows.Scan(&x.id, &x.Key, &x.Title, &x.StatusName, &x.StatusCategory, &x.TypeKey, &x.TypeName, &x.TypeColor, &typeID,
			&x.Priority, &x.Labels, &fields, &x.Steps); err != nil {
			rows.Close()
			return nil, err
		}
		if !hidden[typeID]["folder"] {
			x.Folder, _ = fields["folder"].(string)
		}
		if !hidden[typeID]["component"] {
			x.Component, _ = fields["component"].(string)
		}
		if x.Labels == nil {
			x.Labels = []string{}
		}
		list = append(list, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return []Case{}, nil
	}
	ids := make([]string, len(list))
	for i, x := range list {
		ids[i] = x.id
	}
	covers, err := c.links(ctx, db, ids, true)
	if err != nil {
		return nil, err
	}
	last, err := c.lastRuns(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].Covers = covers[list[i].id]
		if list[i].Covers == nil {
			list[i].Covers = []Ref{}
		}
		list[i].LastRun = last[list[i].id]
	}
	return list, nil
}

// links maps item ids to the items they reach with "tests" links that the
// caller may see: what they test (outward) or what tests them.
func (c *Caller) links(ctx context.Context, db identity.DB, ids []string, outward bool) (map[string][]Ref, error) {
	from, to := "l.source_id", "l.target_id"
	if !outward {
		from, to = to, from
	}
	vis, vargs := c.items.Visible(items.Scope{ArgOffset: 2, IncludeArchived: true})
	rows, err := db.Query(ctx, `
		SELECT `+from+`, s.key || '-' || i.number, i.title, st.name, st.category, t.key, t.name, t.color
		FROM item_links l JOIN items i ON i.id = `+to+` JOIN spaces s ON s.id = i.space_id
		JOIN statuses st ON st.id = i.status_id JOIN item_types t ON t.id = i.type_id
		WHERE l.type = $1 AND `+from+` = ANY($2::uuid[]) AND `+vis+` ORDER BY s.key, i.number`,
		append([]any{LinkTests, ids}, vargs...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]Ref{}
	for rows.Next() {
		var id string
		var r Ref
		if err := rows.Scan(&id, &r.Key, &r.Title, &r.StatusName, &r.StatusCategory, &r.TypeKey, &r.TypeName, &r.TypeColor); err != nil {
			return nil, err
		}
		out[id] = append(out[id], r)
	}
	return out, rows.Err()
}

// lastRuns maps test case ids to their latest executed run in a cycle the
// caller may see.
func (c *Caller) lastRuns(ctx context.Context, db identity.DB, ids []string) (map[string]*LastRun, error) {
	vis, vargs := c.items.Visible(items.Scope{Item: "cy", Space: "cs", ArgOffset: 1, IncludeArchived: true})
	rows, err := db.Query(ctx, `
		SELECT DISTINCT ON (r.case_id) r.case_id, r.status, cs.key || '-' || cy.number, r.executed_at
		FROM test_runs r JOIN items cy ON cy.id = r.cycle_id JOIN spaces cs ON cs.id = cy.space_id
		WHERE r.case_id = ANY($1::uuid[]) AND r.executed_at IS NOT NULL AND `+vis+`
		ORDER BY r.case_id, r.executed_at DESC`, append([]any{ids}, vargs...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*LastRun{}
	for rows.Next() {
		var id string
		var l LastRun
		if err := rows.Scan(&id, &l.Status, &l.CycleKey, &l.ExecutedAt); err != nil {
			return nil, err
		}
		out[id] = &l
	}
	return out, rows.Err()
}

// Covering is a test case that tests an item, with its latest result.
type Covering struct {
	Ref
	LastRun *LastRun `json:"lastRun"`
}

// Coverage lists the test cases that test an item, with their latest
// results, for the item's test coverage panel.
func (c *Caller) Coverage(ctx context.Context, db identity.DB, it items.Opened) ([]Covering, error) {
	refs, err := c.links(ctx, db, []string{it.Item.ID}, false)
	if err != nil {
		return nil, err
	}
	list := refs[it.Item.ID]
	out := make([]Covering, 0, len(list))
	if len(list) == 0 {
		return out, nil
	}
	ids := make([]string, len(list))
	byKey := map[string]string{}
	for i, r := range list {
		x, err := items.GetByKey(ctx, db, r.Key)
		if err != nil {
			return nil, err
		}
		ids[i] = x.ID
		byKey[r.Key] = x.ID
	}
	last, err := c.lastRuns(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range list {
		out = append(out, Covering{Ref: r, LastRun: last[byKey[r.Key]]})
	}
	return out, nil
}

// Counts are the runs of a cycle per result.
type Counts map[string]int

// Cycle is a test cycle with its progress.
type Cycle struct {
	Ref
	Plan        *Ref           `json:"plan"`
	Environment string         `json:"environment"`
	Version     string         `json:"version"`
	StartDate   *string        `json:"startDate"`
	DueDate     *string        `json:"dueDate"`
	Assignee    *items.UserRef `json:"assignee"`
	Total       int            `json:"total"`
	Counts      Counts         `json:"counts"`
}

// Cycles lists the test cycles in a space the caller may see, with the
// number of runs per result. Runs of test cases hidden from the caller
// are not counted.
func (c *Caller) Cycles(ctx context.Context, db identity.DB, spaceID string) ([]Cycle, error) {
	vis, vargs := c.items.Visible(items.Scope{ArgOffset: 1, SpaceID: spaceID})
	rows, err := db.Query(ctx, `
		SELECT i.id, s.key || '-' || i.number, i.title, st.name, st.category, t.key, t.name, t.color, t.id, i.fields,
			i.start_date::text, i.due_date::text, a.id, a.display_name, p.number, p.title
		FROM items i JOIN spaces s ON s.id = i.space_id JOIN statuses st ON st.id = i.status_id JOIN item_types t ON t.id = i.type_id
		LEFT JOIN users a ON a.id = i.assignee_id
		LEFT JOIN items p ON p.id = i.parent_id AND p.deleted_at IS NULL
		WHERE t.key = $1 AND `+vis+` ORDER BY st.category = 'done', i.due_date NULLS LAST, i.number DESC`,
		append([]any{items.TestCycleType}, vargs...)...)
	if err != nil {
		return nil, err
	}
	hidden, err := c.items.Hidden(ctx, db)
	if err != nil {
		return nil, err
	}
	var list []Cycle
	var ids []string
	for rows.Next() {
		var x Cycle
		var id, typeID string
		var fields map[string]any
		var aID, aName *string
		var pNum *int64
		var pTitle *string
		if err := rows.Scan(&id, &x.Key, &x.Title, &x.StatusName, &x.StatusCategory, &x.TypeKey, &x.TypeName, &x.TypeColor, &typeID, &fields,
			&x.StartDate, &x.DueDate, &aID, &aName, &pNum, &pTitle); err != nil {
			rows.Close()
			return nil, err
		}
		if !hidden[typeID]["environment"] {
			x.Environment, _ = fields["environment"].(string)
		}
		if !hidden[typeID]["version"] {
			x.Version, _ = fields["version"].(string)
		}
		if aID != nil {
			x.Assignee = &items.UserRef{ID: *aID, DisplayName: *aName}
		}
		if pNum != nil {
			x.Plan = &Ref{Key: x.Key[:strings.LastIndex(x.Key, "-")] + "-" + strconv.FormatInt(*pNum, 10), Title: *pTitle}
		}
		x.Counts = Counts{}
		list = append(list, x)
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return []Cycle{}, nil
	}
	cvis, cargs := c.items.Visible(items.Scope{ArgOffset: 1, IncludeArchived: true})
	rows, err = db.Query(ctx, `
		SELECT r.cycle_id, r.status, count(*) FROM test_runs r JOIN items i ON i.id = r.case_id JOIN spaces s ON s.id = i.space_id
		WHERE r.cycle_id = ANY($1::uuid[]) AND `+cvis+` GROUP BY 1, 2`, append([]any{ids}, cargs...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, status string
		var n int
		if err := rows.Scan(&id, &status, &n); err != nil {
			return nil, err
		}
		i := slices.Index(ids, id)
		list[i].Counts[status] += n
		list[i].Total += n
	}
	return list, rows.Err()
}

// OpenRunIn finds the run of a test case in a test cycle, by their keys,
// for the caller (as OpenRun).
func (c *Caller) OpenRunIn(ctx context.Context, db identity.DB, cycleKey, caseKey string) (OpenedRun, error) {
	cycle, err := c.items.Open(ctx, db, strings.TrimSpace(cycleKey))
	if err != nil {
		return OpenedRun{}, err
	}
	tc, err := c.items.Open(ctx, db, strings.TrimSpace(caseKey))
	if err != nil {
		return OpenedRun{}, err
	}
	var id string
	err = db.QueryRow(ctx, `SELECT id FROM test_runs WHERE cycle_id = $1 AND case_id = $2`, cycle.Item.ID, tc.Item.ID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return OpenedRun{}, fmt.Errorf("%w: %s is not in test cycle %s; add it first", identity.ErrInvalid, tc.Item.Key, cycle.Item.Key)
	}
	if err != nil {
		return OpenedRun{}, err
	}
	return c.OpenRun(ctx, db, id)
}

// Tested lists the items a test case tests that the caller may see.
func (c *Caller) Tested(ctx context.Context, db identity.DB, tc items.Opened) ([]Ref, error) {
	refs, err := c.links(ctx, db, []string{tc.Item.ID}, true)
	if err != nil {
		return nil, err
	}
	if refs[tc.Item.ID] == nil {
		return []Ref{}, nil
	}
	return refs[tc.Item.ID], nil
}
