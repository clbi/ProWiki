// Package crm is a small sales CRM beside the wiki: organizations, contacts,
// deals that move through a pipeline of stages, and activities such as
// calls, meetings and notes.
//
// The CRM is separate from spaces and has its own access list. Nobody,
// not even an admin, sees it until a superadmin grants them a CRM role.
package crm

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
)

// CRM roles, from least to most.
const (
	// RoleViewer reads everything in the CRM.
	RoleViewer = "viewer"
	// RoleEditor also adds and changes organizations, contacts, deals and
	// activities.
	RoleEditor = "editor"
	// RoleManager also deletes records and changes the pipeline stages.
	RoleManager = "manager"
)

// ValidRole reports whether r is a CRM role.
func ValidRole(r string) bool { return r == RoleViewer || r == RoleEditor || r == RoleManager }

// Allows reports whether a user with role has at least role min. An empty
// role is no access.
func Allows(role, min string) bool { return rank(role) > 0 && rank(role) >= rank(min) }

func rank(r string) int {
	switch r {
	case RoleViewer:
		return 1
	case RoleEditor:
		return 2
	case RoleManager:
		return 3
	}
	return 0
}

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

func record(ctx context.Context, db DB, action, objectType, id string, before, after any) error {
	return audit.Record(ctx, db, audit.Entry{Action: action, ObjectType: objectType, ObjectID: id, Before: before, After: after})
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

// --- Access ---

// Access is a user's CRM role.
type Access struct {
	User      UserRef   `json:"user"`
	Role      string    `json:"role"`
	GrantedAt time.Time `json:"grantedAt"`
}

// RoleOf returns the user's CRM role, or "" when they have none. Disabled
// users have none.
func RoleOf(ctx context.Context, db DB, userID string) (string, error) {
	var role string
	err := db.QueryRow(ctx, `SELECT a.role FROM crm_access a JOIN users u ON u.id = a.user_id
		WHERE a.user_id = $1 AND u.status = 'active'`, userID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return role, err
}

// ListAccess lists the users with a CRM role.
func ListAccess(ctx context.Context, db DB) ([]Access, error) {
	rows, err := db.Query(ctx, `SELECT u.id, u.display_name, u.email, a.role, a.granted_at
		FROM crm_access a JOIN users u ON u.id = a.user_id WHERE u.status = 'active' ORDER BY lower(u.display_name)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Access, error) {
		var a Access
		err := r.Scan(&a.User.ID, &a.User.DisplayName, &a.User.Email, &a.Role, &a.GrantedAt)
		return a, err
	})
}

// Grant gives a user a CRM role, or changes it.
func Grant(ctx context.Context, tx DB, userID, role, by string) error {
	if !ValidRole(role) {
		return invalid("role must be viewer, editor or manager")
	}
	if !validID(userID) {
		return ErrNotFound
	}
	before, err := RoleOf(ctx, tx, userID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO crm_access (user_id, role, granted_by) VALUES ($1, $2, $3)
		ON CONFLICT (user_id) DO UPDATE SET role = EXCLUDED.role, granted_by = EXCLUDED.granted_by, granted_at = now()`,
		userID, role, by); err != nil {
		if e := mapErr(err); errors.Is(e, ErrInvalid) {
			return ErrNotFound
		}
		return err
	}
	return record(ctx, tx, "crm.access.grant", "user", userID, map[string]string{"role": before}, map[string]string{"role": role})
}

// Revoke takes a user's CRM role away.
func Revoke(ctx context.Context, tx DB, userID string) error {
	if !validID(userID) {
		return ErrNotFound
	}
	var role string
	if err := tx.QueryRow(ctx, `DELETE FROM crm_access WHERE user_id = $1 RETURNING role`, userID).Scan(&role); err != nil {
		return mapErr(err)
	}
	return record(ctx, tx, "crm.access.revoke", "user", userID, map[string]string{"role": role}, nil)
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
func ListStages(ctx context.Context, db DB) ([]Stage, error) {
	rows, err := db.Query(ctx, `SELECT s.id, s.name, s.position, s.probability,
			count(d.id), coalesce(sum(d.value), 0)::float8
		FROM crm_stages s LEFT JOIN crm_deals d ON d.stage_id = s.id AND d.status = 'open'
		GROUP BY s.id ORDER BY s.position, s.created_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Stage, error) {
		var s Stage
		err := r.Scan(&s.ID, &s.Name, &s.Position, &s.Probability, &s.OpenDeals, &s.OpenValue)
		return s, err
	})
}

func getStage(ctx context.Context, db DB, id string) (Stage, error) {
	if !validID(id) {
		return Stage{}, ErrNotFound
	}
	var s Stage
	err := db.QueryRow(ctx, `SELECT id, name, position, probability FROM crm_stages WHERE id = $1`, id).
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
func CreateStage(ctx context.Context, tx DB, in StageInput) (Stage, error) {
	s := Stage{Name: trimmed(in.Name)}
	if in.Probability != nil {
		s.Probability = *in.Probability
	}
	if err := checkStage(s); err != nil {
		return s, err
	}
	if in.Position != nil {
		s.Position = *in.Position
	} else if err := tx.QueryRow(ctx, `SELECT coalesce(max(position) + 1, 0) FROM crm_stages`).Scan(&s.Position); err != nil {
		return s, err
	}
	if err := tx.QueryRow(ctx, `INSERT INTO crm_stages (name, position, probability) VALUES ($1, $2, $3) RETURNING id`,
		s.Name, s.Position, s.Probability).Scan(&s.ID); err != nil {
		return s, mapErr(err)
	}
	return s, record(ctx, tx, "crm.stage.create", "crm_stage", s.ID, nil, s)
}

// UpdateStage renames, moves or reweighs a stage.
func UpdateStage(ctx context.Context, tx DB, id string, in StageInput) (Stage, error) {
	before, err := getStage(ctx, tx, id)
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
	return s, record(ctx, tx, "crm.stage.update", "crm_stage", id, before, s)
}

// DeleteStage removes a stage that holds no deals. The last stage stays,
// because every deal needs one.
func DeleteStage(ctx context.Context, tx DB, id string) error {
	before, err := getStage(ctx, tx, id)
	if err != nil {
		return err
	}
	var deals, stages int
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM crm_deals WHERE stage_id = $1), (SELECT count(*) FROM crm_stages)`, id).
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
	return record(ctx, tx, "crm.stage.delete", "crm_stage", id, before, nil)
}
