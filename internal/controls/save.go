package controls

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/db"
)

// Save runs a change to one control (write returns its id) in a
// transaction, then does what follows every change: test items that are
// already due are created at once, so a newly scheduled test shows up
// without waiting for the hourly run, and the control is read back with
// links the caller may not see left out. A failed test run does not fail
// the change; the hourly run creates the tests later.
func (c *Caller) Save(ctx context.Context, pool *pgxpool.Pool, today time.Time, write func(tx pgx.Tx) (string, error)) (Control, error) {
	var id string
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) (err error) {
		id, err = write(tx)
		return err
	}); err != nil {
		return Control{}, err
	}
	ctl, err := Get(ctx, pool, id)
	if err != nil {
		return Control{}, err
	}
	if ctl.TestsScheduled {
		if err := RunDueTests(ctx, pool, id, today); err != nil {
			slog.WarnContext(ctx, "control test run failed", "control", id, "error", err)
		}
	}
	return c.View(ctx, pool, id)
}

// View reads the control with id as the caller sees it: links to items and
// pages they may not see are left out.
func (c *Caller) View(ctx context.Context, pool *pgxpool.Pool, id string) (Control, error) {
	ctl, err := Get(ctx, pool, id)
	if err != nil {
		return Control{}, err
	}
	list := []Control{ctl}
	if err := c.VisibleLinks(ctx, pool, list); err != nil {
		return Control{}, err
	}
	return list[0], nil
}
