// Package jobs is a small Postgres-backed job queue that runs inside the
// binary (ADR 0002). Jobs are claimed with FOR UPDATE SKIP LOCKED, so several
// ProWiki instances can share one database.
//
// Enqueue in the same transaction as the change that causes the job, so the
// job exists exactly when the change commits.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/identity"
)

// Job is a claimed job.
type Job struct {
	ID       int64
	Kind     string
	Payload  json.RawMessage
	Attempts int
}

// Handler runs a job. Returning an error retries it with backoff until its
// attempts run out.
type Handler func(ctx context.Context, job Job) error

// Enqueue adds a job to run as soon as possible.
func Enqueue(ctx context.Context, db identity.DB, kind string, payload any) error {
	return EnqueueAt(ctx, db, kind, payload, time.Time{})
}

// EnqueueAt adds a job to run at or after at (zero means now).
func EnqueueAt(ctx context.Context, db identity.DB, kind string, payload any, at time.Time) error {
	return EnqueueWith(ctx, db, kind, payload, Options{RunAt: at})
}

// Options tune a job. Zero values mean the defaults.
type Options struct {
	RunAt       time.Time
	MaxAttempts int
}

// EnqueueWith adds a job with options.
func EnqueueWith(ctx context.Context, db identity.DB, kind string, payload any, o Options) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var runAt *time.Time
	if !o.RunAt.IsZero() {
		runAt = &o.RunAt
	}
	var maxAttempts *int
	if o.MaxAttempts > 0 {
		maxAttempts = &o.MaxAttempts
	}
	_, err = db.Exec(ctx, `INSERT INTO jobs (kind, payload, run_at, max_attempts) VALUES ($1, $2, coalesce($3, now()), coalesce($4, 5))`,
		kind, b, runAt, maxAttempts)
	if err != nil {
		return fmt.Errorf("enqueue %s: %w", kind, err)
	}
	return nil
}

// Worker claims and runs jobs.
type Worker struct {
	pool     *pgxpool.Pool
	log      *slog.Logger
	handlers map[string]Handler
	// Lock is how long a claimed job is reserved; a crashed worker's job
	// becomes available again after it.
	Lock time.Duration
	// Poll is how long to wait when the queue is empty.
	Poll time.Duration
}

// NewWorker returns a worker with no handlers.
func NewWorker(pool *pgxpool.Pool, log *slog.Logger) *Worker {
	return &Worker{pool: pool, log: log, handlers: map[string]Handler{}, Lock: 5 * time.Minute, Poll: time.Second}
}

// Handle registers the handler for a job kind.
func (w *Worker) Handle(kind string, h Handler) { w.handlers[kind] = h }

// ErrNoJob is returned by Work when no job is ready.
var ErrNoJob = errors.New("no job ready")

// Work claims and runs one ready job. It returns ErrNoJob if there is none.
// A failing handler does not make Work return an error; the job is retried.
func (w *Worker) Work(ctx context.Context) error {
	var j Job
	err := w.pool.QueryRow(ctx, `
		UPDATE jobs SET attempts = attempts + 1, locked_until = now() + make_interval(secs => $1)
		WHERE id = (
			SELECT id FROM jobs
			WHERE done_at IS NULL AND failed_at IS NULL AND run_at <= now()
				AND (locked_until IS NULL OR locked_until < now())
			ORDER BY run_at, id
			FOR UPDATE SKIP LOCKED
			LIMIT 1)
		RETURNING id, kind, payload, attempts`, w.Lock.Seconds()).Scan(&j.ID, &j.Kind, &j.Payload, &j.Attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoJob
	}
	if err != nil {
		return err
	}
	runErr := w.run(ctx, j)
	if runErr == nil {
		_, err = w.pool.Exec(ctx, `UPDATE jobs SET done_at = now(), locked_until = NULL, last_error = NULL WHERE id = $1`, j.ID)
		return err
	}
	w.log.WarnContext(ctx, "job failed", "job_id", j.ID, "kind", j.Kind, "attempt", j.Attempts, "error", runErr)
	backoff := time.Duration(1<<min(j.Attempts, 10)) * 5 * time.Second
	_, err = w.pool.Exec(ctx, `UPDATE jobs SET locked_until = NULL, last_error = $2,
			run_at = now() + make_interval(secs => $3),
			failed_at = CASE WHEN attempts >= max_attempts THEN now() END
		WHERE id = $1`, j.ID, runErr.Error(), backoff.Seconds())
	return err
}

func (w *Worker) run(ctx context.Context, j Job) (err error) {
	h, ok := w.handlers[j.Kind]
	if !ok {
		return fmt.Errorf("no handler for job kind %q", j.Kind)
	}
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return h(ctx, j)
}

// Drain runs ready jobs until none is left. Tests use it.
func (w *Worker) Drain(ctx context.Context) error {
	for {
		err := w.Work(ctx)
		if errors.Is(err, ErrNoJob) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// Run works with n concurrent loops until ctx is done.
func (w *Worker) Run(ctx context.Context, n int) {
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				err := w.Work(ctx)
				if err == nil {
					continue
				}
				if !errors.Is(err, ErrNoJob) && ctx.Err() == nil {
					w.log.Error("job queue", "error", err)
				}
				select {
				case <-ctx.Done():
				case <-time.After(w.Poll):
				}
			}
		}()
	}
	wg.Wait()
}

// Cleanup deletes finished jobs older than keep.
func Cleanup(ctx context.Context, db identity.DB, keep time.Duration) error {
	_, err := db.Exec(ctx, `DELETE FROM jobs WHERE done_at < now() - make_interval(secs => $1) OR failed_at < now() - make_interval(secs => $1 * 4)`, keep.Seconds())
	return err
}
