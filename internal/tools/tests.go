package tools

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/testmgmt"
)

// Test management tools (package testmgmt): test case library, scripts,
// cycles, results, defects and coverage. They call testmgmt directly as the
// user. Test cases, cycles and plans are created with create_item.

var testStatusValues = []string{testmgmt.NotExecuted, testmgmt.InProgress, testmgmt.Pass, testmgmt.Fail, testmgmt.Blocked}

var testTools = []Tool{
	{
		Name:  "list_test_cases",
		Title: "List test cases",
		Description: "Lists the test cases of a test management space with folder, priority, status, number of steps, " +
			"the items each tests and its latest result. Create test cases with create_item (type test-case, folder in fields).",
		Schema: object(map[string]any{
			"space":  str("Space key of a test management space."),
			"folder": str("Optional folder, such as Billing; includes its subfolders."),
		}, "space"),
		Run: listTestCases,
	},
	{
		Name:  "get_test_case",
		Title: "Get test case",
		Description: "Reads a test case's script (steps with action, test data and expected result), what it tests, " +
			"and its results in every test cycle, latest first. Use get_item for its other fields.",
		Schema: object(map[string]any{"key": str("Test case key, such as QA-5.")}, "key"),
		Run:    getTestCase,
	},
	{
		Name:  "list_test_cycles",
		Title: "List test cycles",
		Description: "Lists the test cycles of a test management space with their test plan, environment, version, dates " +
			"and how many test cases passed, failed, are blocked or not run yet. Create cycles and plans with create_item " +
			"(type test-cycle or test-plan; a cycle's parent is its plan).",
		Schema: object(map[string]any{"space": str("Space key of a test management space.")}, "space"),
		Run:    listTestCycles,
	},
	{
		Name:        "get_test_cycle",
		Title:       "Get test cycle",
		Description: "Lists the test cases in a test cycle with their result, steps with step results, environment, comment, who ran them and defects.",
		Schema:      object(map[string]any{"key": str("Test cycle key, such as QA-10.")}, "key"),
		Run:         getTestCycle,
	},
	{
		Name:        "get_test_coverage",
		Title:       "Get test coverage",
		Description: "Lists the test cases that test an item (a story, requirement or control linked with \"tests\"), with their latest results.",
		Schema:      object(map[string]any{"key": str("Item key, such as PROD-12.")}, "key"),
		Run:         getTestCoverage,
	},
	{
		Name:  "save_test_steps",
		Title: "Save test steps",
		Write: true,
		Description: "Replaces the script of a test case: the steps in order, each with an action, optional test data and the expected result. " +
			"Pass every step, not only new ones.",
		Schema: object(map[string]any{
			"key": str("Test case key."),
			"steps": map[string]any{"type": "array", "maxItems": testmgmt.MaxSteps, "description": "All steps, in order.",
				"items": object(map[string]any{
					"action":   str("What the tester does."),
					"data":     str("Optional test data."),
					"expected": str("Expected result."),
				}, "action")},
		}, "key", "steps"),
		Run: saveTestSteps,
	},
	{
		Name:        "add_to_test_cycle",
		Title:       "Add test cases to cycle",
		Write:       true,
		Description: "Adds test cases to a test cycle so they can be run. Cases already in the cycle are skipped.",
		Schema: object(map[string]any{
			"cycle": str("Test cycle key."),
			"cases": strList("Test case keys."),
		}, "cycle", "cases"),
		Run: addToTestCycle,
	},
	{
		Name:  "record_test_result",
		Title: "Record test result",
		Write: true,
		Description: "Records the result of a test case in a test cycle. Pass step results (in step order) and the overall status follows " +
			"from them (a failed step fails it, a blocked one blocks it, all passed passes it), or pass status yourself. Only what you pass changes.",
		Schema: object(map[string]any{
			"cycle":       str("Test cycle key."),
			"case":        str("Test case key."),
			"status":      enum("Optional overall result.", testStatusValues...),
			"environment": str("Optional environment, such as Staging or Chrome 131."),
			"comment":     str("Optional comment."),
			"steps": map[string]any{"type": "array", "description": "Optional result of each step, in order.",
				"items": object(map[string]any{
					"status": enum("Step result.", testStatusValues...),
					"actual": str("Optional actual result."),
				}, "status")},
		}, "cycle", "case"),
		Run: recordTestResult,
	},
	{
		Name:  "add_test_defect",
		Title: "Add test defect",
		Write: true,
		Description: "Records a defect for a test case's run in a test cycle: links an existing item (key), or raises a new bug " +
			"in the test space with the failed steps (title optional).",
		Schema: object(map[string]any{
			"cycle": str("Test cycle key."),
			"case":  str("Test case key."),
			"key":   str("Optional key of an existing bug to link."),
			"title": str("Optional title of the new bug, when key is not given."),
		}, "cycle", "case"),
		Run: addTestDefect,
	},
}

// testRun is a run as the tools show it.
type testRun struct {
	ID          string                `json:"id"`
	Cycle       string                `json:"cycle"`
	CycleTitle  string                `json:"cycleTitle"`
	Case        string                `json:"case"`
	CaseTitle   string                `json:"caseTitle"`
	Status      string                `json:"status"`
	Environment string                `json:"environment,omitempty"`
	Comment     string                `json:"comment,omitempty"`
	ExecutedBy  string                `json:"executedBy,omitempty"`
	ExecutedAt  string                `json:"executedAt,omitempty"`
	Assignee    string                `json:"assignee,omitempty"`
	Steps       []testmgmt.StepResult `json:"steps,omitempty"`
	Defects     []string              `json:"defects,omitempty"`
}

func slimRun(r testmgmt.Run, withSteps bool) testRun {
	out := testRun{ID: r.ID, Cycle: r.Cycle.Key, CycleTitle: r.Cycle.Title, Case: r.Case.Key, CaseTitle: r.Case.Title, Status: r.Status,
		Environment: r.Environment, Comment: r.Comment}
	if r.ExecutedBy != nil {
		out.ExecutedBy = r.ExecutedBy.DisplayName
	}
	if r.ExecutedAt != nil {
		out.ExecutedAt = r.ExecutedAt.UTC().Format("2006-01-02T15:04Z")
	}
	if r.Assignee != nil {
		out.Assignee = r.Assignee.DisplayName
	}
	if withSteps {
		out.Steps = r.Steps
	}
	for _, d := range r.Defects {
		out.Defects = append(out.Defects, d.Key+" "+d.Title+" ("+d.StatusName+")")
	}
	return out
}

func keyArg(args json.RawMessage) (string, error) {
	var a struct {
		Key string `json:"key"`
	}
	if err := decode(args, &a); err != nil {
		return "", err
	}
	return strings.TrimSpace(a.Key), required("key", a.Key)
}

func listTestCases(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct{ Space, Folder string }
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("space", a.Space); err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	type row struct {
		Key      string   `json:"key"`
		Title    string   `json:"title"`
		Status   string   `json:"status"`
		Priority string   `json:"priority"`
		Folder   string   `json:"folder,omitempty"`
		Steps    int      `json:"steps"`
		Tests    []string `json:"tests,omitempty"`
		Last     string   `json:"lastResult"`
		LastIn   string   `json:"lastCycle,omitempty"`
	}
	out := []row{}
	err = env.read(func(db identity.DB) error {
		sid, err := visibleSpace(ctx, db, p, a.Space)
		if err != nil {
			return err
		}
		list, err := testmgmt.As(p).Cases(ctx, db, sid)
		if err != nil {
			return err
		}
		folder := strings.Trim(strings.TrimSpace(a.Folder), "/")
		for _, c := range list {
			f := strings.Trim(c.Folder, "/ ")
			if folder != "" && f != folder && !strings.HasPrefix(f, folder+"/") {
				continue
			}
			r := row{Key: c.Key, Title: c.Title, Status: c.StatusName, Priority: c.Priority, Folder: c.Folder, Steps: c.Steps, Last: testmgmt.NotExecuted}
			for _, x := range c.Covers {
				r.Tests = append(r.Tests, x.Key)
			}
			if c.LastRun != nil {
				r.Last, r.LastIn = c.LastRun.Status, c.LastRun.CycleKey
			}
			out = append(out, r)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"testCases": out, "count": len(out)}, nil
}

func getTestCase(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	key, err := keyArg(args)
	if err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	err = env.read(func(db identity.DB) error {
		tc, err := items.As(p).Open(ctx, db, key)
		if err != nil {
			return err
		}
		if tc.Item.TypeKey != items.TestCaseType {
			return argErr("%s is a %s, not a test case", tc.Item.Key, tc.Item.TypeName)
		}
		steps, err := testmgmt.Steps(ctx, db, tc.Item.ID)
		if err != nil {
			return err
		}
		runs, err := testmgmt.As(p).CaseRuns(ctx, db, tc)
		if err != nil {
			return err
		}
		ex := make([]testRun, len(runs))
		for i, r := range runs {
			ex[i] = slimRun(r, false)
		}
		tested, err := testmgmt.As(p).Tested(ctx, db, tc)
		if err != nil {
			return err
		}
		tests := []string{}
		for _, r := range tested {
			tests = append(tests, r.Key+" "+r.Title)
		}
		out = map[string]any{"key": tc.Item.Key, "title": tc.Item.Title, "status": tc.Item.StatusName, "priority": tc.Item.Priority,
			"fields": tc.Item.Fields, "tests": tests, "steps": steps, "executions": ex, "link": env.link("/spaces/" + tc.Item.SpaceKey + "/items/" + tc.Item.Key)}
		return nil
	})
	return out, err
}

func listTestCycles(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct{ Space string }
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("space", a.Space); err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var list []testmgmt.Cycle
	err = env.read(func(db identity.DB) error {
		sid, err := visibleSpace(ctx, db, p, a.Space)
		if err != nil {
			return err
		}
		list, err = testmgmt.As(p).Cycles(ctx, db, sid)
		return err
	})
	if err != nil {
		return nil, err
	}
	type row struct {
		Key         string         `json:"key"`
		Title       string         `json:"title"`
		Status      string         `json:"status"`
		Plan        string         `json:"plan,omitempty"`
		Environment string         `json:"environment,omitempty"`
		Version     string         `json:"version,omitempty"`
		StartDate   *string        `json:"startDate,omitempty"`
		DueDate     *string        `json:"dueDate,omitempty"`
		Total       int            `json:"testCases"`
		Counts      map[string]int `json:"results"`
	}
	out := make([]row, len(list))
	for i, c := range list {
		out[i] = row{Key: c.Key, Title: c.Title, Status: c.StatusName, Environment: c.Environment, Version: c.Version,
			StartDate: c.StartDate, DueDate: c.DueDate, Total: c.Total, Counts: c.Counts}
		if c.Plan != nil {
			out[i].Plan = c.Plan.Key + " " + c.Plan.Title
		}
	}
	return map[string]any{"testCycles": out}, nil
}

func getTestCycle(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	key, err := keyArg(args)
	if err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	err = env.read(func(db identity.DB) error {
		cy, err := items.As(p).Open(ctx, db, key)
		if err != nil {
			return err
		}
		if cy.Item.TypeKey != items.TestCycleType {
			return argErr("%s is a %s, not a test cycle", cy.Item.Key, cy.Item.TypeName)
		}
		runs, err := testmgmt.As(p).CycleRuns(ctx, db, cy)
		if err != nil {
			return err
		}
		list := make([]testRun, len(runs))
		counts := map[string]int{}
		for i, r := range runs {
			list[i] = slimRun(r, true)
			counts[r.Status]++
		}
		out = map[string]any{"key": cy.Item.Key, "title": cy.Item.Title, "status": cy.Item.StatusName, "fields": cy.Item.Fields,
			"results": counts, "runs": list, "link": env.link("/spaces/" + cy.Item.SpaceKey + "/items/" + cy.Item.Key)}
		return nil
	})
	return out, err
}

func getTestCoverage(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	key, err := keyArg(args)
	if err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var list []testmgmt.Covering
	err = env.read(func(db identity.DB) error {
		it, err := items.As(p).Open(ctx, db, key)
		if err != nil {
			return err
		}
		list, err = testmgmt.As(p).Coverage(ctx, db, it)
		return err
	})
	if err != nil {
		return nil, err
	}
	type row struct {
		Key    string `json:"key"`
		Title  string `json:"title"`
		Status string `json:"status"`
		Last   string `json:"lastResult"`
		LastIn string `json:"lastCycle,omitempty"`
	}
	out := make([]row, len(list))
	for i, c := range list {
		out[i] = row{Key: c.Key, Title: c.Title, Status: c.StatusName, Last: testmgmt.NotExecuted}
		if c.LastRun != nil {
			out[i].Last, out[i].LastIn = c.LastRun.Status, c.LastRun.CycleKey
		}
	}
	return map[string]any{"testCases": out}, nil
}

func saveTestSteps(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Key   string          `json:"key"`
		Steps []testmgmt.Step `json:"steps"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("key", a.Key); err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var steps []testmgmt.Step
	err = env.tx(ctx, func(tx pgx.Tx) error {
		tc, err := items.As(p).Open(ctx, tx, strings.TrimSpace(a.Key))
		if err != nil {
			return err
		}
		steps, err = testmgmt.As(p).SaveSteps(ctx, tx, tc, a.Steps)
		return err
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"key": strings.ToUpper(strings.TrimSpace(a.Key)), "steps": steps}, nil
}

func addToTestCycle(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Cycle string   `json:"cycle"`
		Cases []string `json:"cases"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("cycle", a.Cycle); err != nil {
		return nil, err
	}
	if len(a.Cases) == 0 {
		return nil, argErr("cases is required")
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var added, total int
	err = env.tx(ctx, func(tx pgx.Tx) error {
		c := testmgmt.As(p)
		cy, err := items.As(p).Open(ctx, tx, strings.TrimSpace(a.Cycle))
		if err != nil {
			return err
		}
		if added, err = c.AddCases(ctx, tx, cy, a.Cases); err != nil {
			return err
		}
		runs, err := c.CycleRuns(ctx, tx, cy)
		total = len(runs)
		return err
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"cycle": strings.ToUpper(strings.TrimSpace(a.Cycle)), "added": added, "testCasesInCycle": total}, nil
}

// withTestRun opens the run of a test case in a cycle and runs f on it.
func withTestRun(ctx context.Context, env Env, cycle, tcase string, f func(tx pgx.Tx, o testmgmt.OpenedRun) (testmgmt.Run, error)) (any, error) {
	if err := required("cycle", cycle); err != nil {
		return nil, err
	}
	if err := required("case", tcase); err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var run testmgmt.Run
	err = env.tx(ctx, func(tx pgx.Tx) error {
		o, err := testmgmt.As(p).OpenRunIn(ctx, tx, cycle, tcase)
		if err != nil {
			return err
		}
		run, err = f(tx, o)
		return err
	})
	if err != nil {
		return nil, err
	}
	return slimRun(run, true), nil
}

func recordTestResult(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Cycle string `json:"cycle"`
		Case  string `json:"case"`
		testmgmt.Patch
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if a.Status == nil && a.Steps == nil && a.Comment == nil && a.Environment == nil {
		return nil, argErr("pass status, steps, comment or environment")
	}
	a.AssigneeID = nil
	return withTestRun(ctx, env, a.Cycle, a.Case, func(tx pgx.Tx, o testmgmt.OpenedRun) (testmgmt.Run, error) {
		return o.Save(ctx, tx, a.Patch, time.Now())
	})
}

func addTestDefect(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct{ Cycle, Case, Key, Title string }
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	return withTestRun(ctx, env, a.Cycle, a.Case, func(tx pgx.Tx, o testmgmt.OpenedRun) (testmgmt.Run, error) {
		if strings.TrimSpace(a.Key) != "" {
			return o.LinkDefect(ctx, tx, a.Key)
		}
		return o.RaiseDefect(ctx, tx, a.Title)
	})
}
