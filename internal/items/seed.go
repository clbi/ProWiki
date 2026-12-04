package items

import (
	"context"
	"fmt"

	"github.com/clbi/prowiki/internal/identity"
)

func anyTo(names ...string) []Transition {
	out := make([]Transition, len(names))
	for i, n := range names {
		out[i] = Transition{To: n}
	}
	return out
}

func deliveryWorkflow() Workflow {
	return Workflow{
		Name: "Delivery",
		Statuses: []Status{
			{Name: "Backlog", Category: CategoryTodo},
			{Name: "Selected", Category: CategoryTodo},
			{Name: "In progress", Category: CategoryInProgress},
			{Name: "In review", Category: CategoryInProgress},
			{Name: "Done", Category: CategoryDone},
		},
		Transitions: anyTo("Backlog", "Selected", "In progress", "In review", "Done"),
	}
}

func processWorkflow() Workflow {
	return Workflow{
		Name: "Process",
		Statuses: []Status{
			{Name: "Open", Category: CategoryTodo},
			{Name: "In progress", Category: CategoryInProgress},
			{Name: "Review", Category: CategoryInProgress},
			{Name: "Closed", Category: CategoryDone},
		},
		Transitions: []Transition{
			{To: "Open"}, {To: "In progress"}, {To: "Review"},
			{From: "Review", To: "Closed", Name: "Approve"},
		},
	}
}

func simpleWorkflow() Workflow {
	return Workflow{
		Name:        "Simple",
		Statuses:    []Status{{Name: "To do", Category: CategoryTodo}, {Name: "In progress", Category: CategoryInProgress}, {Name: "Done", Category: CategoryDone}},
		Transitions: anyTo("To do", "In progress", "Done"),
	}
}

// SeedDefaults gives a new space a workflow and item types that suit its
// type (spec 4.4: initiative > epic > story > task in product spaces).
// Admins can change everything afterwards.
func SeedDefaults(ctx context.Context, db identity.DB, spaceID, spaceType string) error {
	var wf Workflow
	var types []ItemType
	switch spaceType {
	case "product":
		wf = deliveryWorkflow()
		types = []ItemType{
			{Key: "initiative", Name: "Initiative", Color: "violet", Level: 3},
			{Key: "epic", Name: "Epic", Color: "blue", Level: 2},
			{Key: "story", Name: "Story", Color: "green", Level: 1, Fields: []FieldDef{
				{Key: "story_points", Name: "Story points", Type: "number"},
			}},
			{Key: "task", Name: "Task", Color: "sky"},
			{Key: "bug", Name: "Bug", Color: "red", Fields: []FieldDef{
				{Key: "severity", Name: "Severity", Type: "select", Options: []string{"Minor", "Major", "Critical"}},
			}},
		}
	case "management-system":
		wf = processWorkflow()
		types = []ItemType{
			{Key: "task", Name: "Task", Color: "sky"},
			{Key: "nonconformity", Name: "Nonconformity", Color: "orange", Fields: []FieldDef{
				{Key: "severity", Name: "Severity", Type: "select", Options: []string{"Observation", "Minor", "Major"}, Required: true},
				{Key: "root_cause", Name: "Root cause", Type: "text"},
				{Key: "corrective_action", Name: "Corrective action", Type: "text"},
			}},
			{Key: "audit-finding", Name: "Audit finding", Color: "amber", Fields: []FieldDef{
				{Key: "audit", Name: "Audit", Type: "text"},
				{Key: "requirement", Name: "Requirement", Type: "text"},
			}},
		}
	default:
		wf = simpleWorkflow()
		types = []ItemType{{Key: "task", Name: "Task", Color: "sky"}}
	}
	w, err := CreateWorkflow(ctx, db, spaceID, wf)
	if err != nil {
		return fmt.Errorf("seed workflow: %w", err)
	}
	for _, t := range types {
		t.WorkflowID = w.ID
		if _, err := CreateType(ctx, db, spaceID, t); err != nil {
			return fmt.Errorf("seed item type %s: %w", t.Key, err)
		}
	}
	return nil
}
