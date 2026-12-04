package audit_test

import (
	"context"
	"errors"
	"testing"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/testdb"
)

func TestRecordRequiresActor(t *testing.T) {
	err := audit.Record(context.Background(), nil, audit.Entry{Action: "a", ObjectType: "b", ObjectID: "c"})
	if !errors.Is(err, audit.ErrNoActor) {
		t.Fatalf("got %v", err)
	}
}

func TestRecordAndAppendOnly(t *testing.T) {
	pool := testdb.New(t)
	ctx := audit.WithActor(context.Background(), audit.SystemActor)

	err := audit.Record(ctx, pool, audit.Entry{
		Action:     "space.create",
		ObjectType: "space",
		ObjectID:   "PAY",
		After:      map[string]string{"name": "Payments"},
	})
	if err != nil {
		t.Fatal(err)
	}

	var action, name string
	err = pool.QueryRow(ctx, `SELECT action, after->>'name' FROM audit_log WHERE object_id = 'PAY'`).Scan(&action, &name)
	if err != nil {
		t.Fatal(err)
	}
	if action != "space.create" || name != "Payments" {
		t.Fatalf("got %q %q", action, name)
	}

	if _, err := pool.Exec(ctx, `UPDATE audit_log SET action = 'x'`); err == nil {
		t.Fatal("update should be rejected")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM audit_log`); err == nil {
		t.Fatal("delete should be rejected")
	}
}

func TestEnsurePartitionsIsIdempotent(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	for range 2 {
		if err := audit.EnsurePartitions(ctx, pool, 3); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	err := pool.QueryRow(ctx, `
		SELECT count(*) FROM pg_inherits i
		JOIN pg_class c ON c.oid = i.inhrelid
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE i.inhparent = 'audit_log'::regclass AND c.relname <> 'audit_log_default'`).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	if n != 4 {
		t.Fatalf("want 4 monthly partitions, got %d", n)
	}
}
