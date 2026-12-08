package controls

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/notify"
)

// EvidenceRemindDays is how many days before evidence is due the owner
// gets the first reminder.
const EvidenceRemindDays = 14

// Kinds of evidence reminders. Each is sent once per due date.
const (
	evidenceDueSoon = "due_soon"
	evidenceOverdue = "overdue"
	evidenceMissing = "missing"
)

// ControlLink is the web app path that opens a control in its catalog.
func ControlLink(spaceKey, controlID string) string {
	return "/spaces/" + spaceKey + "/controls?control=" + controlID
}

// RemindEvidence reminds control owners whose evidence is due within
// EvidenceRemindDays, overdue, or missing on an implemented control. The
// reminder is an in-app notification, emailed by the usual notification
// settings when email is set up. It returns how many reminders it sent.
func RemindEvidence(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, today time.Time) (int, error) {
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	ctx = audit.WithActor(ctx, audit.SystemActor)
	type due struct {
		id, spaceID, spaceKey, ref, title, owner, kind string
		date                                           time.Time
	}
	rows, err := pool.Query(ctx, `SELECT c.id, c.space_id, s.key, c.ref, c.title, c.owner_id,
			CASE WHEN c.last_evidence_at IS NULL THEN 'missing' WHEN `+EvidenceDueSQL+` < $1 THEN 'overdue' ELSE 'due_soon' END,
			coalesce(`+EvidenceDueSQL+`, c.created_at::date)
		FROM controls c JOIN spaces s ON s.id = c.space_id
		WHERE c.evidence_frequency_months IS NOT NULL AND c.owner_id IS NOT NULL AND c.status <> 'not_applicable'
			AND `+authz.ActiveSpace("s")+`
			AND (`+EvidenceDueSQL+` <= $1::date + $2::int OR (c.last_evidence_at IS NULL AND c.status = 'implemented'))
			AND NOT EXISTS (SELECT 1 FROM control_evidence_reminders r WHERE r.control_id = c.id
				AND r.kind = CASE WHEN c.last_evidence_at IS NULL THEN 'missing' WHEN `+EvidenceDueSQL+` < $1 THEN 'overdue' ELSE 'due_soon' END
				AND r.due = coalesce(`+EvidenceDueSQL+`, c.created_at::date))`, today, EvidenceRemindDays)
	if err != nil {
		return 0, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
		var d due
		return d, r.Scan(&d.id, &d.spaceID, &d.spaceKey, &d.ref, &d.title, &d.owner, &d.kind, &d.date)
	})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range list {
		sent := false
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `INSERT INTO control_evidence_reminders (control_id, kind, due) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
				d.id, d.kind, d.date)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			sent = true
			t := notify.Target{SpaceID: d.spaceID, Title: d.ref + " " + d.title, Link: ControlLink(d.spaceKey, d.id)}
			return notify.Send(ctx, tx, t, notify.KindReminder, "", evidenceMessage(d.kind, d.date, today), []string{d.owner})
		})
		if err != nil {
			log.WarnContext(ctx, "control evidence reminder failed", "control", d.id, "error", err)
		} else if sent {
			n++
		}
	}
	return n, nil
}

func evidenceMessage(kind string, due, today time.Time) string {
	const how = " Attach the evidence to the control or link an evidence item to start a new interval."
	switch kind {
	case evidenceMissing:
		return "reminds you: this control has no evidence yet." + how
	case evidenceOverdue:
		return fmt.Sprintf("reminds you: evidence for this control was due %s.", due.Format(time.DateOnly)) + how
	}
	days := int(due.Sub(today).Hours() / 24)
	when := fmt.Sprintf("in %d days", days)
	switch days {
	case 0:
		when = "today"
	case 1:
		when = "tomorrow"
	}
	return fmt.Sprintf("reminds you: evidence for this control is due %s (%s).", due.Format(time.DateOnly), when) + how
}
