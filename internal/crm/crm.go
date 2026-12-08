// Package crm is a small sales CRM beside the wiki: organizations, contacts,
// deals that move through a pipeline of stages, and activities such as
// calls, meetings and notes.
//
// The CRM lives in CRM spaces: every record belongs to one space, and
// records never link across spaces. Space roles decide who may do what
// (authz.RequireCRM); the functions here do no access checks of their own,
// but every one takes the space and only touches records in it.
package crm

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
)

// DB is satisfied by pgx.Tx, *pgxpool.Pool and *pgx.Conn.
type DB = identity.DB

// UserRef is a user shown on a CRM record.
type UserRef = items.UserRef

// Ref names a linked organization, contact or stage.
type Ref struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var (
	// ErrNotFound is returned when a record does not exist.
	ErrNotFound = identity.ErrNotFound
	// ErrInvalid wraps validation errors that are safe to show.
	ErrInvalid = identity.ErrInvalid
)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// validID reports whether s looks like a record id.
func validID(s string) bool { return uuidRE.MatchString(s) }

// optID turns an optional id into a query argument, checking its form.
func optID(field string, s *string) (any, error) {
	if s == nil || *s == "" {
		return nil, nil
	}
	if !validID(*s) {
		return nil, invalid("%s is not a valid id", field)
	}
	return *s, nil
}

// mapErr turns database errors that come from bad input into ErrInvalid.
func mapErr(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23503":
			return invalid("a linked record does not exist")
		case "23514", "22P02", "22003", "22007", "22008":
			return invalid("a value is out of range or malformed")
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func record(ctx context.Context, db DB, spaceID, action, objectType, id string, before, after any) error {
	return audit.Record(ctx, db, audit.Entry{Action: action, ObjectType: objectType, ObjectID: id, SpaceID: &spaceID, Before: before, After: after})
}

func userRef(id, name, email *string) *UserRef {
	if id == nil {
		return nil
	}
	u := &UserRef{ID: *id}
	if name != nil {
		u.DisplayName = *name
	}
	if email != nil {
		u.Email = *email
	}
	return u
}

func ref(id, name *string) *Ref {
	if id == nil {
		return nil
	}
	r := &Ref{ID: *id}
	if name != nil {
		r.Name = *name
	}
	return r
}

func trimmed(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

func required(field, s string) error {
	if s == "" {
		return invalid("%s is required", field)
	}
	if len(s) > 500 {
		return invalid("%s is too long", field)
	}
	return nil
}

// like turns free text into an ILIKE pattern.
func like(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(strings.TrimSpace(q)) + "%"
}

// --- People ---

// ownerCandidates is the FROM and WHERE of the people who may own records
// in the CRM space $1, as u: active users who are members, directly or
// through a group, and not in a group denied the space. Users lists them
// and ownerInSpace checks against them, so the picker and the check agree.
var ownerCandidates = `FROM space_members m
	LEFT JOIN group_members g ON m.principal_type = 'group' AND g.group_id = m.principal_id
	JOIN users u ON u.id = CASE WHEN m.principal_type = 'user' THEN m.principal_id ELSE g.user_id END
	WHERE m.space_id = $1 AND u.status = 'active' AND NOT ` + authz.UserDeniedSQL("$1", "u.id")

// Users lists the active users who are members of the CRM space, directly
// or through a group, and not in a group denied the space, for owner
// pickers. Global admins reach every space but are listed only when they
// are members.
func Users(ctx context.Context, db DB, spaceID string) ([]UserRef, error) {
	rows, err := db.Query(ctx, `SELECT DISTINCT u.id, u.display_name, u.email, lower(u.display_name) `+ownerCandidates+`
		ORDER BY lower(u.display_name)`, spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (UserRef, error) {
		var u UserRef
		var sortKey string
		err := r.Scan(&u.ID, &u.DisplayName, &u.Email, &sortKey)
		return u, err
	})
}

// SeedSpace gives a new CRM space the default pipeline.
func SeedSpace(ctx context.Context, tx DB, spaceID string) error {
	_, err := tx.Exec(ctx, `INSERT INTO crm_stages (space_id, name, position, probability) VALUES
		($1, 'New lead', 0, 10), ($1, 'Contacted', 1, 25), ($1, 'Needs analysed', 2, 40),
		($1, 'Proposal sent', 3, 60), ($1, 'Negotiation', 4, 80)`, spaceID)
	return err
}

// inSpace checks that the record with id in table belongs to the space,
// so records never link across CRM spaces.
func inSpace(ctx context.Context, db DB, table, field, spaceID string, id any) error {
	if id == nil {
		return nil
	}
	var ok bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+table+` WHERE id = $1 AND space_id = $2)`, id, spaceID).Scan(&ok); err != nil {
		return mapErr(err)
	}
	if !ok {
		return invalid("%s is not in this CRM space", field)
	}
	return nil
}

// ownerInSpace checks that a newly chosen owner is someone the owner
// picker offers: an active member of the space not in a denied group.
// owner is the input's ownerId; nil (unchanged) and empty (none) pass.
func ownerInSpace(ctx context.Context, db DB, spaceID string, owner *string) error {
	if owner == nil || *owner == "" {
		return nil
	}
	var ok bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 `+ownerCandidates+` AND u.id::text = $2)`, spaceID, *owner).Scan(&ok); err != nil {
		return mapErr(err)
	}
	if !ok {
		return invalid("the owner must be a member of this CRM space")
	}
	return nil
}

// --- Stages ---

// Stage is a step in the sales pipeline.
type Stage struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Position    int     `json:"position"`
	Probability int     `json:"probability"`
	OpenDeals   int     `json:"openDeals"`
	OpenValue   float64 `json:"openValue"`
}

// StageInput changes a stage; nil fields stay as they are.
type StageInput struct {
	Name        *string `json:"name"`
	Position    *int    `json:"position"`
	Probability *int    `json:"probability"`
}

// ListStages lists the pipeline in order with the open deals in each stage.
func ListStages(ctx context.Context, db DB, spaceID string) ([]Stage, error) {
	rows, err := db.Query(ctx, `SELECT s.id, s.name, s.position, s.probability,
			count(d.id), coalesce(sum(d.value), 0)::float8
		FROM crm_stages s LEFT JOIN crm_deals d ON d.stage_id = s.id AND d.status = 'open'
		WHERE s.space_id = $1 GROUP BY s.id ORDER BY s.position, s.created_at`, spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Stage, error) {
		var s Stage
		err := r.Scan(&s.ID, &s.Name, &s.Position, &s.Probability, &s.OpenDeals, &s.OpenValue)
		return s, err
	})
}

func getStage(ctx context.Context, db DB, spaceID, id string) (Stage, error) {
	if !validID(id) {
		return Stage{}, ErrNotFound
	}
	var s Stage
	err := db.QueryRow(ctx, `SELECT id, name, position, probability FROM crm_stages WHERE id = $1 AND space_id = $2`, id, spaceID).
		Scan(&s.ID, &s.Name, &s.Position, &s.Probability)
	return s, mapErr(err)
}

func checkStage(s Stage) error {
	if err := required("name", s.Name); err != nil {
		return err
	}
	if s.Probability < 0 || s.Probability > 100 {
		return invalid("probability must be between 0 and 100")
	}
	return nil
}

// CreateStage adds a stage; without a position it goes last.
func CreateStage(ctx context.Context, tx DB, spaceID string, in StageInput) (Stage, error) {
	s := Stage{Name: trimmed(in.Name)}
	if in.Probability != nil {
		s.Probability = *in.Probability
	}
	if err := checkStage(s); err != nil {
		return s, err
	}
	if in.Position != nil {
		s.Position = *in.Position
	} else if err := tx.QueryRow(ctx, `SELECT coalesce(max(position) + 1, 0) FROM crm_stages WHERE space_id = $1`, spaceID).Scan(&s.Position); err != nil {
		return s, err
	}
	if err := tx.QueryRow(ctx, `INSERT INTO crm_stages (space_id, name, position, probability) VALUES ($1, $2, $3, $4) RETURNING id`,
		spaceID, s.Name, s.Position, s.Probability).Scan(&s.ID); err != nil {
		return s, mapErr(err)
	}
	return s, record(ctx, tx, spaceID, "crm.stage.create", "crm_stage", s.ID, nil, s)
}

// UpdateStage renames, moves or reweighs a stage.
func UpdateStage(ctx context.Context, tx DB, spaceID, id string, in StageInput) (Stage, error) {
	before, err := getStage(ctx, tx, spaceID, id)
	if err != nil {
		return before, err
	}
	s := before
	if in.Name != nil {
		s.Name = trimmed(in.Name)
	}
	if in.Position != nil {
		s.Position = *in.Position
	}
	if in.Probability != nil {
		s.Probability = *in.Probability
	}
	if err := checkStage(s); err != nil {
		return s, err
	}
	if _, err := tx.Exec(ctx, `UPDATE crm_stages SET name = $2, position = $3, probability = $4 WHERE id = $1`,
		id, s.Name, s.Position, s.Probability); err != nil {
		return s, mapErr(err)
	}
	return s, record(ctx, tx, spaceID, "crm.stage.update", "crm_stage", id, before, s)
}

// DeleteStage removes a stage that holds no deals. The last stage stays,
// because every deal needs one.
func DeleteStage(ctx context.Context, tx DB, spaceID, id string) error {
	before, err := getStage(ctx, tx, spaceID, id)
	if err != nil {
		return err
	}
	var deals, stages int
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM crm_deals WHERE stage_id = $1), (SELECT count(*) FROM crm_stages WHERE space_id = $2)`, id, spaceID).
		Scan(&deals, &stages); err != nil {
		return err
	}
	if deals > 0 {
		return invalid("move the stage's %d deals to another stage first", deals)
	}
	if stages <= 1 {
		return invalid("the pipeline needs at least one stage")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM crm_stages WHERE id = $1`, id); err != nil {
		return mapErr(err)
	}
	return record(ctx, tx, spaceID, "crm.stage.delete", "crm_stage", id, before, nil)
}
