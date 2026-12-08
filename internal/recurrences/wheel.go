package recurrences

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
)

// Event is a dated entry on the annual wheel and calendar.
type Event struct {
	Date         string  `json:"date"`
	Title        string  `json:"title"`
	Category     string  `json:"category"`
	Kind         string  `json:"kind"` // recurrence, page_review, risk_review, contract_notice, contract_end or control_evidence
	SpaceKey     string  `json:"spaceKey"`
	ItemKey      *string `json:"itemKey,omitempty"`
	PageID       *string `json:"pageId,omitempty"`
	RecurrenceID *string `json:"recurrenceId,omitempty"`
	ControlID    *string `json:"controlId,omitempty"`
	Status       string  `json:"status,omitempty"`
	Done         bool    `json:"done"`
	// Planned is true for a future occurrence that has no item yet.
	Planned bool `json:"planned"`
}

// Categories for entries that do not come from recurrences.
const (
	CategoryPageReviews = "Page reviews"
	CategoryRiskReviews = "Risk reviews"
	CategoryContracts   = "Contracts"
	CategoryEvidence    = "Control evidence"
)

// Wheel lists a year's events that the principal may see, in one space
// (spaceID) or in every active space they can view. Restricted items are
// left out, and contract dates are left out where the end date or notice
// period field is hidden from the principal. Page reviews include pages
// the principal may not be able to open; filter them with the returned
// page ids.
func Wheel(ctx context.Context, db identity.DB, p auth.Principal, spaceID string, year int) ([]Event, error) {
	first := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	last := time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC)
	caller := items.As(p)
	where, args := authz.SpaceFilter(p, "s", 0)
	if spaceID != "" {
		args = append(args, spaceID)
		where += fmt.Sprintf(" AND s.id = $%d", len(args))
	} else {
		where += " AND " + authz.ActiveSpace("s")
	}
	// Each query numbers its own parameters after the space filter's:
	// filterArgs are those alone, spaceArgs add the year's first and last
	// day, and args then the item conditions.
	filterArgs := slices.Clone(args)
	args = append(args, first, last)
	pFirst, pLast := fmt.Sprintf("$%d::date", len(args)-1), fmt.Sprintf("$%d::date", len(args))
	spaceArgs := slices.Clone(args) // for queries without items
	// where already limits the spaces, so the item condition only adds
	// item restrictions.
	itemCond, itemArgs := caller.Visible(items.Scope{ArgOffset: len(args), IncludeArchived: true})
	args = append(args, itemArgs...)
	itemArgsEnd := len(args)
	hidden, err := caller.HiddenByField(ctx, db)
	if err != nil {
		return nil, err
	}
	args = append(args, nonNil(hidden[items.ContractEndDate]), nonNil(hidden[items.ContractNoticeMonths]))
	pEndHidden, pNoticeHidden := fmt.Sprintf("$%d::uuid[]", len(args)-1), fmt.Sprintf("$%d::uuid[]", len(args))
	var out []Event

	// Occurrences with items in the year, from any recurrence.
	rows, err := db.Query(ctx, `SELECT r.id, to_char(o.due_date, 'YYYY-MM-DD'), coalesce(i.title, r.title), r.category, s.key,
			CASE WHEN i.id IS NOT NULL THEN s.key || '-' || i.number END, coalesce(st.name, ''), coalesce(st.category = 'done', false)
		FROM recurrence_occurrences o JOIN recurrences r ON r.id = o.recurrence_id JOIN spaces s ON s.id = r.space_id
		LEFT JOIN items i ON i.id = o.item_id AND i.deleted_at IS NULL LEFT JOIN statuses st ON st.id = i.status_id
		WHERE `+where+` AND `+itemCond+` AND o.due_date BETWEEN `+pFirst+` AND `+pLast, args[:itemArgsEnd]...)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for rows.Next() {
		var e Event
		var rid string
		if err := rows.Scan(&rid, &e.Date, &e.Title, &e.Category, &e.SpaceKey, &e.ItemKey, &e.Status, &e.Done); err != nil {
			rows.Close()
			return nil, err
		}
		e.Kind, e.RecurrenceID = "recurrence", &rid
		have[rid+e.Date] = true
		out = append(out, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Planned occurrences of active recurrences.
	rows, err = db.Query(ctx, `SELECT r.id, r.title, r.category, s.key, r.rrule, r.start_date FROM recurrences r JOIN spaces s ON s.id = r.space_id
		WHERE `+where+` AND r.active AND r.start_date <= `+pLast+` AND `+pFirst+` <= `+pLast, spaceArgs...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var rid, title, category, spaceKey, rrule string
		var start time.Time
		if err := rows.Scan(&rid, &title, &category, &spaceKey, &rrule, &start); err != nil {
			rows.Close()
			return nil, err
		}
		rule, err := ParseRule(rrule)
		if err != nil {
			continue
		}
		for _, t := range rule.Between(start, first, last, 400) {
			date := t.Format(time.DateOnly)
			if have[rid+date] {
				continue
			}
			id := rid
			out = append(out, Event{Date: date, Title: RenderTitle(title, t), Category: category, Kind: "recurrence", SpaceKey: spaceKey,
				RecurrenceID: &id, Planned: true})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Page and risk review dates.
	rows, err = db.Query(ctx, `SELECT 'page_review', p.id::text, NULL, to_char(p.review_date, 'YYYY-MM-DD'), p.title, s.key, '', false
			FROM pages p JOIN spaces s ON s.id = p.space_id
			WHERE `+where+` AND p.deleted_at IS NULL AND p.review_date BETWEEN `+pFirst+` AND `+pLast+`
		UNION ALL
		SELECT 'risk_review', NULL, s.key || '-' || i.number, to_char(k.review_date, 'YYYY-MM-DD'), i.title, s.key, st.name, st.category = 'done'
			FROM risks k JOIN items i ON i.id = k.item_id JOIN spaces s ON s.id = i.space_id JOIN statuses st ON st.id = i.status_id
			WHERE `+where+` AND `+itemCond+` AND k.review_date BETWEEN `+pFirst+` AND `+pLast+`
		UNION ALL
		SELECT c.kind, NULL, s.key || '-' || i.number, to_char(c.date, 'YYYY-MM-DD'), i.title, s.key, st.name, st.category = 'done'
			FROM items i JOIN item_types t ON t.id = i.type_id AND t.key = 'contract'
			JOIN spaces s ON s.id = i.space_id JOIN statuses st ON st.id = i.status_id
			CROSS JOIN LATERAL (
				SELECT 'contract_end' AS kind, (i.fields->>'end_date')::date AS date
				UNION ALL
				SELECT 'contract_notice', (i.fields->>'end_date')::date - make_interval(months => round((i.fields->>'notice_months')::numeric)::int)
				WHERE jsonb_typeof(i.fields->'notice_months') = 'number' AND (i.fields->>'notice_months')::numeric BETWEEN 1 AND 9999
					AND NOT i.type_id = ANY(`+pNoticeHidden+`)
			) c
			WHERE `+where+` AND `+itemCond+` AND i.fields->>'end_date' ~ '^\d{4}-\d{2}-\d{2}$'
				AND NOT i.type_id = ANY(`+pEndHidden+`)
				AND c.date BETWEEN `+pFirst+` AND `+pLast, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.Kind, &e.PageID, &e.ItemKey, &e.Date, &e.Title, &e.SpaceKey, &e.Status, &e.Done); err != nil {
			return nil, err
		}
		switch e.Kind {
		case "risk_review":
			e.Category = CategoryRiskReviews
			e.Title = "Review risk: " + e.Title
		case "contract_notice":
			e.Category = CategoryContracts
			e.Title = "Notice deadline: " + e.Title
		case "contract_end":
			e.Category = CategoryContracts
			e.Title = "Contract ends: " + e.Title
		default:
			e.Category = CategoryPageReviews
			e.Title = "Review page: " + e.Title
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	ev, err := evidenceEvents(ctx, db, where, filterArgs, first, last, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	out = append(out, ev...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

// evidenceEvents are the dates in [first, last] when controls need new
// evidence: the next due date, then one per interval after it. An
// implemented control with an interval but no evidence yet is due today.
// The rules match controls.EvidenceDueSQL and EvidenceOverdueSQL.
func evidenceEvents(ctx context.Context, db identity.DB, where string, args []any, first, last, now time.Time) ([]Event, error) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	rows, err := db.Query(ctx, `SELECT c.id::text, c.ref, c.title, s.key, c.status, c.evidence_frequency_months, c.last_evidence_at
		FROM controls c JOIN spaces s ON s.id = c.space_id
		WHERE `+where+` AND c.evidence_frequency_months IS NOT NULL AND c.status <> 'not_applicable'`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var id, ref, title, spaceKey, status string
		var months int
		var lastAt *time.Time
		if err := rows.Scan(&id, &ref, &title, &spaceKey, &status, &months, &lastAt); err != nil {
			return nil, err
		}
		add := func(d time.Time, planned, missing bool) {
			if d.Before(first) || d.After(last) {
				return
			}
			cid := id
			e := Event{Date: d.Format(time.DateOnly), Title: "Evidence due: " + ref + " " + title, Category: CategoryEvidence, Kind: "control_evidence",
				SpaceKey: spaceKey, ControlID: &cid, Planned: planned}
			if missing || !planned && d.Before(today) {
				e.Status = "overdue"
			}
			out = append(out, e)
		}
		if lastAt == nil {
			if status == "implemented" {
				add(today, false, true)
			}
			continue
		}
		due := addMonths(*lastAt, months)
		for i := 0; i < 400 && !due.After(last); i++ {
			add(due, i > 0, false)
			due = addMonths(*lastAt, months*(i+2))
		}
	}
	return out, rows.Err()
}

// addMonths adds n months to d and, like Postgres, clamps to the last day
// of the month (January 31 plus one month is February 28 or 29).
func addMonths(d time.Time, n int) time.Time {
	y, m, day := d.Date()
	firstOf := time.Date(y, m+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
	lastDay := firstOf.AddDate(0, 1, -1).Day()
	return time.Date(firstOf.Year(), firstOf.Month(), min(day, lastDay), 0, 0, 0, 0, time.UTC)
}

func nonNil(ids []string) []string {
	if ids == nil {
		return []string{}
	}
	return ids
}
