package controls

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/recurrences"
)

// Statuses and effectiveness values of a control.
var (
	Statuses      = []string{"planned", "in_progress", "implemented", "not_applicable"}
	Effectiveness = []string{"", "effective", "partially_effective", "ineffective"}
	LinkKinds     = []string{"mitigates", "evidence", "policy"}
)

// Person is a user shown on a control.
type Person struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
}

// Control is one of the organization's own security or privacy measures.
type Control struct {
	ID                  string  `json:"id"`
	SpaceID             string  `json:"spaceId"`
	SpaceKey            string  `json:"spaceKey"`
	Ref                 string  `json:"ref"`
	Title               string  `json:"title"`
	Description         string  `json:"description"`
	Owner               *Person `json:"owner"`
	Status              string  `json:"status"`
	Effectiveness       string  `json:"effectiveness"`
	TestFrequencyMonths *int    `json:"testFrequencyMonths"`
	LastTestedAt        *string `json:"lastTestedAt"`
	NextTestDue         *string `json:"nextTestDue"`
	TestOverdue         bool    `json:"testOverdue"`
	TestsScheduled      bool    `json:"testsScheduled"`
	Evidence            string  `json:"evidence"`
	// EvidenceFrequencyMonths is how often evidence must be collected.
	EvidenceFrequencyMonths *int    `json:"evidenceFrequencyMonths"`
	LastEvidenceAt          *string `json:"lastEvidenceAt"`
	NextEvidenceDue         *string `json:"nextEvidenceDue"`
	// EvidenceOverdue is set when the due date has passed, or when an
	// implemented control with an evidence interval has no evidence yet.
	EvidenceOverdue bool             `json:"evidenceOverdue"`
	Requirements    []RequirementRef `json:"requirements"`
	Links           []Link           `json:"links"`
	UpdatedAt       time.Time        `json:"updatedAt"`
}

// Link ties a control to a risk or evidence item, or to a policy page.
type Link struct {
	ID       string  `json:"id"`
	Kind     string  `json:"kind"`
	ItemKey  *string `json:"itemKey,omitempty"`
	ItemID   *string `json:"-"`
	PageID   *string `json:"pageId,omitempty"`
	Title    string  `json:"title"`
	SpaceKey string  `json:"spaceKey"`
	SpaceID  string  `json:"-"`
	Done     bool    `json:"done"`
}

// Input sets a control's attributes. RequirementIDs replaces the mapping.
type Input struct {
	Ref                 string  `json:"ref"`
	Title               string  `json:"title"`
	Description         string  `json:"description"`
	OwnerID             *string `json:"ownerId"`
	Status              string  `json:"status"`
	Effectiveness       string  `json:"effectiveness"`
	TestFrequencyMonths *int    `json:"testFrequencyMonths"`
	LastTestedAt        *string `json:"lastTestedAt"`
	Evidence            string  `json:"evidence"`
	// EvidenceFrequencyMonths makes the owner collect evidence this often.
	EvidenceFrequencyMonths *int `json:"evidenceFrequencyMonths"`
	// LastEvidenceAt is when evidence was last collected. Attaching a
	// file or linking an evidence item sets it to the day.
	LastEvidenceAt *string  `json:"lastEvidenceAt"`
	RequirementIDs []string `json:"requirementIds"`
	// ScheduleTests creates recurring test items every TestFrequencyMonths.
	ScheduleTests bool `json:"scheduleTests"`
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func (in *Input) validate() error {
	in.Ref, in.Title = strings.TrimSpace(in.Ref), strings.TrimSpace(in.Title)
	if in.Ref == "" || len(in.Ref) > 40 {
		return invalid("control ref must be 1 to 40 characters")
	}
	if in.Title == "" || len(in.Title) > 300 {
		return invalid("control title must be 1 to 300 characters")
	}
	if in.Status == "" {
		in.Status = "planned"
	}
	if !contains(Statuses, in.Status) {
		return invalid("unknown control status %q", in.Status)
	}
	if !contains(Effectiveness, in.Effectiveness) {
		return invalid("unknown effectiveness %q", in.Effectiveness)
	}
	if f := in.TestFrequencyMonths; f != nil && (*f < 1 || *f > 60) {
		return invalid("test frequency must be 1 to 60 months")
	}
	if f := in.EvidenceFrequencyMonths; f != nil && (*f < 1 || *f > 60) {
		return invalid("evidence interval must be 1 to 60 months")
	}
	for _, d := range []struct {
		v    **string
		name string
	}{{&in.LastTestedAt, "last tested"}, {&in.LastEvidenceAt, "last evidence"}} {
		if *d.v == nil {
			continue
		}
		if **d.v == "" {
			*d.v = nil
		} else if _, err := time.Parse(time.DateOnly, **d.v); err != nil {
			return invalid("%s must be a date like 2026-03-01", d.name)
		}
	}
	if len(in.Description) > 20000 || len(in.Evidence) > 20000 {
		return invalid("description and evidence are limited to 20000 characters")
	}
	if len(in.RequirementIDs) > 500 {
		return invalid("a control can map to at most 500 requirements")
	}
	return nil
}

var controlColumns = `c.id, c.space_id, s.key, c.ref, c.title, c.description, c.status, c.effectiveness,
	c.test_frequency_months, to_char(c.last_tested_at, 'YYYY-MM-DD'),
	to_char(c.last_tested_at + make_interval(months => c.test_frequency_months), 'YYYY-MM-DD'),
	coalesce(c.last_tested_at + make_interval(months => c.test_frequency_months) < current_date, false)
		OR (c.test_frequency_months IS NOT NULL AND c.last_tested_at IS NULL AND c.status = 'implemented'),
	EXISTS (SELECT 1 FROM recurrences tr WHERE tr.control_id = c.id AND tr.active),
	c.evidence, c.evidence_frequency_months, to_char(c.last_evidence_at, 'YYYY-MM-DD'),
	to_char(` + EvidenceDueSQL + `, 'YYYY-MM-DD'), ` + EvidenceOverdueSQL + `,
	c.updated_at, o.id, o.display_name, o.email`

// EvidenceDueSQL is the date the next evidence of control c is due, or
// NULL when there is no interval or no evidence yet. The rule lives in
// recurrences, which the annual wheel also uses for later due dates.
var EvidenceDueSQL = recurrences.EvidenceDueSQL("1")

// EvidenceOverdueSQL is true when control c's evidence is overdue: the due
// date has passed, or the control is implemented and has none yet.
// Controls that do not apply are never overdue.
var EvidenceOverdueSQL = `(c.status <> 'not_applicable' AND (coalesce(` + EvidenceDueSQL + ` < current_date, false)
	OR (c.evidence_frequency_months IS NOT NULL AND c.last_evidence_at IS NULL AND c.status = 'implemented')))`

const controlFrom = ` FROM controls c JOIN spaces s ON s.id = c.space_id LEFT JOIN users o ON o.id = c.owner_id`

func scanControl(row pgx.Row) (Control, error) {
	var c Control
	var oid, oname, oemail *string
	err := row.Scan(&c.ID, &c.SpaceID, &c.SpaceKey, &c.Ref, &c.Title, &c.Description, &c.Status, &c.Effectiveness,
		&c.TestFrequencyMonths, &c.LastTestedAt, &c.NextTestDue, &c.TestOverdue, &c.TestsScheduled, &c.Evidence,
		&c.EvidenceFrequencyMonths, &c.LastEvidenceAt, &c.NextEvidenceDue, &c.EvidenceOverdue, &c.UpdatedAt, &oid, &oname, &oemail)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, identity.ErrNotFound
	}
	if oid != nil {
		c.Owner = &Person{ID: *oid, DisplayName: *oname, Email: *oemail}
	}
	c.Requirements, c.Links = []RequirementRef{}, []Link{}
	return c, err
}

// List returns a space's controls by ref, with their requirements and links.
func List(ctx context.Context, db identity.DB, spaceID string) ([]Control, error) {
	rows, err := db.Query(ctx, `SELECT `+controlColumns+controlFrom+` WHERE c.space_id = $1 ORDER BY c.ref`, spaceID)
	if err != nil {
		return nil, err
	}
	var out []Control
	for rows.Next() {
		c, err := scanControl(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, fill(ctx, db, out)
}

// Get returns a control with its requirements and links.
func Get(ctx context.Context, db identity.DB, id string) (Control, error) {
	c, err := scanControl(db.QueryRow(ctx, `SELECT `+controlColumns+controlFrom+` WHERE c.id::text = $1`, id))
	if err != nil {
		return c, err
	}
	list := []Control{c}
	err = fill(ctx, db, list)
	return list[0], err
}

func fill(ctx context.Context, db identity.DB, list []Control) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]string, len(list))
	index := map[string]int{}
	for i, c := range list {
		ids[i] = c.ID
		index[c.ID] = i
	}
	rows, err := db.Query(ctx, `SELECT cr.control_id, r.id, f.key, f.name, r.ref, r.title FROM control_requirements cr
		JOIN requirements r ON r.id = cr.requirement_id JOIN frameworks f ON f.id = r.framework_id
		WHERE cr.control_id = ANY($1) ORDER BY f.name, r.position`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var cid string
		var r RequirementRef
		if err := rows.Scan(&cid, &r.ID, &r.FrameworkKey, &r.FrameworkName, &r.Ref, &r.Title); err != nil {
			rows.Close()
			return err
		}
		c := &list[index[cid]]
		c.Requirements = append(c.Requirements, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = db.Query(ctx, `SELECT l.control_id, l.id, l.kind,
			CASE WHEN l.item_id IS NOT NULL THEN s.key || '-' || i.number END, i.id::text, l.page_id::text,
			coalesce(i.title, p.title), coalesce(s.key, ps.key), coalesce(s.id, ps.id), coalesce(st.category = 'done', false)
		FROM control_links l
		LEFT JOIN items i ON i.id = l.item_id AND i.deleted_at IS NULL LEFT JOIN spaces s ON s.id = i.space_id
		LEFT JOIN statuses st ON st.id = i.status_id
		LEFT JOIN pages p ON p.id = l.page_id AND p.deleted_at IS NULL LEFT JOIN spaces ps ON ps.id = p.space_id
		WHERE l.control_id = ANY($1) AND (i.id IS NOT NULL OR p.id IS NOT NULL)
		ORDER BY l.kind, l.created_at`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid string
		var l Link
		if err := rows.Scan(&cid, &l.ID, &l.Kind, &l.ItemKey, &l.ItemID, &l.PageID, &l.Title, &l.SpaceKey, &l.SpaceID, &l.Done); err != nil {
			return err
		}
		c := &list[index[cid]]
		c.Links = append(c.Links, l)
	}
	return rows.Err()
}

func checkOwner(ctx context.Context, db identity.DB, id *string) error {
	if id == nil {
		return nil
	}
	var ok bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id::text = $1 AND status = 'active')`, *id).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return invalid("control owner must be an active user")
	}
	return nil
}

func setRequirements(ctx context.Context, tx pgx.Tx, controlID string, ids []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM control_requirements WHERE control_id = $1`, controlID); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	tag, err := tx.Exec(ctx, `INSERT INTO control_requirements (control_id, requirement_id)
		SELECT $1, r.id FROM requirements r WHERE r.id::text = ANY($2) ON CONFLICT DO NOTHING`, controlID, ids)
	if err != nil {
		return err
	}
	if want := len(unique(ids)); int(tag.RowsAffected()) != want {
		return invalid("unknown requirement in mapping")
	}
	return nil
}

func unique(s []string) map[string]bool {
	m := map[string]bool{}
	for _, v := range s {
		m[v] = true
	}
	return m
}

func conflictOnRef(err error, ref string) error {
	if err != nil && strings.Contains(err.Error(), "controls_space_id_ref_key") {
		return fmt.Errorf("%w: control %s already exists in this space", identity.ErrConflict, ref)
	}
	return err
}

// Create adds a control to a space.
func Create(ctx context.Context, tx pgx.Tx, spaceID, userID string, in Input) (Control, error) {
	if err := in.validate(); err != nil {
		return Control{}, err
	}
	if err := checkOwner(ctx, tx, in.OwnerID); err != nil {
		return Control{}, err
	}
	var id string
	err := tx.QueryRow(ctx, `INSERT INTO controls (space_id, ref, title, description, owner_id, status, effectiveness,
			test_frequency_months, last_tested_at, evidence, evidence_frequency_months, last_evidence_at, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::date, $10, $11, $12::date, $13) RETURNING id`,
		spaceID, in.Ref, in.Title, in.Description, in.OwnerID, in.Status, in.Effectiveness, in.TestFrequencyMonths, in.LastTestedAt, in.Evidence,
		in.EvidenceFrequencyMonths, in.LastEvidenceAt, userID).Scan(&id)
	if err != nil {
		return Control{}, conflictOnRef(err, in.Ref)
	}
	if err := setRequirements(ctx, tx, id, in.RequirementIDs); err != nil {
		return Control{}, err
	}
	if err := audit.Record(ctx, tx, audit.Entry{Action: "control.create", ObjectType: "control", ObjectID: id, SpaceID: &spaceID, After: in}); err != nil {
		return Control{}, err
	}
	return Get(ctx, tx, id)
}

// Update replaces a control's attributes and requirement mapping.
func Update(ctx context.Context, tx pgx.Tx, c Control, in Input) (Control, error) {
	if err := in.validate(); err != nil {
		return Control{}, err
	}
	if err := checkOwner(ctx, tx, in.OwnerID); err != nil {
		return Control{}, err
	}
	_, err := tx.Exec(ctx, `UPDATE controls SET ref = $2, title = $3, description = $4, owner_id = $5, status = $6, effectiveness = $7,
			test_frequency_months = $8, last_tested_at = $9::date, evidence = $10,
			evidence_frequency_months = $11, last_evidence_at = $12::date, updated_at = now() WHERE id = $1`,
		c.ID, in.Ref, in.Title, in.Description, in.OwnerID, in.Status, in.Effectiveness, in.TestFrequencyMonths, in.LastTestedAt, in.Evidence,
		in.EvidenceFrequencyMonths, in.LastEvidenceAt)
	if err != nil {
		return Control{}, conflictOnRef(err, in.Ref)
	}
	if err := setRequirements(ctx, tx, c.ID, in.RequirementIDs); err != nil {
		return Control{}, err
	}
	before := map[string]any{"ref": c.Ref, "title": c.Title, "status": c.Status, "effectiveness": c.Effectiveness}
	if err := audit.Record(ctx, tx, audit.Entry{Action: "control.update", ObjectType: "control", ObjectID: c.ID, SpaceID: &c.SpaceID, Before: before, After: in}); err != nil {
		return Control{}, err
	}
	return Get(ctx, tx, c.ID)
}

// Delete removes a control and its evidence files. It returns the files
// kept outside Postgres, for the caller to purge once the transaction has
// committed (attachments.Service.Purge).
func Delete(ctx context.Context, tx pgx.Tx, c Control) ([]attachments.Object, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, storage FROM attachments WHERE control_id = $1 AND storage <> 'db'`, c.ID)
	if err != nil {
		return nil, err
	}
	stored, err := pgx.CollectRows(rows, pgx.RowToStructByPos[attachments.Object])
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM controls WHERE id = $1`, c.ID); err != nil {
		return nil, err
	}
	return stored, audit.Record(ctx, tx, audit.Entry{Action: "control.delete", ObjectType: "control", ObjectID: c.ID, SpaceID: &c.SpaceID,
		Before: map[string]any{"ref": c.Ref, "title": c.Title}})
}

// AddLink links a control to an item or a page. The caller checks access
// to the target.
func AddLink(ctx context.Context, tx pgx.Tx, c Control, kind string, itemID, pageID *string, userID string) error {
	if !contains(LinkKinds, kind) {
		return invalid("link kind must be mitigates, evidence or policy")
	}
	if (itemID == nil) == (pageID == nil) {
		return invalid("link to either an item or a page")
	}
	if kind == "policy" && pageID == nil || kind != "policy" && itemID == nil {
		return invalid("policy links point to pages; mitigates and evidence links point to items")
	}
	var id string
	err := tx.QueryRow(ctx, `INSERT INTO control_links (control_id, kind, item_id, page_id, created_by) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT DO NOTHING RETURNING id`, c.ID, kind, itemID, pageID, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // already linked
	}
	if err != nil {
		return err
	}
	if kind == "evidence" {
		if err := EvidenceCollected(ctx, tx, c, time.Now().UTC()); err != nil {
			return err
		}
	}
	return audit.Record(ctx, tx, audit.Entry{Action: "control.link", ObjectType: "control", ObjectID: c.ID, SpaceID: &c.SpaceID,
		After: map[string]any{"kind": kind, "itemId": itemID, "pageId": pageID}})
}

// RemoveLink removes one of a control's links.
func RemoveLink(ctx context.Context, tx pgx.Tx, c Control, linkID string) error {
	tag, err := tx.Exec(ctx, `DELETE FROM control_links WHERE id::text = $1 AND control_id = $2`, linkID, c.ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return identity.ErrNotFound
	}
	return audit.Record(ctx, tx, audit.Entry{Action: "control.unlink", ObjectType: "control", ObjectID: c.ID, SpaceID: &c.SpaceID,
		Metadata: map[string]any{"linkId": linkID}})
}

// ControlRef is a control as shown on an item it is linked to.
type ControlRef struct {
	ID       string `json:"id"`
	Ref      string `json:"ref"`
	Title    string `json:"title"`
	SpaceKey string `json:"spaceKey"`
	Status   string `json:"status"`
	Kind     string `json:"kind"`
}

// ForItem lists the controls linked to an item, in spaces matching the
// filter condition cond (an authz.SpaceFilter on alias s with args).
func ForItem(ctx context.Context, db identity.DB, itemID, cond string, args []any) ([]ControlRef, error) {
	args = append(args, itemID)
	rows, err := db.Query(ctx, fmt.Sprintf(`SELECT c.id, c.ref, c.title, s.key, c.status, l.kind FROM control_links l
		JOIN controls c ON c.id = l.control_id JOIN spaces s ON s.id = c.space_id
		WHERE l.item_id = $%d AND %s ORDER BY s.key, c.ref`, len(args), cond), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ControlRef
	for rows.Next() {
		var c ControlRef
		if err := rows.Scan(&c.ID, &c.Ref, &c.Title, &c.SpaceKey, &c.Status, &c.Kind); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// EvidenceCollected records that evidence for the control was collected on
// day, which starts a new evidence interval. An earlier day than the one
// recorded is ignored.
func EvidenceCollected(ctx context.Context, db identity.DB, c Control, day time.Time) error {
	tag, err := db.Exec(ctx, `UPDATE controls SET last_evidence_at = $2::date, updated_at = now()
		WHERE id = $1 AND (last_evidence_at IS NULL OR last_evidence_at < $2::date)`, c.ID, day.Format(time.DateOnly))
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "control.evidence", ObjectType: "control", ObjectID: c.ID, SpaceID: &c.SpaceID,
		After: map[string]any{"lastEvidenceAt": day.Format(time.DateOnly)}})
}
