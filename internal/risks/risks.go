package risks

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/notify"
)

// Treatments of a risk.
var Treatments = []string{"mitigate", "accept", "transfer", "avoid"}

// Person is a user shown on a risk.
type Person struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
}

// Risk is the risk part of an item.
type Risk struct {
	ItemID             string     `json:"itemId"`
	Category           string     `json:"category"`
	Owner              *Person    `json:"owner"`
	Threat             string     `json:"threat"`
	Vulnerability      string     `json:"vulnerability"`
	Assets             string     `json:"assets"`
	Likelihood         *int       `json:"likelihood"`
	Impact             *int       `json:"impact"`
	InherentScore      *int       `json:"inherentScore"`
	InherentLevel      *Level     `json:"inherentLevel"`
	Treatment          string     `json:"treatment"`
	TreatmentPlan      string     `json:"treatmentPlan"`
	ResidualLikelihood *int       `json:"residualLikelihood"`
	ResidualImpact     *int       `json:"residualImpact"`
	ResidualScore      *int       `json:"residualScore"`
	ResidualLevel      *Level     `json:"residualLevel"`
	AboveAppetite      bool       `json:"aboveAppetite"`
	ReviewDate         *string    `json:"reviewDate"`
	ReviewDue          bool       `json:"reviewDue"`
	Acceptance         Acceptance `json:"acceptance"`
	UpdatedAt          *time.Time `json:"updatedAt"`
}

// Acceptance tracks approval of an accepted risk (G-03).
type Acceptance struct {
	Status      string     `json:"status"` // "", pending, approved, rejected
	RequestedBy *Person    `json:"requestedBy"`
	DecidedBy   *Person    `json:"decidedBy"`
	DecidedAt   *time.Time `json:"decidedAt"`
	Note        string     `json:"note"`
}

// Input sets a risk's attributes. Scores are 1..matrix size or null.
type Input struct {
	Category           string  `json:"category"`
	OwnerID            *string `json:"ownerId"`
	Threat             string  `json:"threat"`
	Vulnerability      string  `json:"vulnerability"`
	Assets             string  `json:"assets"`
	Likelihood         *int    `json:"likelihood"`
	Impact             *int    `json:"impact"`
	Treatment          string  `json:"treatment"`
	TreatmentPlan      string  `json:"treatmentPlan"`
	ResidualLikelihood *int    `json:"residualLikelihood"`
	ResidualImpact     *int    `json:"residualImpact"`
	ReviewDate         *string `json:"reviewDate"`
}

// ItemRef identifies the item a risk belongs to.
type ItemRef struct {
	ID       string
	SpaceID  string
	SpaceKey string
	Key      string
	Title    string
}

func (it ItemRef) target() notify.Target {
	return notify.Target{ItemID: it.ID, SpaceID: it.SpaceID, Title: it.Key + " " + it.Title, Link: "/spaces/" + it.SpaceKey + "/items/" + it.Key}
}

const riskColumns = `coalesce(r.category, ''), coalesce(r.threat, ''), coalesce(r.vulnerability, ''), coalesce(r.assets, ''),
	r.likelihood, r.impact, r.inherent_score, coalesce(r.treatment, ''), coalesce(r.treatment_plan, ''),
	r.residual_likelihood, r.residual_impact, r.residual_score,
	to_char(r.review_date, 'YYYY-MM-DD'), coalesce(r.review_date <= current_date, false),
	coalesce(r.acceptance_status, ''), r.acceptance_decided_at, coalesce(r.acceptance_note, ''), r.updated_at,
	o.id, o.display_name, o.email, q.id, q.display_name, q.email, d.id, d.display_name, d.email`

const riskJoins = ` LEFT JOIN users o ON o.id = r.owner_id LEFT JOIN users q ON q.id = r.acceptance_requested_by
	LEFT JOIN users d ON d.id = r.acceptance_decided_by`

func person(id, name, email *string) *Person {
	if id == nil {
		return nil
	}
	return &Person{ID: *id, DisplayName: *name, Email: *email}
}

func scanRisk(row pgx.Row, m Matrix, extra ...any) (Risk, error) {
	var r Risk
	var oid, oname, oemail, qid, qname, qemail, did, dname, demail *string
	dest := append(extra, &r.Category, &r.Threat, &r.Vulnerability, &r.Assets, &r.Likelihood, &r.Impact, &r.InherentScore,
		&r.Treatment, &r.TreatmentPlan, &r.ResidualLikelihood, &r.ResidualImpact, &r.ResidualScore, &r.ReviewDate, &r.ReviewDue,
		&r.Acceptance.Status, &r.Acceptance.DecidedAt, &r.Acceptance.Note, &r.UpdatedAt,
		&oid, &oname, &oemail, &qid, &qname, &qemail, &did, &dname, &demail)
	if err := row.Scan(dest...); err != nil {
		return r, err
	}
	r.Owner = person(oid, oname, oemail)
	r.Acceptance.RequestedBy = person(qid, qname, qemail)
	r.Acceptance.DecidedBy = person(did, dname, demail)
	r.decorate(m)
	return r, nil
}

func (r *Risk) decorate(m Matrix) {
	if r.InherentScore != nil {
		l := m.LevelFor(*r.InherentScore)
		r.InherentLevel = &l
	}
	if r.ResidualScore != nil {
		l := m.LevelFor(*r.ResidualScore)
		r.ResidualLevel = &l
	}
	r.AboveAppetite = r.Effective() > m.Appetite
}

// Effective is the score that counts: residual when assessed, otherwise
// inherent, otherwise 0.
func (r Risk) Effective() int {
	if r.ResidualScore != nil {
		return *r.ResidualScore
	}
	if r.InherentScore != nil {
		return *r.InherentScore
	}
	return 0
}

// Get returns an item's risk. An item with no risk row yet gets an empty risk.
func Get(ctx context.Context, db identity.DB, m Matrix, itemID string) (Risk, error) {
	r, err := scanRisk(db.QueryRow(ctx, `SELECT `+riskColumns+` FROM risks r`+riskJoins+` WHERE r.item_id = $1`, itemID), m)
	r.ItemID = itemID
	if errors.Is(err, pgx.ErrNoRows) {
		return Risk{ItemID: itemID}, nil
	}
	return r, err
}

func (in *Input) validate(m Matrix) error {
	bad := func(msg string) error { return fmt.Errorf("%w: %s", identity.ErrInvalid, msg) }
	n := m.Size()
	for _, v := range []*int{in.Likelihood, in.Impact, in.ResidualLikelihood, in.ResidualImpact} {
		if v != nil && (*v < 1 || *v > n) {
			return bad(fmt.Sprintf("likelihood and impact are 1 to %d", n))
		}
	}
	if (in.Likelihood == nil) != (in.Impact == nil) || (in.ResidualLikelihood == nil) != (in.ResidualImpact == nil) {
		return bad("set likelihood and impact together")
	}
	if in.Treatment != "" && !contains(Treatments, in.Treatment) {
		return bad("treatment must be mitigate, accept, transfer or avoid")
	}
	for _, s := range []*string{&in.Category, &in.Threat, &in.Vulnerability, &in.Assets, &in.TreatmentPlan} {
		*s = strings.TrimSpace(*s)
		if utf8.RuneCountInString(*s) > 2000 {
			return bad("text fields are at most 2000 characters")
		}
	}
	if in.ReviewDate != nil && *in.ReviewDate == "" {
		in.ReviewDate = nil
	}
	if in.ReviewDate != nil {
		if _, err := time.Parse(time.DateOnly, *in.ReviewDate); err != nil {
			return bad("review date must be YYYY-MM-DD")
		}
	}
	if in.OwnerID != nil && *in.OwnerID == "" {
		in.OwnerID = nil
	}
	return nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func eqInt(a, b *int) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }

// Update saves a risk's attributes. Choosing (or rescoring) the accept
// treatment asks for approval; other treatments clear the acceptance.
func Update(ctx context.Context, db identity.DB, m Matrix, it ItemRef, userID string, in Input) (Risk, error) {
	if err := in.validate(m); err != nil {
		return Risk{}, err
	}
	if in.OwnerID != nil {
		var ok bool
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id::text = $1 AND status = 'active')`, *in.OwnerID).Scan(&ok); err != nil {
			return Risk{}, err
		}
		if !ok {
			return Risk{}, fmt.Errorf("%w: risk owner must be an active user", identity.ErrInvalid)
		}
	}
	before, err := Get(ctx, db, m, it.ID)
	if err != nil {
		return Risk{}, err
	}
	status := before.Acceptance.Status
	requestAcceptance := false
	switch {
	case in.Treatment != "accept":
		status = ""
	case before.Treatment != "accept" || !eqInt(before.ResidualLikelihood, in.ResidualLikelihood) ||
		!eqInt(before.ResidualImpact, in.ResidualImpact) || !eqInt(before.Likelihood, in.Likelihood) || !eqInt(before.Impact, in.Impact):
		status, requestAcceptance = "pending", true
	}
	if _, err := db.Exec(ctx, `INSERT INTO risks (item_id, space_id, category, owner_id, threat, vulnerability, assets, likelihood, impact,
			treatment, treatment_plan, residual_likelihood, residual_impact, review_date, acceptance_status, acceptance_requested_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14::date, $15, CASE WHEN $16 THEN $17::uuid END)
		ON CONFLICT (item_id) DO UPDATE SET category = $3, owner_id = $4, threat = $5, vulnerability = $6, assets = $7,
			likelihood = $8, impact = $9, treatment = $10, treatment_plan = $11, residual_likelihood = $12, residual_impact = $13,
			review_date = $14::date, acceptance_status = $15,
			acceptance_requested_by = CASE WHEN $16 THEN $17::uuid WHEN $15 = '' THEN NULL ELSE risks.acceptance_requested_by END,
			acceptance_decided_by = CASE WHEN $16 OR $15 = '' THEN NULL ELSE risks.acceptance_decided_by END,
			acceptance_decided_at = CASE WHEN $16 OR $15 = '' THEN NULL ELSE risks.acceptance_decided_at END,
			acceptance_note = CASE WHEN $16 OR $15 = '' THEN '' ELSE risks.acceptance_note END,
			updated_at = now()`,
		it.ID, it.SpaceID, in.Category, in.OwnerID, in.Threat, in.Vulnerability, in.Assets, in.Likelihood, in.Impact,
		in.Treatment, in.TreatmentPlan, in.ResidualLikelihood, in.ResidualImpact, in.ReviewDate, status, requestAcceptance, userID); err != nil {
		return Risk{}, err
	}
	after, err := Get(ctx, db, m, it.ID)
	if err != nil {
		return Risk{}, err
	}
	if err := record(ctx, db, it, before, after, &audit.Entry{Action: "risk.update", Before: auditView(before), After: auditView(after)}); err != nil {
		return Risk{}, err
	}
	if requestAcceptance {
		approvers, err := Approvers(ctx, db, m, it.SpaceID, after)
		if err != nil {
			return Risk{}, err
		}
		body := fmt.Sprintf("asks you to approve accepting this risk (score %d, appetite %d)", after.Effective(), m.Appetite)
		if err := notify.Send(ctx, db, it.target(), notify.KindUpdated, userID, body, approvers); err != nil {
			return Risk{}, err
		}
	}
	return after, nil
}

// record passes a risk change to the item change pipeline, so it reaches the
// item's history, webhooks, hooks and the activity feed like any other
// change to the item.
func record(ctx context.Context, db identity.DB, ref ItemRef, before, after Risk, e *audit.Entry) error {
	it, err := items.Get(ctx, db, ref.ID)
	if err != nil {
		return err
	}
	return items.Record(ctx, db, items.ItemChange{Kind: items.ChangeUpdated, Item: it, Changes: changes(before, after), Audit: e})
}

// changes lists what changed between two versions of a risk, as item
// history entries named risk.<attribute>.
func changes(before, after Risk) []items.Change {
	var out []items.Change
	add := func(field string, from, to any) {
		if !reflect.DeepEqual(from, to) {
			out = append(out, items.Change{Field: "risk." + field, From: from, To: to})
		}
	}
	name := func(p *Person) any {
		if p == nil {
			return nil
		}
		return p.DisplayName
	}
	add("category", before.Category, after.Category)
	add("owner", name(before.Owner), name(after.Owner))
	add("threat", before.Threat, after.Threat)
	add("vulnerability", before.Vulnerability, after.Vulnerability)
	add("assets", before.Assets, after.Assets)
	add("likelihood", before.Likelihood, after.Likelihood)
	add("impact", before.Impact, after.Impact)
	add("treatment", before.Treatment, after.Treatment)
	add("treatmentPlan", before.TreatmentPlan, after.TreatmentPlan)
	add("residualLikelihood", before.ResidualLikelihood, after.ResidualLikelihood)
	add("residualImpact", before.ResidualImpact, after.ResidualImpact)
	add("reviewDate", before.ReviewDate, after.ReviewDate)
	add("acceptance", before.Acceptance.Status, after.Acceptance.Status)
	return out
}

func auditView(r Risk) map[string]any {
	return map[string]any{"likelihood": r.Likelihood, "impact": r.Impact, "treatment": r.Treatment,
		"residualLikelihood": r.ResidualLikelihood, "residualImpact": r.ResidualImpact, "reviewDate": r.ReviewDate,
		"acceptance": r.Acceptance.Status}
}

// NeedsAdmin reports whether accepting r needs an organization admin
// rather than a space admin.
func NeedsAdmin(m Matrix, r Risk) bool {
	return m.Approver == "admin" || r.Effective() > m.Appetite
}

// Approvers returns the users who may decide on accepting r.
func Approvers(ctx context.Context, db identity.DB, m Matrix, spaceID string, r Risk) ([]string, error) {
	q := `SELECT id::text FROM users WHERE status = 'active' AND global_role IN ('admin', 'superadmin')`
	if !NeedsAdmin(m, r) {
		q += ` UNION SELECT u.id::text FROM users u WHERE u.status = 'active' AND (
			EXISTS (SELECT 1 FROM space_members sm WHERE sm.space_id = $1 AND sm.role = 'admin' AND sm.principal_type = 'user' AND sm.principal_id = u.id)
			OR EXISTS (SELECT 1 FROM space_members sm JOIN group_members gm ON gm.group_id = sm.principal_id
				WHERE sm.space_id = $1 AND sm.role = 'admin' AND sm.principal_type = 'group' AND gm.user_id = u.id))
			AND NOT ` + authz.UserDeniedSQL("$1", "u.id")
	} else {
		q += ` AND $1::uuid IS NOT NULL`
	}
	rows, err := db.Query(ctx, q, spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ErrNotPending is returned when deciding on a risk that awaits no decision.
var ErrNotPending = fmt.Errorf("%w: this risk is not waiting for an acceptance decision", identity.ErrInvalid)

// Decide approves or rejects a pending risk acceptance.
func Decide(ctx context.Context, db identity.DB, m Matrix, it ItemRef, userID string, approve bool, note string) (Risk, error) {
	r, err := Get(ctx, db, m, it.ID)
	if err != nil {
		return r, err
	}
	if r.Acceptance.Status != "pending" {
		return r, ErrNotPending
	}
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 2000 {
		return r, fmt.Errorf("%w: the note is at most 2000 characters", identity.ErrInvalid)
	}
	status, action, verb := "rejected", "risk.acceptance.reject", "rejected accepting this risk"
	if approve {
		status, action, verb = "approved", "risk.acceptance.approve", "approved accepting this risk"
	}
	if _, err := db.Exec(ctx, `UPDATE risks SET acceptance_status = $2, acceptance_decided_by = $3, acceptance_decided_at = now(),
		acceptance_note = $4, updated_at = now() WHERE item_id = $1`, it.ID, status, userID, note); err != nil {
		return r, err
	}
	after, err := Get(ctx, db, m, it.ID)
	if err != nil {
		return r, err
	}
	if err := record(ctx, db, it, r, after, &audit.Entry{Action: action,
		After: map[string]any{"score": after.Effective(), "appetite": m.Appetite, "note": note}}); err != nil {
		return r, err
	}
	var to []string
	if r.Acceptance.RequestedBy != nil {
		to = append(to, r.Acceptance.RequestedBy.ID)
	}
	if r.Owner != nil {
		to = append(to, r.Owner.ID)
	}
	body := verb
	if note != "" {
		body += ": " + note
	}
	return after, notify.Send(ctx, db, it.target(), notify.KindUpdated, userID, body, to)
}
