package jobs_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/clbi/prowiki/internal/jobs"
	"github.com/clbi/prowiki/internal/testdb"
)

func TestWorker(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	w := jobs.NewWorker(pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var got []string
	w.Handle("ok", func(_ context.Context, j jobs.Job) error {
		got = append(got, string(j.Payload))
		return nil
	})
	w.Handle("bad", func(context.Context, jobs.Job) error { return errors.New("boom") })
	w.Handle("panic", func(context.Context, jobs.Job) error { panic("oops") })

	for _, k := range []string{"ok", "bad", "panic", "unknown"} {
		if err := jobs.Enqueue(ctx, pool, k, map[string]string{"k": k}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != `{"k": "ok"}` {
		t.Fatalf("handled: %v", got)
	}
	// Failed jobs wait for a retry with backoff, then fail for good.
	var waiting int
	pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE done_at IS NULL AND failed_at IS NULL AND run_at > now() AND last_error <> ''`).Scan(&waiting)
	if waiting != 3 {
		t.Fatalf("waiting retries: %d", waiting)
	}
	if _, err := pool.Exec(ctx, `UPDATE jobs SET run_at = now(), max_attempts = 2 WHERE done_at IS NULL`); err != nil {
		t.Fatal(err)
	}
	if err := w.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	var failed int
	pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE failed_at IS NOT NULL`).Scan(&failed)
	if failed != 3 {
		t.Fatalf("failed jobs: %d", failed)
	}
	if err := w.Work(ctx); !errors.Is(err, jobs.ErrNoJob) {
		t.Fatalf("empty queue: %v", err)
	}
}
