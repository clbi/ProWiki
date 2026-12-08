package recurrences

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
)

// Person is a user shown on a recurrence.
type Person struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
}

// Recurrence is a template that creates an item for every occurrence.
type Recurrence struct {
	ID          string       `json:"id"`
	SpaceID     string       `json:"spaceId"`
	SpaceKey    string       `json:"spaceKey"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Type        string       `json:"type"`
	TypeName    string       `json:"typeName"`
	TypeColor   string       `json:"typeColor"`
	Category    string       `json:"category"`
	RRule       string       `json:"rrule"`
	StartDate   string       `json:"startDate"`
	LeadDays    int          `json:"leadDays"`
	Owner       *Person      `json:"owner"`
	Priority    string       `json:"priority"`
	Active      bool         `json:"active"`
	ControlID   *string      `json:"controlId"`
	ControlRef  *string      `json:"controlRef"`
	Upcoming    []string     `json:"upcoming"`
	Recent      []Occurrence `json:"recent"`
	UpdatedAt   time.Time    `json:"updatedAt"`
}

// Occurrence is an item created for a due date.
type Occurrence struct {
	DueDate string  `json:"dueDate"`
	ItemKey *string `json:"itemKey"`
	Status  string  `json:"status"`
	Done    bool    `json:"done"`
}

// Input sets a recurrence's attributes.
type Input struct {
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Type        string  `json:"type"`
	Category    string  `json:"category"`
	RRule       string  `json:"rrule"`
	StartDate   string  `json:"startDate"`
	LeadDays    int     `json:"leadDays"`
	OwnerID     *string `json:"ownerId"`
	Priority    string  `json:"priority"`
	Active      bool    `json:"active"`
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", identity.ErrInvalid, fmt.Sprintf(format, args...))
}

func (in *Input) validate() (Rule, time.Time, error) {
	in.Title, in.Category = strings.TrimSpace(in.Title), strings.TrimSpace(in.Category)
	if in.Title == "" || len(in.Title) > 250 {
		return Rule{}, time.Time{}, invalid("title must be 1 to 250 characters")
	}
	if len(in.Category) > 60 {
		return Rule{}, time.Time{}, invalid("category is limited to 60 characters")
	}
	if len(in.Description) > 20000 {
		return Rule{}, time.Time{}, invalid("description is limited to 20000 characters")
	}
	if in.LeadDays < 0 || in.LeadDays > 365 {
		return Rule{}, time.Time{}, invalid("lead time must be 0 to 365 days")
	}
	r, err := ParseRule(in.RRule)
	if err != nil {
		return r, time.Time{}, invalid("schedule: %v", err)
	}
	in.RRule = r.String()
	start, err := time.Parse(time.DateOnly, in.StartDate)
	if err != nil {
		return r, start, invalid("start date must be a date like 2027-01-01")
	}
	if in.Priority == "" {
		in.Priority = "medium"
	}
	return r, start, nil
}

const columns = `r.id, r.space_id, s.key, r.title, r.description, t.key, t.name, t.color, r.category, r.rrule,
	to_char(r.start_date, 'YYYY-MM-DD'), r.lead_days, r.priority, r.active, r.control_id, c.ref, r.updated_at,
	o.id, o.display_name, o.email`

const from = ` FROM recurrences r JOIN spaces s ON s.id = r.space_id JOIN item_types t ON t.id = r.type_id
	LEFT JOIN controls c ON c.id = r.control_id LEFT JOIN users o ON o.id = r.owner_id`

func scan(row pgx.Row) (Recurrence, error) {
	var r Recurrence
	var oid, oname, oemail *string
	err := row.Scan(&r.ID, &r.SpaceID, &r.SpaceKey, &r.Title, &r.Description, &r.Type, &r.TypeName, &r.TypeColor, &r.Category, &r.RRule,
		&r.StartDate, &r.LeadDays, &r.Priority, &r.Active, &r.ControlID, &r.ControlRef, &r.UpdatedAt, &oid, &oname, &oemail)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, identity.ErrNotFound
	}
	if oid != nil {
		r.Owner = &Person{ID: *oid, DisplayName: *oname, Email: *oemail}
	}
	r.Upcoming, r.Recent = []string{}, []Occurrence{}
	return r, err
}

// upcoming fills the next due dates from today.
func (r *Recurrence) upcoming(today time.Time, n int) {
	rule, err := ParseRule(r.RRule)
	start, err2 := time.Parse(time.DateOnly, r.StartDate)
	if err != nil || err2 != nil || !r.Active {
		return
	}
	for _, t := range rule.Between(start, today, today.AddDate(5, 0, 0), n) {
		r.Upcoming = append(r.Upcoming, t.Format(time.DateOnly))
	}
}

// List returns a space's recurrences by title, with upcoming and recent dates.
func List(ctx context.Context, db identity.DB, spaceID string, today time.Time) ([]Recurrence, error) {
	rows, err := db.Query(ctx, `SELECT `+columns+from+` WHERE r.space_id = $1 ORDER BY r.category, r.title`, spaceID)
	if err != nil {
		return nil, err
	}
	var out []Recurrence
	index := map[string]int{}
	for rows.Next() {
		r, err := scan(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		r.upcoming(today, 3)
		index[r.ID] = len(out)
		out = append(out, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	rows, err = db.Query(ctx, `SELECT recurrence_id, due_date, item_key, status, done FROM (
			SELECT o.recurrence_id, to_char(o.due_date, 'YYYY-MM-DD') AS due_date,
				CASE WHEN i.id IS NOT NULL THEN s.key || '-' || i.number END AS item_key, coalesce(st.name, '') AS status,
				coalesce(st.category = 'done', false) AS done,
				row_number() OVER (PARTITION BY o.recurrence_id ORDER BY o.due_date DESC) AS n
			FROM recurrence_occurrences o JOIN recurrences r ON r.id = o.recurrence_id
			LEFT JOIN items i ON i.id = o.item_id AND i.deleted_at IS NULL LEFT JOIN spaces s ON s.id = i.space_id
			LEFT JOIN statuses st ON st.id = i.status_id
			WHERE r.space_id = $1) x WHERE n <= 3 ORDER BY due_date DESC`, spaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var o Occurrence
		if err := rows.Scan(&id, &o.DueDate, &o.ItemKey, &o.Status, &o.Done); err != nil {
			return nil, err
		}
		r := &out[index[id]]
		r.Recent = append(r.Recent, o)
	}
	return out, rows.Err()
}

// Get returns a recurrence.
func Get(ctx context.Context, db identity.DB, id string, today time.Time) (Recurrence, error) {
	r, err := scan(db.QueryRow(ctx, `SELECT `+columns+from+` WHERE r.id::text = $1`, id))
	if err == nil {
		r.upcoming(today, 5)
	}
	return r, err
}

func typeID(ctx context.Context, db identity.DB, spaceID, key string) (string, error) {
	var id string
	err := db.QueryRow(ctx, `SELECT id FROM item_types WHERE space_id = $1 AND key = $2`, spaceID, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", invalid("unknown item type %q", key)
	}
	return id, err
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
		return invalid("owner must be an active user")
	}
	return nil
}

// Create adds a recurrence. Items are created from today on, never for
// past due dates.
func Create(ctx context.Context, tx pgx.Tx, spaceID, userID string, in Input, today time.Time) (Recurrence, error) {
	if _, _, err := in.validate(); err != nil {
		return Recurrence{}, err
	}
	if err := checkOwner(ctx, tx, in.OwnerID); err != nil {
		return Recurrence{}, err
	}
	tid, err := typeID(ctx, tx, spaceID, in.Type)
	if err != nil {
		return Recurrence{}, err
	}
	var id string
	if err := tx.QueryRow(ctx, `INSERT INTO recurrences (space_id, title, description, type_id, category, rrule, start_date, lead_days,
			owner_id, priority, active, generated_until, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7::date, $8, $9, $10, $11, $12::date - 1, $13) RETURNING id`,
		spaceID, in.Title, in.Description, tid, in.Category, in.RRule, in.StartDate, in.LeadDays, in.OwnerID, in.Priority, in.Active,
		today.Format(time.DateOnly), userID).Scan(&id); err != nil {
		return Recurrence{}, err
	}
	if err := audit.Record(ctx, tx, audit.Entry{Action: "recurrence.create", ObjectType: "recurrence", ObjectID: id, SpaceID: &spaceID, After: in}); err != nil {
		return Recurrence{}, err
	}
	return Get(ctx, tx, id, today)
}

// Update changes a recurrence. Occurrences already created stay.
func Update(ctx context.Context, tx pgx.Tx, r Recurrence, in Input, today time.Time) (Recurrence, error) {
	if r.ControlID != nil {
		return Recurrence{}, invalid("control tests are scheduled from the control")
	}
	if _, _, err := in.validate(); err != nil {
		return Recurrence{}, err
	}
	if err := checkOwner(ctx, tx, in.OwnerID); err != nil {
		return Recurrence{}, err
	}
	tid, err := typeID(ctx, tx, r.SpaceID, in.Type)
	if err != nil {
		return Recurrence{}, err
	}
	// A changed schedule should not create items for dates already passed.
	if _, err := tx.Exec(ctx, `UPDATE recurrences SET title = $2, description = $3, type_id = $4, category = $5, rrule = $6, start_date = $7::date,
			lead_days = $8, owner_id = $9, priority = $10, active = $11, updated_at = now(),
			generated_until = CASE WHEN rrule <> $6 OR start_date <> $7::date OR (NOT active AND $11)
				THEN greatest(generated_until, $12::date - 1) ELSE generated_until END
		WHERE id = $1`, r.ID, in.Title, in.Description, tid, in.Category, in.RRule, in.StartDate, in.LeadDays, in.OwnerID, in.Priority, in.Active,
		today.Format(time.DateOnly)); err != nil {
		return Recurrence{}, err
	}
	if err := audit.Record(ctx, tx, audit.Entry{Action: "recurrence.update", ObjectType: "recurrence", ObjectID: r.ID, SpaceID: &r.SpaceID,
		Before: map[string]any{"title": r.Title, "rrule": r.RRule, "active": r.Active}, After: in}); err != nil {
		return Recurrence{}, err
	}
	return Get(ctx, tx, r.ID, today)
}

// Delete removes a recurrence; items it created stay.
func Delete(ctx context.Context, tx pgx.Tx, r Recurrence) error {
	if r.ControlID != nil {
		return invalid("turn off test scheduling on the control instead")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM recurrences WHERE id = $1`, r.ID); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Entry{Action: "recurrence.delete", ObjectType: "recurrence", ObjectID: r.ID, SpaceID: &r.SpaceID,
		Before: map[string]any{"title": r.Title, "rrule": r.RRule}})
}

var quarters = []string{"Q1", "Q2", "Q3", "Q4"}

// RenderTitle fills {{date}}, {{year}}, {{month}} and {{quarter}} with the due date.
func RenderTitle(title string, due time.Time) string {
	return strings.NewReplacer(
		"{{date}}", due.Format(time.DateOnly),
		"{{year}}", due.Format("2006"),
		"{{month}}", due.Format("January"),
		"{{quarter}}", quarters[(int(due.Month())-1)/3],
	).Replace(title)
}

// docOf turns plain text into a document with one paragraph per line.
func docOf(text string) json.RawMessage {
	type node struct {
		Type    string `json:"type"`
		Text    string `json:"text,omitempty"`
		Content []node `json:"content,omitempty"`
	}
	doc := node{Type: "doc"}
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		p := node{Type: "paragraph"}
		if line = strings.TrimSpace(line); line != "" {
			p.Content = []node{{Type: "text", Text: line}}
		}
		doc.Content = append(doc.Content, p)
	}
	b, _ := json.Marshal(doc)
	return b
}

type pending struct {
	id, spaceID, title, description, typeKey, rrule, priority string
	start                                                     time.Time
	until                                                     *time.Time
	leadDays                                                  int
	ownerID, createdBy, controlID                             *string
}

// Generate creates items for occurrences due within each recurrence's lead
// time. It is safe to run often and from several instances: occurrences are
// unique per due date.
func Generate(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, today time.Time) (int, error) {
	today = day(today)
	ctx = audit.WithActor(ctx, audit.SystemActor)
	rows, err := pool.Query(ctx, `SELECT r.id, r.space_id, r.title, r.description, t.key, r.rrule, r.priority, r.start_date, r.generated_until,
			r.lead_days, r.owner_id, r.created_by, r.control_id
		FROM recurrences r JOIN item_types t ON t.id = r.type_id JOIN spaces s ON s.id = r.space_id
		WHERE r.active AND `+authz.ActiveSpace("s")+` AND coalesce(r.generated_until, '-infinity') < $1::date + r.lead_days`, today.Format(time.DateOnly))
	if err != nil {
		return 0, err
	}
	var list []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.id, &p.spaceID, &p.title, &p.description, &p.typeKey, &p.rrule, &p.priority, &p.start, &p.until,
			&p.leadDays, &p.ownerID, &p.createdBy, &p.controlID); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	created := 0
	for _, p := range list {
		n, err := generateOne(ctx, pool, p, today)
		if err != nil {
			log.WarnContext(ctx, "recurrence failed", "recurrence", p.id, "error", err)
			continue
		}
		created += n
	}
	return created, nil
}

func generateOne(ctx context.Context, pool *pgxpool.Pool, p pending, today time.Time) (int, error) {
	rule, err := ParseRule(p.rrule)
	if err != nil {
		return 0, err
	}
	horizon := today.AddDate(0, 0, p.leadDays)
	// Continue after the last date handled; this also catches up dates
	// missed while ProWiki was not running.
	from := p.start
	if p.until != nil {
		from = p.until.AddDate(0, 0, 1)
	}
	created := 0
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		// Lock the recurrence so two instances do not both create items.
		var locked string
		if err := tx.QueryRow(ctx, `SELECT id FROM recurrences WHERE id = $1 FOR UPDATE SKIP LOCKED`, p.id).Scan(&locked); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return err
		}
		reporter := ""
		if p.createdBy != nil {
			reporter = *p.createdBy
		}
		for _, due := range rule.Between(p.start, from, horizon, 50) {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM recurrence_occurrences WHERE recurrence_id = $1 AND due_date = $2)`, p.id, due).Scan(&exists); err != nil {
				return err
			}
			if exists {
				continue
			}
			dueS := due.Format(time.DateOnly)
			startS := due.AddDate(0, 0, -p.leadDays).Format(time.DateOnly)
			n := items.New{Type: p.typeKey, Title: RenderTitle(p.title, due), AssigneeID: p.ownerID, Priority: p.priority, DueDate: &dueS, StartDate: &startS,
				Labels: []string{"recurring"}}
			if strings.TrimSpace(p.description) != "" {
				n.Description = docOf(p.description)
			}
			it, err := items.Create(ctx, tx, p.spaceID, reporter, n)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO recurrence_occurrences (recurrence_id, due_date, item_id) VALUES ($1, $2, $3)`, p.id, due, it.ID); err != nil {
				return err
			}
			if p.controlID != nil {
				if _, err := tx.Exec(ctx, `INSERT INTO control_links (control_id, kind, item_id) VALUES ($1, 'evidence', $2) ON CONFLICT DO NOTHING`, *p.controlID, it.ID); err != nil {
					return err
				}
			}
			created++
		}
		_, err := tx.Exec(ctx, `UPDATE recurrences SET generated_until = $2 WHERE id = $1`, p.id, horizon)
		return err
	})
	return created, err
}

// RunNow creates the items a recurrence has due within its lead time.
func RunNow(ctx context.Context, pool *pgxpool.Pool, r Recurrence, today time.Time) (int, error) {
	var p pending
	err := pool.QueryRow(ctx, `SELECT r.id, r.space_id, r.title, r.description, t.key, r.rrule, r.priority, r.start_date, r.generated_until,
			r.lead_days, r.owner_id, r.created_by, r.control_id
		FROM recurrences r JOIN item_types t ON t.id = r.type_id WHERE r.id = $1`, r.ID).Scan(&p.id, &p.spaceID, &p.title, &p.description, &p.typeKey,
		&p.rrule, &p.priority, &p.start, &p.until, &p.leadDays, &p.ownerID, &p.createdBy, &p.controlID)
	if err != nil {
		return 0, err
	}
	return generateOne(audit.WithActor(ctx, audit.SystemActor), pool, p, day(today))
}
