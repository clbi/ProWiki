package spacetypes_test

import (
	"context"
	"errors"
	"os"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"gopkg.in/yaml.v3"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/spacetypes"
	"github.com/clbi/prowiki/internal/testdb"
)

func keys() []string {
	var out []string
	for _, t := range spacetypes.All() {
		out = append(out, t.Key)
	}
	slices.Sort(out)
	return out
}

// The registry, the API enums and the database constraint must list the
// same space types and sections.
func TestRegistryMatchesAPI(t *testing.T) {
	raw, err := os.ReadFile("../server/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Components struct {
			Schemas struct {
				SpaceType struct {
					Enum []string `yaml:"enum"`
				} `yaml:"SpaceType"`
				SpaceTypeInfo struct {
					Properties struct {
						Sections struct {
							Items struct {
								Enum []string `yaml:"enum"`
							} `yaml:"items"`
						} `yaml:"sections"`
					} `yaml:"properties"`
				} `yaml:"SpaceTypeInfo"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	enum := slices.Sorted(slices.Values(spec.Components.Schemas.SpaceType.Enum))
	if !slices.Equal(enum, keys()) {
		t.Fatalf("openapi SpaceType enum %v, registry %v", enum, keys())
	}
	sections := spec.Components.Schemas.SpaceTypeInfo.Properties.Sections.Items.Enum
	for _, st := range spacetypes.All() {
		for _, s := range st.Sections {
			if !slices.Contains(sections, string(s)) {
				t.Errorf("%s: section %q missing from the openapi SpaceTypeInfo sections enum", st.Key, s)
			}
		}
	}
}

func TestRegistryMatchesDatabase(t *testing.T) {
	pool := testdb.New(t)
	var def string
	if err := pool.QueryRow(context.Background(), `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'spaces_type_check' AND conrelid = 'spaces'::regclass`).Scan(&def); err != nil {
		t.Fatal(err)
	}
	var inDB []string
	for _, m := range regexp.MustCompile(`'([a-z-]+)'`).FindAllStringSubmatch(def, -1) {
		inDB = append(inDB, m[1])
	}
	slices.Sort(inDB)
	if !slices.Equal(inDB, keys()) {
		t.Fatalf("spaces_type_check allows %v, registry has %v: add a migration", inDB, keys())
	}
}

// Every space type can be created, and starts with a workflow and item types.
func TestCreateEveryType(t *testing.T) {
	ctx := audit.WithActor(context.Background(), audit.SystemActor)
	pool := testdb.New(t)
	u, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: "a", Email: "a@x.se"}, identity.LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	create := func(n spaces.New, template string) (spaces.Space, error) {
		var s spaces.Space
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			var err error
			s, err = spacetypes.Create(ctx, tx, u.ID, n, template, time.Now())
			return err
		})
		return s, err
	}
	for i, st := range spacetypes.All() {
		key := string(rune('A'+i)) + "SP"
		s, err := create(spaces.New{Key: key, Name: st.Name, Type: st.Key}, "")
		if err != nil {
			t.Fatalf("%s: %v", st.Key, err)
		}
		types, err := items.ListTypes(ctx, pool, s.ID)
		if err != nil || len(types) == 0 {
			t.Fatalf("%s: item types %v %v", st.Key, types, err)
		}
	}
	if s, err := create(spaces.New{Key: "DEF", Name: "Default"}, ""); err != nil || s.Type != spacetypes.Default {
		t.Fatalf("no type: %v %v", s.Type, err)
	}
	if _, err := create(spaces.New{Key: "BAD", Name: "Bad", Type: "nope"}, ""); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("unknown type: %v", err)
	}
	if _, err := create(spaces.New{Key: "TPL", Name: "Tpl", Type: "product"}, "isms"); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("template on a product space: %v", err)
	}
	if _, err := create(spaces.New{Key: "ISMS", Name: "ISMS", Type: "management-system"}, "isms"); err != nil {
		t.Fatalf("isms template: %v", err)
	}
}

// The migration that moved the global CRM into a CRM space creates that
// space in SQL; SeedMigratedCRMKits gives it a workflow at startup, once.
func TestSeedMigratedCRMKits(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	var id string
	if err := pool.QueryRow(ctx, `INSERT INTO spaces (key, name, type) VALUES ('SALES', 'Sales CRM', 'crm') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := spacetypes.SeedMigratedCRMKits(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	var workflows, types int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM workflows WHERE space_id = $1), (SELECT count(*) FROM item_types WHERE space_id = $1)`, id).
		Scan(&workflows, &types); err != nil {
		t.Fatal(err)
	}
	if workflows != 1 || types != 1 {
		t.Fatalf("workflows %d, item types %d", workflows, types)
	}
}

func TestAllowed(t *testing.T) {
	disabled := []string{"support", "general"}
	if err := spacetypes.Allowed("support", disabled, false); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("disabled type: %v", err)
	}
	if err := spacetypes.Allowed("", disabled, false); !errors.Is(err, authz.ErrDenied) {
		t.Fatalf("disabled default type: %v", err)
	}
	if err := spacetypes.Allowed("support", disabled, true); err != nil {
		t.Fatalf("superadmin: %v", err)
	}
	if err := spacetypes.Allowed("team", disabled, false); err != nil {
		t.Fatalf("enabled type: %v", err)
	}
	for _, x := range spacetypes.Offered(disabled, false) {
		if x.Disabled != (x.Key == "support" || x.Key == "general") || x.Creatable == x.Disabled {
			t.Fatalf("offered: %+v", x)
		}
	}
	if err := spacetypes.CheckKeys([]string{"support", "nope"}); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("unknown key: %v", err)
	}
}
