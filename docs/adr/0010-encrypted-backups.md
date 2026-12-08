# 0010: Encrypted backups to the attachment storages

Status: accepted (2026-12-08)

## Context
Many installs run on managed Postgres with its own point-in-time recovery, but
that does not cover attachments kept in a folder, S3 or SharePoint, is tied to
one provider, and is not under the organisation's own key. Superadmins want
ProWiki to back itself up on a schedule, encrypted, to storage they control,
using the same storage choices as attachments. The container is a distroless
image with only the ProWiki binary, so `pg_dump` is not available.

## Decision
- ProWiki makes its own logical backup in Go: every table of its schema with
  `COPY ... TO STDOUT` in one repeatable-read, read-only transaction, plus
  sequence values and the content of attachments kept outside Postgres. Tables
  are listed parents first (foreign keys) and generated columns are left out.
- The archive is tar, gzip-compressed and encrypted with age using a scrypt
  passphrase recipient (`filippo.io/age`). age is a small, reviewed format with
  authenticated chunks, so truncation and tampering are detected, and the age
  tool can decrypt a backup without ProWiki.
- The encrypted stream is uploaded in 32 MB parts through the existing
  `attachments.Store` backends (server folder, S3, SharePoint) under
  `backups/<name>/`, followed by an `index.json` with part checksums. No new
  storage client and bounded memory.
- The passphrase is a sealed system setting (like other secrets), entered or
  generated in the browser, never returned, at least 16 characters. The UI asks
  the superadmin to confirm it is saved elsewhere.
- Runs are rows in `backup_runs`; one runs at a time (advisory lock), stale
  runs fail after ten minutes without progress, and retention deletes only the
  files of successful backups beyond the number to keep.
- Failures notify superadmins (notification kind `backup`) and go to the
  security log with start, success and restore.
- `prowiki backup restore` migrates an empty database to the backup's
  migration, truncates and loads all tables in one transaction (with
  `session_replication_role = replica` when the role may set it), restores
  sequences, puts attachments back (or into Postgres when their storage cannot
  be reached) and then runs newer migrations.

## Consequences
- Backups work on any Postgres, including Supabase, with no extra tools.
- Restore needs the passphrase and the old `PROWIKI_SECRET_KEY`; both must be
  kept outside ProWiki. Losing the passphrase makes the backups useless.
- A restore must use a ProWiki at least as new as the backup.
- Backups can share a bucket with attachments; the docs recommend a separate
  bucket or library with versioning for protection against losing the
  storage itself.
- Very large installs may prefer provider snapshots; both can be used.

## Addendum 2026-12-08: restoring over an existing database

The decision above restores only into an empty database. `prowiki backup
restore --replace` (PR #88) also restores over a database that has data:

- Without `--replace` a database with users is refused, as before.
- With it, the whole backup is first read and checked (`backup.Check`:
  passphrase, every part, checksums), so a bad backup changes nothing.
- A database on the backup's migration or an older one is migrated up to
  the backup's migration and then loaded in one transaction, as above.
- A database on a newer migration is emptied (`TRUNCATE` of every table)
  and migrated down to the backup's migration (`db.MigrateDownTo`) before
  the load, because the load must match the backup's schema. Down
  migrations cannot run inside the load transaction, so this step is not
  undone if the load then fails: the database is left empty on the
  backup's migration, and the restore is run again. The check before it
  makes that unlikely, and an operator replacing a database has the backup
  at hand.
- Down migrations must therefore stay correct; each migration's `Down`
  section is part of the restore path, not only of development.
