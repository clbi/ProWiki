# 0002: PostgreSQL as the only dependency, Supabase compatible

Status: accepted (2026-12-04)

## Context
ProWiki must run on managed Postgres such as Supabase, as well as on
self-hosted Postgres or RDS. Extra infrastructure (Redis, brokers, search
servers) makes small installs harder.

## Decision
- PostgreSQL 15+ is the only required dependency.
- Use plain Postgres features only, plus extensions available on Supabase and
  RDS (`pg_trgm`, `pgcrypto`). No dependency on Supabase Auth, Storage or
  PostgREST; ProWiki owns its schema in a dedicated `prowiki` schema.
- Driver `pgx`; queries generated with `sqlc`; migrations with `goose`,
  embedded in the binary and applied at startup (can be disabled).
- Background jobs in a small Postgres-backed queue of our own (`internal/jobs`,
  table `jobs`), using `SELECT ... FOR UPDATE SKIP LOCKED` with retries and
  exponential backoff. It runs in the binary and works through a direct or
  session pooler connection. (Amended 2026-12-04: originally River; our own
  queue avoids a second schema and a large dependency for a few job kinds.)
- Periodic work (recurring items, reminders, mail and issue polling, backups,
  housekeeping) runs through one scheduler (`internal/schedule`, table
  `scheduled_tasks`): replicas claim each run there, so a task runs once per
  interval across replicas, and superadmins see each task's last run.
  (Amended 2026-12-08: before, each task had its own goroutine and locking.)
- Full-text search with `tsvector` columns and GIN indexes.
- Attachments in Postgres (`bytea`) by default; S3-compatible storage as an
  option. (Amended 2026-12-08: also a server folder or SharePoint, see
  ADR 0009.)
- Custom fields stored as JSONB with GIN indexes.

## Consequences
- Backup is a Postgres backup.
- Supabase transaction pooler (port 6543) does not support all features the
  job queue needs; docs must say to use the direct or session connection.
- Search quality is good enough for v1; a dedicated engine can come later if
  needed.
