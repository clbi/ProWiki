// Package contracts runs contract spaces: the contract register with
// notice deadlines, reminders before a contract must be renewed or
// terminated, automatic renewal, and the pages a new contract space starts
// with.
package contracts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/notify"
	"github.com/clbi/prowiki/internal/pages"
	"github.com/clbi/prowiki/internal/recurrences"
)

// TypeKey is the item type key of contracts.
const TypeKey = "contract"

// DefaultRemindDays is how many days before the notice deadline the first
// reminder goes out when a contract does not say.
const DefaultRemindDays = 60

// Statuses of the contract workflow that the reminders use.
const (
	StatusActive   = "Active"
	StatusExpiring = "Expiring"
	StatusExpired  = "Expired"
)

// Terms are the dates of a contract that reminders follow.
type Terms struct {
	End          *time.Time
	NoticeMonths int
	AutoRenew    bool
	RenewMonths  int
	RemindDays   int
}

// TermsOf reads the terms from a contract's field values.
func TermsOf(fields map[string]any) Terms {
	t := Terms{RemindDays: DefaultRemindDays}
	if s, ok := fields[items.ContractEndDate].(string); ok {
		if d, err := time.Parse(time.DateOnly, s); err == nil {
			t.End = &d
		}
	}
	num := func(k string) int {
		if f, ok := fields[k].(float64); ok && f > 0 && f < 10000 {
			return int(math.Round(f))
		}
		return 0
	}
	t.NoticeMonths = num(items.ContractNoticeMonths)
	t.RenewMonths = num(items.ContractRenewMonths)
	if v, ok := fields[items.ContractRemindDays].(float64); ok && v >= 0 && v < 10000 {
		t.RemindDays = int(math.Round(v))
	}
	t.AutoRenew, _ = fields[items.ContractAutoRenew].(bool)
	return t
}

// NoticeDeadline is the last day to give notice: the end date minus the
// notice period. Without an end date there is none.
func (t Terms) NoticeDeadline() *time.Time {
	if t.End == nil {
		return nil
	}
	d := t.End.AddDate(0, -t.NoticeMonths, 0)
	return &d
}

// RemindFrom is the first day of the reminder window before the notice
// deadline.
func (t Terms) RemindFrom() *time.Time {
	d := t.NoticeDeadline()
	if d == nil {
		return nil
	}
	r := d.AddDate(0, 0, -t.RemindDays)
	return &r
}

// Renewed returns the end date after automatic renewals that are due by
// today, and whether there were any.
func (t Terms) Renewed(today time.Time) (time.Time, bool) {
	if t.End == nil || !t.AutoRenew || t.RenewMonths <= 0 || !today.After(*t.End) {
		return time.Time{}, false
	}
	end := *t.End
	for n := 0; !end.After(today) && n < 1000; n++ {
		end = end.AddDate(0, t.RenewMonths, 0)
	}
	return end, true
}

// Vendor is an item a contract is linked to with "is contract for".
type Vendor struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

// Row is a contract in the register.
type Row struct {
	Key            string         `json:"key"`
	Title          string         `json:"title"`
	SpaceKey       string         `json:"spaceKey"`
	Status         string         `json:"status"`
	StatusCategory string         `json:"statusCategory"`
	Owner          *items.UserRef `json:"owner"`
	Fields         map[string]any `json:"fields"`
	NoticeDeadline *string        `json:"noticeDeadline"`
	// DaysToNotice counts days from today to the notice deadline; negative
	// once it has passed.
	DaysToNotice *int `json:"daysToNotice"`
	// Attention is set for active and expiring contracts: "notice" in the reminder window,
	// "passed" once the notice deadline has passed, "" otherwise.
	Attention string   `json:"attention"`
	Vendors   []Vendor `json:"vendors"`
}

// Register lists the contracts the principal can see, in one space or all,
// nearest notice deadline first. Field values the principal may not see
// are left out.
func Register(ctx context.Context, q identity.DB, p auth.Principal, spaceID string, today time.Time) ([]Row, error) {
	cond, args := authz.ItemFilter(p, "i", "s", 0)
	where := []string{"i.deleted_at IS NULL", "t.key = '" + TypeKey + "'", cond}
	if spaceID != "" {
		args = append(args, spaceID)
		where = append(where, fmt.Sprintf("s.id = $%d", len(args)))
	} else {
		where = append(where, authz.ActiveSpace("s"))
	}
	rows, err := q.Query(ctx, `SELECT i.id, i.type_id, s.key || '-' || i.number, i.title, s.key, st.name, st.category, i.fields,
			coalesce(o.id, a.id)::text, coalesce(o.display_name, a.display_name), coalesce(o.email, a.email)
		FROM items i JOIN item_types t ON t.id = i.type_id JOIN spaces s ON s.id = i.space_id JOIN statuses st ON st.id = i.status_id
		LEFT JOIN users o ON o.id::text = i.fields->>'`+items.ContractOwner+`'
		LEFT JOIN users a ON a.id = i.assignee_id
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY s.key, i.number`, args...)
	if err != nil {
		return nil, err
	}
	hidden, err := authz.HiddenFields(ctx, q, p)
	if err != nil {
		rows.Close()
		return nil, err
	}
	var out []Row
	var ids []string
	day0 := day(today)
	for rows.Next() {
		var r Row
		var id, typeID string
		var raw []byte
		var ownerID, ownerName, ownerEmail *string
		if err := rows.Scan(&id, &typeID, &r.Key, &r.Title, &r.SpaceKey, &r.Status, &r.StatusCategory, &raw, &ownerID, &ownerName, &ownerEmail); err != nil {
			rows.Close()
			return nil, err
		}
		if err := json.Unmarshal(raw, &r.Fields); err != nil {
			rows.Close()
			return nil, err
		}
		for k := range hidden[typeID] {
			delete(r.Fields, k)
		}
		if ownerID != nil && !hidden[typeID][items.ContractOwner] {
			r.Owner = &items.UserRef{ID: *ownerID, DisplayName: deref(ownerName), Email: deref(ownerEmail)}
		}
		terms := TermsOf(r.Fields)
		if d := terms.NoticeDeadline(); d != nil {
			s := d.Format(time.DateOnly)
			n := int(d.Sub(day0).Hours() / 24)
			r.NoticeDeadline, r.DaysToNotice = &s, &n
			if r.Status == StatusActive || r.Status == StatusExpiring {
				switch {
				case n < 0:
					r.Attention = "passed"
				case !day0.Before(*terms.RemindFrom()):
					r.Attention = "notice"
				}
			}
		}
		r.Vendors = []Vendor{}
		out = append(out, r)
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return out, nil
	}
	// Linked vendors the principal can see.
	lcond, largs := authz.ItemFilter(p, "v", "s", 1)
	lrows, err := q.Query(ctx, `SELECT l.source_id::text, s.key || '-' || v.number, v.title
		FROM item_links l JOIN items v ON v.id = l.target_id JOIN spaces s ON s.id = v.space_id
		WHERE l.type = 'contract_for' AND l.source_id = ANY($1::uuid[]) AND v.deleted_at IS NULL AND `+lcond+`
		ORDER BY v.title`, append([]any{ids}, largs...)...)
	if err != nil {
		return nil, err
	}
	defer lrows.Close()
	index := map[string]int{}
	for i, id := range ids {
		index[id] = i
	}
	for lrows.Next() {
		var src string
		var v Vendor
		if err := lrows.Scan(&src, &v.Key, &v.Title); err != nil {
			return nil, err
		}
		if i, ok := index[src]; ok {
			out[i].Vendors = append(out[i].Vendors, v)
		}
	}
	return out, lrows.Err()
}

// Remind looks at every open contract once: it moves contracts whose
// notice deadline nears to Expiring and reminds the owner and watchers,
// renews contracts that renew automatically, and moves the rest to Expired
// after the end date. It returns how many contracts it changed or
// reminded about.
func Remind(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, today time.Time) (int, error) {
	today = day(today)
	ctx = audit.WithActor(ctx, audit.SystemActor)
	rows, err := pool.Query(ctx, `SELECT i.id FROM items i JOIN item_types t ON t.id = i.type_id
		JOIN statuses st ON st.id = i.status_id JOIN spaces s ON s.id = i.space_id
		WHERE t.key = $1 AND i.deleted_at IS NULL AND s.archived_at IS NULL AND st.name IN ($2, $3)
			AND i.fields ? '`+items.ContractEndDate+`'`, TypeKey, StatusActive, StatusExpiring)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		var changed bool
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			var locked string
			if err := tx.QueryRow(ctx, `SELECT id FROM items WHERE id = $1 FOR UPDATE SKIP LOCKED`, id).Scan(&locked); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil
				}
				return err
			}
			var err error
			changed, err = remindOne(ctx, tx, id, today)
			return err
		})
		if err != nil {
			log.WarnContext(ctx, "contract reminder failed", "item", id, "error", err)
			continue
		}
		if changed {
			n++
		}
	}
	return n, nil
}

func remindOne(ctx context.Context, tx pgx.Tx, id string, today time.Time) (bool, error) {
	it, err := items.Get(ctx, tx, id)
	if err != nil {
		return false, err
	}
	terms := TermsOf(it.Fields)
	if terms.End == nil || (it.StatusName != StatusActive && it.StatusName != StatusExpiring) {
		return false, nil
	}
	recipients := []string{}
	if s, ok := it.Fields[items.ContractOwner].(string); ok {
		recipients = append(recipients, s)
	}
	if it.Assignee != nil {
		recipients = append(recipients, it.Assignee.ID)
	}
	move := func(to string) error {
		after, err := items.Move(ctx, tx, it.ID, to, authz.RoleAdmin)
		it = after
		return err
	}
	tell := func(body string) error {
		return items.NotifyWatchers(ctx, tx, it, notify.KindReminder, body, recipients...)
	}
	end := terms.End.Format(time.DateOnly)

	// After the end date: renew or expire.
	if today.After(*terms.End) {
		if newEnd, ok := terms.Renewed(today); ok {
			v, _ := json.Marshal(map[string]string{items.ContractEndDate: newEnd.Format(time.DateOnly)})
			after, err := items.Update(ctx, tx, it.ID, items.Patch{"fields": v})
			if err != nil {
				return false, err
			}
			it = after
			if it.StatusName == StatusExpiring {
				if err := move(StatusActive); err != nil {
					return false, err
				}
			}
			return true, tell(fmt.Sprintf("renewed it automatically: the term ended %s and the contract now runs until %s.", end, newEnd.Format(time.DateOnly)))
		}
		if err := move(StatusExpired); err != nil {
			return false, err
		}
		return true, tell("moved it to Expired: the contract ended " + end + ".")
	}

	deadline, from := *terms.NoticeDeadline(), *terms.RemindFrom()
	if today.Before(from) {
		// Out of the window, for example after a new end date.
		if it.StatusName == StatusExpiring {
			return true, move(StatusActive)
		}
		return false, nil
	}
	changed := false
	if it.StatusName == StatusActive {
		if err := move(StatusExpiring); err != nil {
			return false, err
		}
		changed = true
	}
	kind, days := "notice", int(deadline.Sub(today).Hours()/24)
	if !today.Before(deadline.AddDate(0, 0, -7)) {
		kind = "notice_week"
	}
	if today.After(deadline) {
		kind = "notice_passed"
	}
	tag, err := tx.Exec(ctx, `INSERT INTO contract_reminders (item_id, kind, deadline) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, it.ID, kind, deadline)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return changed, nil
	}
	what := "the contract ends " + end
	if terms.AutoRenew && terms.RenewMonths > 0 {
		what = fmt.Sprintf("the contract renews automatically for %d months on %s unless notice is given", terms.RenewMonths, end)
	}
	var body string
	switch kind {
	case "notice_passed":
		body = fmt.Sprintf("reminds you: the notice deadline was %s and %s.", deadline.Format(time.DateOnly), what)
	default:
		body = fmt.Sprintf("reminds you to give notice by %s (%s) if the contract should not continue; %s. Decide whether to renew, renegotiate or terminate.",
			deadline.Format(time.DateOnly), inDays(days), what)
	}
	return true, tell(body)
}

func inDays(n int) string {
	switch n {
	case 0:
		return "today"
	case 1:
		return "tomorrow"
	}
	return fmt.Sprintf("in %d days", n)
}

// SeedSpace adds the start pages and the yearly contract review to a new
// contract space.
func SeedSpace(ctx context.Context, tx pgx.Tx, spaceID, spaceKey, userID string, today time.Time) error {
	md := func(s string) []byte { return pages.DocFromMarkdown(s, spaceKey) }
	root, err := pages.Create(ctx, tx, spaceID, userID, pages.New{Title: "Contract management", Body: md(
		"This space holds our contracts with customers, suppliers and partners. Each contract is an item with parties, value, term, notice period and renewal.\n\n" +
			"## How to use this space\n" +
			"- Create a contract under Items and fill in the counterparty, contract owner, start and end dates, and the notice period.\n" +
			"- Attach the signed agreement to the contract, or link to it in Signed document.\n" +
			"- Link the contract to the supplier with \"is contract for\", so the supplier shows its contracts.\n" +
			"- A contract goes Draft, In review, Awaiting approval and Active. Space admins approve.\n" +
			"- Before the notice deadline (end date minus notice period) the contract moves to Expiring and the owner and watchers get a reminder. Decide to renew, extend or terminate.\n" +
			"- Contracts that renew automatically get a new end date when the term ends; the others move to Expired.\n" +
			"- The Contracts view lists every contract with its notice deadline. Deadlines also show on the annual wheel.\n\n" +
			"## Active contracts\n" +
			"[[items type = contract AND status in (Active, Expiring)]]\n")})
	if err != nil {
		return err
	}
	if _, err := pages.Create(ctx, tx, spaceID, userID, pages.New{ParentID: &root.ID, Title: "Contract process", Body: md(
		"## Before signing\n" +
			"- Check the counterparty and, for suppliers, the supplier assessment.\n" +
			"- If the counterparty processes personal data for us, answer yes on the contract: that creates a task for the data processing agreement.\n" +
			"- Legal or the contract owner reviews the terms (In review).\n" +
			"- Send for approval. A space admin approves according to the delegation of authority.\n\n" +
			"## During the term\n" +
			"- The contract owner follows up deliveries, prices and obligations.\n" +
			"- Reminders come before the notice deadline. Decide in time whether to renew, renegotiate or terminate.\n\n" +
			"## Ending\n" +
			"- Give notice in writing before the deadline and record it on the contract.\n" +
			"- Move the contract to Terminated, or to Renewed when a new contract replaces it, and link the new one.\n")}); err != nil {
		return err
	}
	start := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0)
	_, err = recurrences.Create(ctx, tx, spaceID, userID, recurrences.Input{Title: "Contract portfolio review {{year}}",
		Description: "Go through all active contracts: owners, values, end dates and notice periods. Terminate what we no longer need.",
		Type:        "task", Category: "Contracts", RRule: "FREQ=YEARLY;BYMONTH=9;BYMONTHDAY=1", StartDate: start.Format(time.DateOnly),
		LeadDays: 30, OwnerID: &userID, Priority: "medium", Active: true}, today)
	return err
}

func day(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
