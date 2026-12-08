// Package schedule runs periodic background work: one named task per kind
// of work, each on its own interval. Shared tasks are claimed in the
// scheduled_tasks table, so with several replicas each runs once per
// interval, and every run is recorded for the system status view. Tasks
// that keep a replica's own state up to date, such as reloading settings,
// are Local and run on every replica.
package schedule

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/identity"
)

// Task is one kind of periodic work.
type Task struct {
	// Name identifies the task in the log and the status view, such as
	// "recurrences".
	Name string
	// Every is how often the task runs. The first run is right after start.
	Every time.Duration
	// Local tasks run on every replica and are not claimed.
	Local bool
	// Run does the work. It should return only unexpected errors; it is
	// cancelled when it runs longer than the task's lease.
	Run func(ctx context.Context) error
}

// lease is how long a claimed run may take before another replica may
// start the task again.
func (t Task) lease() time.Duration {
	return max(2*t.Every, 15*time.Minute)
}

// Scheduler runs tasks until its context ends.
type Scheduler struct {
	Pool *pgxpool.Pool
	Log  *slog.Logger

	mu    sync.Mutex
	tasks []Task
}

// Add registers t. Call it before Run.
func (s *Scheduler) Add(t Task) {
	if t.Name == "" || t.Every <= 0 || t.Run == nil {
		panic("schedule: a task needs a name, an interval and a function")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks = append(s.tasks, t)
}

// Every registers a shared task.
func (s *Scheduler) Every(name string, every time.Duration, run func(context.Context) error) {
	s.Add(Task{Name: name, Every: every, Run: run})
}

// Tasks returns the registered tasks.
func (s *Scheduler) Tasks() []Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Task(nil), s.tasks...)
}

// Run starts every task and blocks until ctx ends and the running tasks
// have returned.
func (s *Scheduler) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, t := range s.Tasks() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tick := time.NewTicker(t.Every)
			defer tick.Stop()
			for {
				if _, err := s.RunOnce(ctx, t); err != nil && ctx.Err() == nil {
					s.log().Warn("scheduled task failed", "task", t.Name, "error", err)
				}
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
				}
			}
		}()
	}
	wg.Wait()
}

// RunOnce runs t now if it is due and no other replica is running it, and
// records the run. It reports whether t ran, and t's error.
func (s *Scheduler) RunOnce(ctx context.Context, t Task) (bool, error) {
	if !t.Local {
		ok, err := claim(ctx, s.Pool, t)
		if err != nil || !ok {
			return false, err
		}
	} else if err := start(ctx, s.Pool, t.Name); err != nil {
		return false, err
	}
	runCtx, cancel := context.WithTimeout(ctx, t.lease())
	err := safeRun(runCtx, t)
	cancel()
	if ctx.Err() != nil {
		// Shutting down: give the claim back so another replica can run it.
		_, _ = s.Pool.Exec(context.WithoutCancel(ctx), `UPDATE scheduled_tasks SET lease_until = NULL WHERE name = $1`, t.Name)
		return true, err
	}
	if ferr := finish(ctx, s.Pool, t.Name, err); ferr != nil {
		s.log().Warn("could not record a scheduled task run", "task", t.Name, "error", ferr)
	}
	return true, err
}

func safeRun(ctx context.Context, t Task) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return t.Run(ctx)
}

// slack lets a run start a little early, so ticks that drift slightly do
// not skip a whole interval.
func slack(every time.Duration) time.Duration {
	return min(every/10, 30*time.Second)
}

func claim(ctx context.Context, db *pgxpool.Pool, t Task) (bool, error) {
	if _, err := db.Exec(ctx, `INSERT INTO scheduled_tasks (name) VALUES ($1) ON CONFLICT (name) DO NOTHING`, t.Name); err != nil {
		return false, err
	}
	var ok bool
	err := db.QueryRow(ctx, `
		UPDATE scheduled_tasks SET started_at = now(), lease_until = now() + make_interval(secs => $3)
		WHERE name = $1 AND (lease_until IS NULL OR lease_until < now())
			AND (started_at IS NULL OR started_at <= now() - make_interval(secs => $2))
		RETURNING true`, t.Name, (t.Every - slack(t.Every)).Seconds(), t.lease().Seconds()).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return ok, err
}

func start(ctx context.Context, db *pgxpool.Pool, name string) error {
	_, err := db.Exec(ctx, `
		INSERT INTO scheduled_tasks (name, started_at) VALUES ($1, now())
		ON CONFLICT (name) DO UPDATE SET started_at = now()`, name)
	return err
}

func finish(ctx context.Context, db *pgxpool.Pool, name string, runErr error) error {
	msg := ""
	if runErr != nil {
		msg = runErr.Error()
		if len(msg) > 1000 {
			msg = msg[:1000]
		}
	}
	_, err := db.Exec(ctx, `
		UPDATE scheduled_tasks SET finished_at = now(), lease_until = NULL, last_error = $2,
			runs = runs + 1, failures = failures + CASE WHEN $2 = '' THEN 0 ELSE 1 END
		WHERE name = $1`, name, msg)
	return err
}

func (s *Scheduler) log() *slog.Logger {
	if s.Log == nil {
		return slog.Default()
	}
	return s.Log
}

// Status is what the status view shows about a task.
type Status struct {
	Name       string     `json:"name"`
	Every      string     `json:"every"`
	Local      bool       `json:"local"`
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Running    bool       `json:"running"`
	LastError  string     `json:"lastError,omitempty"`
	Runs       int64      `json:"runs"`
	Failures   int64      `json:"failures"`
}

// Statuses lists the registered tasks with their latest runs, in the order
// they were added.
func (s *Scheduler) Statuses(ctx context.Context, db identity.DB) ([]Status, error) {
	rows, err := db.Query(ctx, `SELECT name, started_at, finished_at, coalesce(lease_until > now(), false), last_error, runs, failures FROM scheduled_tasks`)
	if err != nil {
		return nil, err
	}
	seen := map[string]Status{}
	for rows.Next() {
		var st Status
		if err := rows.Scan(&st.Name, &st.StartedAt, &st.FinishedAt, &st.Running, &st.LastError, &st.Runs, &st.Failures); err != nil {
			rows.Close()
			return nil, err
		}
		seen[st.Name] = st
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	tasks := s.Tasks()
	out := make([]Status, 0, len(tasks))
	for _, t := range tasks {
		st := seen[t.Name]
		st.Name, st.Every, st.Local = t.Name, t.Every.String(), t.Local
		out = append(out, st)
	}
	return out, nil
}
