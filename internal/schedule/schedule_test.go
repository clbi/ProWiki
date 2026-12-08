package schedule_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/schedule"
	"github.com/clbi/prowiki/internal/testdb"
)

func TestSharedTaskRunsOncePerInterval(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	runs := 0
	task := schedule.Task{Name: "count", Every: time.Hour, Run: func(context.Context) error { runs++; return nil }}
	a := &schedule.Scheduler{Pool: pool}
	b := &schedule.Scheduler{Pool: pool} // a second replica
	a.Add(task)
	b.Add(task)

	if ran, err := a.RunOnce(ctx, task); !ran || err != nil {
		t.Fatalf("first run: %v %v", ran, err)
	}
	if ran, err := b.RunOnce(ctx, task); ran || err != nil {
		t.Fatalf("second replica ran a task that is not due: %v %v", ran, err)
	}
	if runs != 1 {
		t.Fatalf("runs: %d", runs)
	}

	// Once the interval has passed, either replica may run it again.
	if _, err := pool.Exec(ctx, `UPDATE scheduled_tasks SET started_at = now() - interval '2 hours'`); err != nil {
		t.Fatal(err)
	}
	if ran, err := b.RunOnce(ctx, task); !ran || err != nil {
		t.Fatalf("due run: %v %v", ran, err)
	}

	st, err := a.Statuses(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if len(st) != 1 || st[0].Runs != 2 || st[0].Running || st[0].FinishedAt == nil || st[0].Every != "1h0m0s" {
		t.Fatalf("status: %+v", st)
	}
}

func TestRunningTaskIsNotStartedTwice(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	other := &schedule.Scheduler{Pool: pool}
	inner := schedule.Task{Name: "slow", Every: time.Second, Run: func(context.Context) error { return nil }}
	started := false
	outer := schedule.Task{Name: "slow", Every: time.Second, Run: func(ctx context.Context) error {
		// While this run holds the lease, no replica may start the task.
		time.Sleep(1100 * time.Millisecond)
		ran, err := other.RunOnce(ctx, inner)
		started = ran
		return err
	}}
	s := &schedule.Scheduler{Pool: pool}
	if _, err := s.RunOnce(ctx, outer); err != nil {
		t.Fatal(err)
	}
	if started {
		t.Fatal("a running task was started again")
	}
}

func TestFailuresAndPanicsAreRecorded(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	s := &schedule.Scheduler{Pool: pool}
	boom := schedule.Task{Name: "boom", Every: time.Hour, Run: func(context.Context) error { return errors.New("mailbox unreachable") }}
	panics := schedule.Task{Name: "panics", Every: time.Hour, Run: func(context.Context) error { panic("nil map") }}
	local := schedule.Task{Name: "local", Every: time.Hour, Local: true, Run: func(context.Context) error { return nil }}
	for _, task := range []schedule.Task{boom, panics, local} {
		s.Add(task)
	}
	if _, err := s.RunOnce(ctx, boom); err == nil {
		t.Fatal("error not returned")
	}
	if _, err := s.RunOnce(ctx, panics); err == nil {
		t.Fatal("panic not turned into an error")
	}
	// Local tasks run on every replica, also when not due.
	for range 2 {
		if ran, err := s.RunOnce(ctx, local); !ran || err != nil {
			t.Fatalf("local: %v %v", ran, err)
		}
	}
	st, err := s.Statuses(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if st[0].LastError != "mailbox unreachable" || st[0].Failures != 1 || st[1].LastError != "panic: nil map" || st[2].Runs != 2 || !st[2].Local {
		t.Fatalf("status: %+v", st)
	}
}

func TestRunStopsWithContext(t *testing.T) {
	pool := testdb.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	ran := make(chan struct{}, 1)
	s := &schedule.Scheduler{Pool: pool}
	s.Every("tick", time.Hour, func(context.Context) error {
		select {
		case ran <- struct{}{}:
		default:
		}
		return nil
	})
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("task did not run at start")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return")
	}
}
