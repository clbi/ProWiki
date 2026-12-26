// Package spacetypes is the registry of space types. Each type declares
// in one place what a new space of it starts with (workflow, item types,
// pages, recurring work) and which extra sections its navigation shows.
// Any space can use any feature afterwards.
//
// Adding a space type: add it to registry below, rewrite the spaces_type_check
// constraint in a migration, and add it to the SpaceType enum in
// internal/server/openapi.yaml. TestRegistryMatches fails until all three agree.
package spacetypes

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"

	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/contracts"
	"github.com/clbi/prowiki/internal/crm"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/mstemplates"
	"github.com/clbi/prowiki/internal/polls"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/support"
	"github.com/clbi/prowiki/internal/sysconfig"
	"github.com/clbi/prowiki/internal/testmgmt"
	"github.com/clbi/prowiki/internal/vendors"
)

// Section is an extra entry in a space's navigation.
type Section string

const (
	SectionControls    Section = "controls"
	SectionSoA         Section = "soa"
	SectionFAQ         Section = "faq"
	SectionContracts   Section = "contracts"
	SectionVendorRisks Section = "vendor-risks"
	SectionCRM         Section = "crm"
	SectionIdeas       Section = "ideas"
	SectionTests       Section = "tests"
	SectionPolls       Section = "polls"
)

// Type is a space type.
type Type struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Templates is set for types that can start from a management system
	// template (package mstemplates).
	Templates bool      `json:"templates"`
	Sections  []Section `json:"sections"`
	// Disabled is set by Offered for types a superadmin turned off in the
	// system settings; Creatable tells whether the user may still create
	// one (superadmins may).
	Disabled  bool `json:"disabled"`
	Creatable bool `json:"creatable"`

	kit func() items.Kit
	// content adds pages, recurring work and the like after the kit.
	content func(ctx context.Context, tx pgx.Tx, s spaces.Space, userID string, now time.Time) error
}

// IdeasSpaceType is the key of the ideas space type.
const IdeasSpaceType = "ideas"

// Default is the type of spaces created without one.
const Default = "general"

var registry = []Type{
	{Key: "product", Name: "Product", kit: items.ProductKit,
		Description: "Product development: initiatives, epics, stories, tasks, bugs and milestones on a delivery workflow. Ideas from an ideas space are promoted into it."},
	{Key: IdeasSpaceType, Name: "Ideas", kit: items.IdeasKit, Sections: []Section{SectionIdeas},
		Description: "Early-phase ideas, scored (RICE by default) and screened for personal data, security and regulation, shown ranked, on a matrix and as a funnel. Approved ideas are promoted to epics in a product space."},
	{Key: "management-system", Name: "Management system", kit: items.ManagementSystemKit, Templates: true,
		Sections:    []Section{SectionControls, SectionSoA},
		Description: "An ISMS, PIMS or other management system: tasks, nonconformities, audit findings, risks and control tests, with controls and a Statement of Applicability."},
	{Key: testmgmt.SpaceType, Name: "Test management", kit: items.TestKit, Sections: []Section{SectionTests},
		Description: "Test cases with step-by-step scripts in folders, linked to the stories and requirements they test; test cycles and plans that run them with a result per step; bugs raised from failed tests; coverage and traceability.",
		content: func(ctx context.Context, tx pgx.Tx, s spaces.Space, userID string, _ time.Time) error {
			return testmgmt.SeedSpace(ctx, tx, s.ID, s.Key, userID)
		}},
	{Key: polls.SpaceType, Name: "Polls", kit: items.SimpleKit, Sections: []Section{SectionPolls},
		Description: "Live votes and surveys that people join with a code or QR code: choose between options, rate them, score risks together on the risk matrix, or collect free text. Results show live, and an agreed risk score is saved to the risk register.",
		content: func(ctx context.Context, tx pgx.Tx, s spaces.Space, userID string, _ time.Time) error {
			return polls.SeedSpace(ctx, tx, s.ID, s.Key, userID)
		}},
	{Key: "team", Name: "Team", kit: items.SimpleKit,
		Description: "A team's pages and tasks."},
	{Key: "general", Name: "General", kit: items.SimpleKit,
		Description: "Pages and tasks for anything else."},
	{Key: "support", Name: "Support", kit: items.SupportKit, Sections: []Section{SectionFAQ},
		Description: "Tickets from email with replies sent from ProWiki, an FAQ, reply guidelines, and AI that drafts answers. Connect a mailbox in the space settings (Mailboxes) once the space is created.",
		content: func(ctx context.Context, tx pgx.Tx, s spaces.Space, userID string, _ time.Time) error {
			return support.SeedSpace(ctx, tx, s.ID, s.Key, userID)
		}},
	{Key: "contracts", Name: "Contracts", kit: items.ContractsKit, Sections: []Section{SectionContracts},
		Description: "A contract register with parties, value, term and notice period, an approval workflow, reminders before the notice deadline and automatic renewal. Link contracts to suppliers with \"is contract for\".",
		content: func(ctx context.Context, tx pgx.Tx, s spaces.Space, userID string, now time.Time) error {
			return contracts.SeedSpace(ctx, tx, s.ID, s.Key, userID, now.UTC())
		}},
	{Key: vendors.SpaceType, Name: "Vendor management", kit: items.ProcessKit, Sections: []Section{SectionVendorRisks},
		Description: "A vendor register with criticality, owners, services and data processed, due diligence with questionnaires, periodic reviews in the annual wheel, vendor risks in the risk register, offboarding, and register views for DORA, NIS2 and processors.",
		content: func(ctx context.Context, tx pgx.Tx, s spaces.Space, userID string, now time.Time) error {
			return vendors.SeedSpace(ctx, tx, s.ID, s.Key, userID, now)
		}},
	{Key: authz.CRMSpaceType, Name: "Sales CRM", kit: items.SimpleKit, Sections: []Section{SectionCRM},
		Description: "A sales CRM: organizations, contacts, deals in a stage pipeline, and calls, meetings, tasks and notes. Space members reach it: viewers read, editors add and change, admins also delete and shape the pipeline.",
		content: func(ctx context.Context, tx pgx.Tx, s spaces.Space, _ string, _ time.Time) error {
			return crm.SeedSpace(ctx, tx, s.ID)
		}},
}

// All lists the space types in the order the UI offers them.
func All() []Type {
	out := make([]Type, len(registry))
	copy(out, registry)
	for i := range out {
		if out[i].Sections == nil {
			out[i].Sections = []Section{}
		}
	}
	return out
}

// Offered lists the space types with Disabled and Creatable set for a
// user, given the disabled types from the system settings.
func Offered(disabled []string, superadmin bool) []Type {
	out := All()
	for i := range out {
		out[i].Disabled = slices.Contains(disabled, out[i].Key)
		out[i].Creatable = authz.MayCreateSpaceType(out[i].Key, disabled, superadmin)
	}
	return out
}

// Allowed checks that a user may create a space of the type with the key
// ("" is Default): superadmins may create any type, others only types
// that are not disabled in the system settings. Existing spaces of a
// disabled type are not affected.
func Allowed(key string, disabled []string, superadmin bool) error {
	t, err := Get(key)
	if err != nil {
		return err
	}
	if !authz.MayCreateSpaceType(t.Key, disabled, superadmin) {
		return fmt.Errorf("%w: new %s spaces are turned off by a superadmin", authz.ErrDenied, t.Name)
	}
	return nil
}

// CheckKeys checks that every key names a space type.
func CheckKeys(keys []string) error {
	for _, k := range keys {
		if k == "" {
			return fmt.Errorf("%w: empty space type", identity.ErrInvalid)
		}
		if _, err := Get(k); err != nil {
			return err
		}
	}
	return nil
}

// Get returns the space type with the key; "" is Default.
func Get(key string) (Type, error) {
	if key == "" {
		key = Default
	}
	keys := make([]string, len(registry))
	for i, t := range registry {
		if t.Key == key {
			return t, nil
		}
		keys[i] = t.Key
	}
	return Type{}, fmt.Errorf("%w: type must be one of %s", identity.ErrInvalid, strings.Join(keys, ", "))
}

// Create creates a space with everything its type starts with, made by
// userID (who becomes its admin), optionally from a management system
// template.
func Create(ctx context.Context, tx pgx.Tx, userID string, n spaces.New, template string, now time.Time) (spaces.Space, error) {
	t, err := Get(n.Type)
	if err != nil {
		return spaces.Space{}, err
	}
	n.Type = t.Key
	var tmpl *mstemplates.Template
	if template != "" {
		if !t.Templates {
			return spaces.Space{}, fmt.Errorf("%w: templates are for management system spaces", identity.ErrInvalid)
		}
		x, err := mstemplates.Get(template)
		if err != nil {
			return spaces.Space{}, err
		}
		tmpl = &x
	}
	s, err := spaces.Create(ctx, tx, userID, n)
	if err != nil {
		return spaces.Space{}, err
	}
	if err := items.SeedKit(ctx, tx, s.ID, t.kit()); err != nil {
		return spaces.Space{}, err
	}
	if t.content != nil {
		if err := t.content(ctx, tx, s, userID, now); err != nil {
			return spaces.Space{}, err
		}
	}
	if tmpl != nil {
		if err := mstemplates.Apply(ctx, tx, *tmpl, s.ID, s.Key, userID, now); err != nil {
			return spaces.Space{}, err
		}
	}
	return s, nil
}

// SeedItems gives an existing space its type's workflow and item types
// only, without pages or recurring work. Tests use it to set up a space.
func SeedItems(ctx context.Context, db identity.DB, s spaces.Space) error {
	t, err := Get(s.Type)
	if err != nil {
		return err
	}
	return items.SeedKit(ctx, db, s.ID, t.kit())
}

// SeedMigratedCRMKits gives CRM spaces without a workflow their type's
// workflow and item types. The migration that turned the global CRM into a
// CRM space (00038) creates that space in SQL, without them.
func SeedMigratedCRMKits(ctx context.Context, pool *pgxpool.Pool) error {
	ctx = audit.WithActor(ctx, audit.SystemActor)
	rows, err := pool.Query(ctx, `SELECT id, type FROM spaces s WHERE s.type = $1
		AND NOT EXISTS (SELECT 1 FROM workflows w WHERE w.space_id = s.id)`, authz.CRMSpaceType)
	if err != nil {
		return err
	}
	type row struct{ ID, Type string }
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
	if err != nil {
		return err
	}
	for _, x := range list {
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return SeedItems(ctx, tx, spaces.Space{ID: x.ID, Type: x.Type})
		}); err != nil {
			return fmt.Errorf("seed space %s: %w", x.ID, err)
		}
	}
	return nil
}

// CheckPatch refuses a system settings change that disables space types
// that do not exist. Register it with sysconfig.Store.Check.
func CheckPatch(_ context.Context, _ identity.DB, p sysconfig.Patch) error {
	raw, ok := p.Values[sysconfig.DisabledSpaceTypes]
	if !ok || string(raw) == "null" {
		return nil
	}
	var keys []string
	if err := json.Unmarshal(raw, &keys); err != nil {
		return fmt.Errorf("%w: disabledSpaceTypes must be a list of space types", identity.ErrInvalid)
	}
	return CheckKeys(keys)
}
