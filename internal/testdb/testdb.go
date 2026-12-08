// Package testdb gives integration tests an isolated, migrated schema.
//
// Tests are skipped unless PROWIKI_TEST_DATABASE_URL is set.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/db"
)

// New returns a pool bound to a fresh schema with all migrations applied.
// The schema is dropped when the test ends.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("PROWIKI_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("PROWIKI_TEST_DATABASE_URL not set")
	}
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	schema := "test_" + hex.EncodeToString(b)
	ctx := context.Background()

	pool, err := db.Open(ctx, url, schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		pool.Close()
	})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := db.Migrate(ctx, pool, schema, log); err != nil {
		t.Fatal(err)
	}
	return pool
}

// Empty returns a pool bound to a fresh schema without migrations, and the
// schema's name. The schema is dropped when the test ends.
func Empty(t testing.TB) (*pgxpool.Pool, string) {
	t.Helper()
	url := os.Getenv("PROWIKI_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("PROWIKI_TEST_DATABASE_URL not set")
	}
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	schema := "test_" + hex.EncodeToString(b)
	ctx := context.Background()
	pool, err := db.Open(ctx, url, schema)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		pool.Close()
	})
	return pool, schema
}
