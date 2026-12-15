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

// ContractWorkflow takes a contract from draft through review and approval
// to active. Package contracts moves active contracts to Expiring when the
// notice deadline nears, renews those that renew automatically, and moves
// the rest to Expired after the end date.
func ContractWorkflow() Workflow {
	admin := "admin"
	return Workflow{
		Name: "Contract",
		Statuses: []Status{
			{Name: "Draft", Category: CategoryTodo},
			{Name: "In review", Category: CategoryInProgress},
			{Name: "Awaiting approval", Category: CategoryInProgress},
			{Name: "Active", Category: CategoryInProgress},
			{Name: "Expiring", Category: CategoryInProgress},
			{Name: "Renewed", Category: CategoryDone},
			{Name: "Terminated", Category: CategoryDone},
			{Name: "Expired", Category: CategoryDone},
		},
		Transitions: []Transition{
			{To: "Draft"}, {To: "In review"},
			{To: "Awaiting approval", Name: "Send for approval", RequiredFields: []string{"counterparty", "start_date"}},
			{From: "Awaiting approval", To: "Active", Name: "Approve", RequiredRole: &admin, RequiredFields: []string{"counterparty", "start_date"}},
			{From: "Active", To: "Expiring"},
			{From: "Expiring", To: "Active", Name: "Extend"},
			{From: "Active", To: "Renewed", Name: "Renew"}, {From: "Expiring", To: "Renewed", Name: "Renew"},
			{To: "Terminated", Name: "Terminate"},
			{From: "Active", To: "Expired"}, {From: "Expiring", To: "Expired"},
		},
	}
}

// Contract field keys that package contracts reads.
const (
	ContractStartDate    = "start_date"
	ContractEndDate      = "end_date"
	ContractNoticeMonths = "notice_months"
	ContractAutoRenew    = "auto_renew"
	ContractRenewMonths  = "renewal_months"
	ContractRemindDays   = "reminder_days"
	ContractOwner        = "contract_owner"
)

// ContractType is the item type of contracts.
func ContractType() ItemType {
	return ItemType{Key: "contract", Name: "Contract", Color: "blue",
		Description: "An agreement with a customer, supplier or partner: parties, value, term, notice period and renewal. Link it to the vendor with \"is contract for\".",
		Fields: []FieldDef{
			{Key: "counterparty", Name: "Counterparty", Type: "text", Required: true},
			{Key: "contract_kind", Name: "Contract type", Type: "select",
				Options: []string{"Customer", "Supplier", "Partner", "License", "Lease", "NDA", "Data processing agreement", "Employment", "Other"}},
			{Key: ContractOwner, Name: "Contract owner", Type: "user"},
			{Key: "reference", Name: "Contract number", Type: "text"},
			{Key: "value", Name: "Contract value", Type: "number"},
			{Key: "currency", Name: "Currency", Type: "select", Options: []string{"SEK", "EUR", "USD", "NOK", "DKK", "GBP", "Other"}},
			{Key: "billing", Name: "Billing", Type: "select", Options: []string{"One-off", "Monthly", "Quarterly", "Yearly"}},
			{Key: "signed_date", Name: "Signed", Type: "date"},
			{Key: ContractStartDate, Name: "Start date", Type: "date"},
			{Key: ContractEndDate, Name: "End date", Type: "date"},
			{Key: ContractNoticeMonths, Name: "Notice period (months)", Type: "number"},
			{Key: ContractAutoRenew, Name: "Renews automatically?", Type: "yes_no"},
			{Key: ContractRenewMonths, Name: "Renewal term (months)", Type: "number"},
			{Key: ContractRemindDays, Name: "Remind days before notice deadline", Type: "number"},
			{Key: "document_url", Name: "Signed document", Type: "url"},
			{Key: "personal_data", Name: "Counterparty processes personal data for us?", Type: "yes_no",
				CreatesType: "task", CreatesTitle: "Data processing agreement: {{title}}"},
		}}
}

func simpleWorkflow() Workflow {
	return Workflow{
		Name:        "Simple",
		Statuses:    []Status{{Name: "To do", Category: CategoryTodo}, {Name: "In progress", Category: CategoryInProgress}, {Name: "Done", Category: CategoryDone}},
		Transitions: anyTo("To do", "In progress", "Done"),
	}
}

// Kit is the workflow and item types a new space starts with. Space types
// (package spacetypes) pick one; admins can change everything afterwards.
type Kit struct {
	Workflow Workflow
	Types    []ItemType
	// Before and After seed extra types with workflows of their own,
	// before or after the kit's types.
	Before, After []func(ctx context.Context, db identity.DB, spaceID string) error
}

// ProductKit is for product development (spec 4.4: initiative > epic >
// story > task). Ideas live in ideas spaces (IdeasKit) and are promoted
// into product spaces.
func ProductKit() Kit {
	return Kit{
		Workflow: deliveryWorkflow(),
		Types: []ItemType{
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
		},
	}
}

// IdeasKit is for ideas spaces: ideas on the Discovery workflow, and tasks
// for the follow-up work their screening asks for (a DPIA, a security
// review).
func IdeasKit() Kit {
	return Kit{Workflow: discoveryWorkflow(), Types: []ItemType{ideaType()},
		Before: []func(context.Context, identity.DB, string) error{seedTasks}}
}

// ManagementSystemKit is for ISMS, PIMS and other management systems.
func ManagementSystemKit() Kit {
	return Kit{
		Workflow: processWorkflow(),
		Types: []ItemType{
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
		},
	}
}

// ProcessKit is tasks and risks on the process workflow. Package vendors
// adds the vendor register, assessments and offboarding on top of it.
func ProcessKit() Kit {
	return Kit{Workflow: processWorkflow(), Types: []ItemType{{Key: "task", Name: "Task", Color: "sky"}, riskType()}}
}

// SupportKit is tickets, plus tasks for follow-up work.
func SupportKit() Kit {
	return Kit{Workflow: supportWorkflow(), Types: []ItemType{TicketType()},
		After: []func(context.Context, identity.DB, string) error{seedTasks}}
}

// ContractsKit is contracts. Contracts create follow-up tasks, so the
// task type comes first.
func ContractsKit() Kit {
	return Kit{Workflow: ContractWorkflow(), Types: []ItemType{ContractType()},
		Before: []func(context.Context, identity.DB, string) error{seedTasks}}
}

// SimpleKit is tasks on a to do, in progress, done workflow.
func SimpleKit() Kit {
	return Kit{Workflow: simpleWorkflow(), Types: []ItemType{{Key: "task", Name: "Task", Color: "sky"}}}
}

// SeedKit gives a new space the kit's workflow and item types.
func SeedKit(ctx context.Context, db identity.DB, spaceID string, k Kit) error {
	for _, f := range k.Before {
		if err := f(ctx, db, spaceID); err != nil {
			return err
		}
	}
	w, err := CreateWorkflow(ctx, db, spaceID, k.Workflow)
	if err != nil {
		return fmt.Errorf("seed workflow: %w", err)
	}
	for _, t := range k.Types {
		t.WorkflowID = w.ID
		if _, err := CreateType(ctx, db, spaceID, t); err != nil {
			return fmt.Errorf("seed item type %s: %w", t.Key, err)
		}
	}
	for _, f := range k.After {
		if err := f(ctx, db, spaceID); err != nil {
			return err
		}
	}
	return nil
}

// seedTasks adds a Task type with its own simple workflow, for internal
// follow-up work such as a bug to fix or an agreement to sign.
func seedTasks(ctx context.Context, db identity.DB, spaceID string) error {
	w, err := CreateWorkflow(ctx, db, spaceID, simpleWorkflow())
	if err != nil {
		return fmt.Errorf("seed task workflow: %w", err)
	}
	if _, err := CreateType(ctx, db, spaceID, ItemType{Key: "task", Name: "Task", Color: "slate", WorkflowID: w.ID}); err != nil {
		return fmt.Errorf("seed item type task: %w", err)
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

// Item type keys of test management spaces (package testmgmt).
const (
	TestCaseType  = "test-case"
	TestCycleType = "test-cycle"
	TestPlanType  = "test-plan"
	BugType       = "bug"
)

// testCaseWorkflow takes a test case from draft to approved; deprecated
// cases stay for their history but are not run any more.
func testCaseWorkflow() Workflow {
	return Workflow{
		Name: "Test case",
		Statuses: []Status{
			{Name: "Draft", Category: CategoryTodo},
			{Name: "In review", Category: CategoryInProgress},
			{Name: "Approved", Category: CategoryDone},
			{Name: "Deprecated", Category: CategoryDone},
		},
		Transitions: anyTo("Draft", "In review", "Approved", "Deprecated"),
	}
}

// TestKit is for test management: test cases with step-by-step scripts,
// test cycles that execute them, test plans that group cycles, and bugs
// found while testing.
func TestKit() Kit {
	return Kit{
		Workflow: testCaseWorkflow(),
		Types: []ItemType{{Key: TestCaseType, Name: "Test case", Color: "teal",
			Description: "A test with an objective, precondition and steps (action, test data, expected result). Link it to what it tests with \"tests\".",
			Fields: []FieldDef{
				{Key: "objective", Name: "Objective", Type: "text"},
				{Key: "precondition", Name: "Precondition", Type: "text"},
				{Key: "folder", Name: "Folder", Type: "text"},
				{Key: "component", Name: "Component", Type: "text"},
				{Key: "test_type", Name: "Test type", Type: "select", Options: []string{"Manual", "Automated"}},
				{Key: "estimated_minutes", Name: "Estimated time (minutes)", Type: "number"},
			}}},
		After: []func(context.Context, identity.DB, string) error{seedTestCycles, seedBugs},
	}
}

// seedTestCycles adds test plans and test cycles on a workflow of their
// own. A cycle can sit under a plan.
func seedTestCycles(ctx context.Context, db identity.DB, spaceID string) error {
	w, err := CreateWorkflow(ctx, db, spaceID, Workflow{
		Name:        "Test cycle",
		Statuses:    []Status{{Name: "Not started", Category: CategoryTodo}, {Name: "In progress", Category: CategoryInProgress}, {Name: "Done", Category: CategoryDone}},
		Transitions: anyTo("Not started", "In progress", "Done"),
	})
	if err != nil {
		return fmt.Errorf("seed test cycle workflow: %w", err)
	}
	for _, t := range []ItemType{
		{Key: TestPlanType, Name: "Test plan", Color: "violet", Level: 1,
			Description: "Groups test cycles for a release or a sprint. Add cycles under it."},
		{Key: TestCycleType, Name: "Test cycle", Color: "blue",
			Description: "A set of test cases to run, with a result for each, in one environment and version.",
			Fields: []FieldDef{
				{Key: "environment", Name: "Environment", Type: "text"},
				{Key: "version", Name: "Version", Type: "text"},
			}},
	} {
		t.WorkflowID = w.ID
		if _, err := CreateType(ctx, db, spaceID, t); err != nil {
			return fmt.Errorf("seed item type %s: %w", t.Key, err)
		}
	}
	return nil
}

// seedBugs adds a Bug type for defects found while testing.
func seedBugs(ctx context.Context, db identity.DB, spaceID string) error {
	w, err := CreateWorkflow(ctx, db, spaceID, Workflow{
		Name:        "Defect",
		Statuses:    []Status{{Name: "Open", Category: CategoryTodo}, {Name: "In progress", Category: CategoryInProgress}, {Name: "Fixed", Category: CategoryInProgress}, {Name: "Closed", Category: CategoryDone}},
		Transitions: anyTo("Open", "In progress", "Fixed", "Closed"),
	})
	if err != nil {
		return fmt.Errorf("seed defect workflow: %w", err)
	}
	_, err = CreateType(ctx, db, spaceID, ItemType{Key: BugType, Name: "Bug", Color: "red", WorkflowID: w.ID,
		Fields: []FieldDef{{Key: "severity", Name: "Severity", Type: "select", Options: []string{"Minor", "Major", "Critical"}}}})
	if err != nil {
		return fmt.Errorf("seed item type bug: %w", err)
	}
	return nil
}
