// Package db opens the PostgreSQL pool and applies migrations.
package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// migrationLockID is the advisory lock key held while migrating.
const migrationLockID int64 = 0x70726f77696b69 // "prowiki"

//go:embed migrations/*.sql
var migrations embed.FS

// Open connects to PostgreSQL. All connections use the given schema as
// search_path, so queries and migrations never need to name it.
func Open(ctx context.Context, url, schema string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.ConnConfig.RuntimeParams["application_name"] = "prowiki"
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return pool, nil
}

// Migrate creates the schema if needed and applies all pending migrations.
func Migrate(ctx context.Context, pool *pgxpool.Pool, schema string, log *slog.Logger) error {
	return MigrateTo(ctx, pool, schema, 0, log)
}

// Latest is the newest migration this build has.
func Latest() int64 {
	entries, _ := migrations.ReadDir("migrations")
	var max int64
	for _, e := range entries {
		num, _, _ := strings.Cut(e.Name(), "_")
		if n, err := strconv.ParseInt(num, 10, 64); err == nil && n > max {
			max = n
		}
	}
	return max
}

// Version is the migration the database is at, 0 for an empty one.
func Version(ctx context.Context, pool *pgxpool.Pool, schema string) (int64, error) {
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, pgx.Identifier{schema, "goose_db_version"}.Sanitize()).Scan(&exists); err != nil {
		return 0, err
	}
	if !exists {
		return 0, nil
	}
	var v int64
	err := pool.QueryRow(ctx, `SELECT coalesce(max(version_id), 0) FROM `+pgx.Identifier{schema, "goose_db_version"}.Sanitize()+` WHERE is_applied`).Scan(&v)
	return v, err
}

// MigrateTo creates the schema if needed and applies pending migrations up
// to version, or all of them when version is 0.
func MigrateTo(ctx context.Context, pool *pgxpool.Pool, schema string, version int64, log *slog.Logger) error {
	return withGoose(ctx, pool, schema, log, func(sqlDB *sql.DB) error {
		if version > 0 {
			return goose.UpToContext(ctx, sqlDB, "migrations", version)
		}
		return goose.UpContext(ctx, sqlDB, "migrations")
	})
}

// MigrateDownTo rolls the schema back to version with the migrations'
// down steps. Data the rolled-back migrations held is lost; restore uses
// it on emptied tables only.
func MigrateDownTo(ctx context.Context, pool *pgxpool.Pool, schema string, version int64, log *slog.Logger) error {
	return withGoose(ctx, pool, schema, log, func(sqlDB *sql.DB) error {
		return goose.DownToContext(ctx, sqlDB, "migrations", version)
	})
}

// withGoose runs fn with goose set up for schema, holding the migration
// lock so only one replica migrates at a time.
func withGoose(ctx context.Context, pool *pgxpool.Pool, schema string, log *slog.Logger, fn func(*sql.DB) error) error {
	if _, err := pool.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS "+pgx.Identifier{schema}.Sanitize()); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire connection: %w", err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockID); err != nil {
		return fmt.Errorf("take migration lock: %w", err)
	}
	defer func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", migrationLockID)
	}()

	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()

	goose.SetBaseFS(migrations)
	goose.SetLogger(gooseLogger{log})
	goose.SetTableName(schema + ".goose_db_version")
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	if err := fn(sqlDB); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}

// WithTx runs fn in a transaction. The transaction is committed when fn
// returns nil and rolled back otherwise.
func WithTx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) (err error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() {
		if err != nil {
			if rbErr := tx.Rollback(ctx); rbErr != nil && !errors.Is(rbErr, pgx.ErrTxClosed) {
				err = errors.Join(err, rbErr)
			}
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type gooseLogger struct{ log *slog.Logger }

func (l gooseLogger) Fatalf(format string, v ...any) { l.log.Error(fmt.Sprintf(format, v...)) }
func (l gooseLogger) Printf(format string, v ...any) { l.log.Info(fmt.Sprintf(format, v...)) }
