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

// discoveryWorkflow is for ideas (spec 5.1). Approval needs the compliance
// screening answered; only approved ideas can be promoted.
func discoveryWorkflow() Workflow {
	screening := []string{"personal_data", "security_impact", "regulatory_scope"}
	return Workflow{
		Name: "Discovery",
		Statuses: []Status{
			{Name: "New", Category: CategoryTodo},
			{Name: "Evaluating", Category: CategoryInProgress},
			{Name: "Validated", Category: CategoryInProgress},
			{Name: "Approved", Category: CategoryInProgress},
			{Name: "Promoted", Category: CategoryDone},
			{Name: "Parked", Category: CategoryTodo},
			{Name: "Rejected", Category: CategoryDone},
		},
		Transitions: []Transition{
			{To: "New"}, {To: "Evaluating"}, {To: "Validated"}, {To: "Parked"}, {To: "Rejected"},
			{To: "Approved", Name: "Approve", RequiredFields: screening},
			{From: "Approved", To: "Promoted", Name: "Promote"},
		},
	}
}

func ideaType() ItemType {
	return ItemType{
		Key: "idea", Name: "Idea", Color: "amber",
		Description: "An early-phase idea, scored and screened before it becomes delivery work.",
		Fields: []FieldDef{
			{Key: "reach", Name: "Reach", Type: "number"},
			{Key: "impact", Name: "Impact (0.25-3)", Type: "number"},
			{Key: "confidence", Name: "Confidence %", Type: "number"},
			{Key: "effort", Name: "Effort (weeks)", Type: "number"},
			{Key: "personal_data", Name: "Processes personal data?", Type: "yes_no", Group: GroupScreening,
				CreatesType: "task", CreatesTitle: "DPIA: {{title}}"},
			{Key: "security_impact", Name: "Affects security?", Type: "yes_no", Group: GroupScreening,
				CreatesType: "task", CreatesTitle: "Security review: {{title}}"},
			{Key: "regulatory_scope", Name: "In regulatory scope (NIS2, DORA, AI Act...)?", Type: "yes_no", Group: GroupScreening},
		},
		Scoring: &Scoring{Model: "rice"},
	}
}

func riskType() ItemType {
	return ItemType{Key: "risk", Name: "Risk", Color: "red", Risk: true,
		Description: "A risk with likelihood, impact, treatment and residual score. Shows in the risk register."}
}

// supportWorkflow is for support tickets. A ticket waiting on the customer
// opens again when the customer answers (package support).
func supportWorkflow() Workflow {
	return Workflow{
		Name: "Support",
		Statuses: []Status{
			{Name: "New", Category: CategoryTodo},
			{Name: "Open", Category: CategoryInProgress},
			{Name: "Waiting on customer", Category: CategoryInProgress},
			{Name: "Resolved", Category: CategoryDone},
			{Name: "Closed", Category: CategoryDone},
		},
		Transitions: anyTo("New", "Open", "Waiting on customer", "Resolved", "Closed"),
	}
}

// TicketType is the item type of support tickets. Mail that comes in fills
// in the requester fields; replies go to requester_email.
func TicketType() ItemType {
	return ItemType{Key: "ticket", Name: "Ticket", Color: "sky",
		Description: "A support question. Email to a connected mailbox becomes a ticket, and replies are sent from the ticket.",
		Fields: []FieldDef{
			{Key: "requester_email", Name: "Requester email", Type: "text"},
			{Key: "requester_name", Name: "Requester name", Type: "text"},
			{Key: "channel", Name: "Channel", Type: "select", Options: []string{"Email", "Phone", "Web", "Other"}},
		}}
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
			riskType(),
			{Key: "milestone", Name: "Milestone", Color: "pink", Milestone: true,
				Description: "A date to hit, such as a release or a launch. Shows as a diamond on the timeline."},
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
			riskType(),
			{Key: "control-test", Name: "Control test", Color: "teal", Fields: []FieldDef{
				{Key: "result", Name: "Result", Type: "select", Options: []string{"Pass", "Pass with remarks", "Fail"}},
				{Key: "test_notes", Name: "Test notes", Type: "text"},
			}},
		}
	case "vendors":
		// Package vendors adds the vendor register, assessments and
		// offboarding on top of these.
		wf = processWorkflow()
		types = []ItemType{{Key: "task", Name: "Task", Color: "sky"}, riskType()}
	case "support":
		wf = supportWorkflow()
		types = []ItemType{TicketType()}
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
	switch spaceType {
	case "product":
		return SeedDiscovery(ctx, db, spaceID)
	case "support":
		// Internal follow-up work, such as a bug to fix, has its own flow.
		w, err := CreateWorkflow(ctx, db, spaceID, simpleWorkflow())
		if err != nil {
			return fmt.Errorf("seed task workflow: %w", err)
		}
		if _, err := CreateType(ctx, db, spaceID, ItemType{Key: "task", Name: "Task", Color: "slate", WorkflowID: w.ID}); err != nil {
			return fmt.Errorf("seed item type task: %w", err)
		}
	}
	return nil
}

// SeedDiscovery adds the Discovery workflow and the Idea type to a space.
// It is used for new product spaces and can be run for an existing space
// that has no idea type yet.
func SeedDiscovery(ctx context.Context, db identity.DB, spaceID string) error {
	if _, err := GetType(ctx, db, spaceID, "idea"); err == nil {
		return fmt.Errorf("%w: this space already has an idea type", identity.ErrConflict)
	}
	w, err := CreateWorkflow(ctx, db, spaceID, discoveryWorkflow())
	if err != nil {
		return fmt.Errorf("seed discovery workflow: %w", err)
	}
	t := ideaType()
	t.WorkflowID = w.ID
	if _, err := GetType(ctx, db, spaceID, "task"); err != nil {
		for i := range t.Fields {
			t.Fields[i].CreatesType = ""
		}
	}
	if _, err := CreateType(ctx, db, spaceID, t); err != nil {
		return fmt.Errorf("seed idea type: %w", err)
	}
	return nil
}
