package recurrences

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
)

// ControlTestType is the item type used for control tests when a space has it.
const ControlTestType = "control-test"

// SyncControlTests keeps a control's test recurrence in step with its test
// frequency (G-09). With enabled and a frequency, test items are created
// every N months from the last test; otherwise the recurrence is paused so
// its history stays.
func SyncControlTests(ctx context.Context, tx pgx.Tx, controlID string, enabled bool, userID string, today time.Time) error {
	var spaceID, ref, title string
	var ownerID *string
	var freq *int
	var lastTested *time.Time
	if err := tx.QueryRow(ctx, `SELECT space_id, ref, title, owner_id, test_frequency_months, last_tested_at FROM controls WHERE id = $1`, controlID).
		Scan(&spaceID, &ref, &title, &ownerID, &freq, &lastTested); err != nil {
		return err
	}
	var existingID, existingRule string
	err := tx.QueryRow(ctx, `SELECT id, rrule FROM recurrences WHERE control_id = $1`, controlID).Scan(&existingID, &existingRule)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if !enabled || freq == nil {
		if existingID != "" {
			_, err := tx.Exec(ctx, `UPDATE recurrences SET active = false, updated_at = now() WHERE id = $1`, existingID)
			return err
		}
		return nil
	}
	typeKey := "task"
	var hasType bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM item_types WHERE space_id = $1 AND key = $2)`, spaceID, ControlTestType).Scan(&hasType); err != nil {
		return err
	}
	if hasType {
		typeKey = ControlTestType
	}
	tid, err := typeID(ctx, tx, spaceID, typeKey)
	if err != nil {
		return fmt.Errorf("control tests need a %q or %q item type in the space: %w", ControlTestType, "task", err)
	}
	rule := Rule{Freq: "MONTHLY", Interval: *freq}.String()
	start := day(today)
	if lastTested != nil {
		start = day(*lastTested).AddDate(0, *freq, 0)
	}
	todayS := day(today).Format(time.DateOnly)
	itemTitle := "Test " + ref + " " + title + " ({{date}})"
	desc := "Test the control " + ref + " " + title + ". Record the result and attach the evidence. Moving this item to done updates the control's last tested date."
	if existingID == "" {
		if _, err := tx.Exec(ctx, `INSERT INTO recurrences (space_id, title, description, type_id, category, rrule, start_date, lead_days,
				owner_id, active, control_id, generated_until, created_by)
			VALUES ($1, $2, $3, $4, 'Control tests', $5, $6, 14, $7, true, $8, $9::date - 1, $10)`,
			spaceID, itemTitle, desc, tid, rule, start, ownerID, controlID, todayS, userID); err != nil {
			return err
		}
		return nil
	}
	_, err = tx.Exec(ctx, `UPDATE recurrences SET title = $2, description = $3, type_id = $4, owner_id = $5, active = true, updated_at = now(),
			start_date = CASE WHEN rrule <> $6 OR NOT active THEN $7 ELSE start_date END,
			generated_until = CASE WHEN rrule <> $6 OR NOT active THEN greatest(generated_until, $8::date - 1) ELSE generated_until END,
			rrule = $6
		WHERE id = $1`, existingID, itemTitle, desc, tid, ownerID, rule, start, todayS)
	return err
}

func init() {
	items.OnChange(func(ctx context.Context, tx identity.DB, c items.ItemChange) error {
		if c.Kind != items.ChangeTransitioned {
			return nil
		}
		return OnItemDone(ctx, tx, c.Item)
	})
}

// testResults maps a control test's result field to the control's effectiveness.
var testResults = map[string]string{"Pass": "effective", "Pass with remarks": "partially_effective", "Fail": "ineffective"}

// OnItemDone records a finished control test on its control: the last
// tested date and, from the item's result field, the effectiveness.
func OnItemDone(ctx context.Context, tx identity.DB, it items.Item) error {
	if it.StatusCategory != items.CategoryDone {
		return nil
	}
	var controlID, spaceID string
	err := tx.QueryRow(ctx, `SELECT r.control_id, r.space_id FROM recurrence_occurrences o JOIN recurrences r ON r.id = o.recurrence_id
		WHERE o.item_id = $1 AND r.control_id IS NOT NULL`, it.ID).Scan(&controlID, &spaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	tested := time.Now()
	if it.ResolvedAt != nil {
		tested = *it.ResolvedAt
	}
	effectiveness := ""
	if v, ok := it.Fields["result"].(string); ok {
		effectiveness = testResults[v]
	}
	if _, err := tx.Exec(ctx, `UPDATE controls SET last_tested_at = greatest(coalesce(last_tested_at, $2::date), $2::date),
			effectiveness = CASE WHEN $3 = '' THEN effectiveness ELSE $3 END, updated_at = now() WHERE id = $1`,
		controlID, tested.Format(time.DateOnly), effectiveness); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Entry{Action: "control.tested", ObjectType: "control", ObjectID: controlID, SpaceID: &spaceID,
		After: map[string]any{"item": it.Key, "testedAt": tested.Format(time.DateOnly), "effectiveness": effectiveness}})
}
