package backup

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/storage"
)

// RestoreOptions control RestoreDatabase.
type RestoreOptions struct {
	// Schema is the database schema ProWiki uses.
	Schema     string
	Passphrase string
	// Replace allows restoring over a database that has data. Everything
	// in it is replaced.
	Replace bool
	// FilesToDB keeps every restored attachment in the database, instead
	// of in the storage its row names.
	FilesToDB bool
	// Storage builds the attachment storage from the settings being
	// restored, read through q. Attachments whose storage cannot be built
	// are kept in the database.
	Storage  func(ctx context.Context, q identity.DB) (*storage.Files, error)
	Log      *slog.Logger
	Progress func(string)
}

// RestoreReport says where restored attachments went.
type RestoreReport struct {
	Manifest  Manifest
	Summary   Summary
	ToStorage int
	ToDB      int
	// Migrated is the migration the database is at afterwards.
	Migrated int64
}

// truncateAll empties every table of the current schema but goose's.
func truncateAll(ctx context.Context, pool *pgxpool.Pool) error {
	rows, err := pool.Query(ctx, `
		SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND c.relkind IN ('r', 'p') AND NOT c.relispartition AND c.relname <> 'goose_db_version'`)
	if err != nil {
		return err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(names) == 0 {
		return err
	}
	ids := make([]string, len(names))
	for i, n := range names {
		ids[i] = pgx.Identifier{n}.Sanitize()
	}
	_, err = pool.Exec(ctx, "TRUNCATE "+strings.Join(ids, ", ")+" RESTART IDENTITY CASCADE")
	return err
}

// RestoreDatabase restores an encrypted backup into the database. It
// first reads the whole backup to check the passphrase, every part and
// the version, so a wrong, damaged or too new backup changes nothing. Then
// it migrates the database to the backup's migration (rolling an emptied
// database back with --replace when it is newer), loads every table,
// stores the attachments and applies the newer migrations of this build.
// open is called twice, once per pass.
func RestoreDatabase(ctx context.Context, pool *pgxpool.Pool, open func() (io.ReadCloser, error), o RestoreOptions) (RestoreReport, error) {
	var rep RestoreReport
	log := o.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	current, err := db.Version(ctx, pool, o.Schema)
	if err != nil {
		return rep, err
	}
	if current > 0 && !o.Replace {
		var users int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&users); err != nil {
			return rep, err
		}
		if users > 0 {
			return rep, fmt.Errorf("the database already has data; restore into an empty database, or pass --replace to overwrite everything in it")
		}
	}
	if o.Progress != nil {
		o.Progress("checking the backup")
	}
	src, err := open()
	if err != nil {
		return rep, err
	}
	m, err := Check(src, o.Passphrase)
	src.Close()
	if err != nil {
		return rep, err
	}
	if m.Migration > db.Latest() {
		return rep, fmt.Errorf("the backup was taken at migration %d, but this ProWiki only knows migrations up to %d; restore with ProWiki %s or newer",
			m.Migration, db.Latest(), m.AppVersion)
	}
	if current > m.Migration && !o.Replace {
		return rep, fmt.Errorf("the database is at migration %d, newer than the backup's %d; restore into an empty database, or pass --replace", current, m.Migration)
	}

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return rep, err
	}
	defer conn.Release()

	var files *storage.Files
	// Files put back in their storage are removed again if the restore
	// fails, since no row will point at them.
	type placed struct {
		st attachments.Store
		id string
	}
	var put []placed
	var filesErr error
	built := false
	hooks := RestoreHooks{
		Progress: o.Progress,
		Prepare: func(ctx context.Context, m Manifest) error {
			if current > m.Migration {
				// --replace over a newer database: empty it and roll it back
				// to the backup's migration.
				if o.Progress != nil {
					o.Progress(fmt.Sprintf("rolling the emptied database back to %d", m.Migration))
				}
				if err := truncateAll(ctx, pool); err != nil {
					return err
				}
				return db.MigrateDownTo(ctx, pool, o.Schema, m.Migration, log)
			}
			if o.Progress != nil {
				o.Progress(fmt.Sprintf("migrating the database to %d", m.Migration))
			}
			return db.MigrateTo(ctx, pool, o.Schema, m.Migration, log)
		},
		File: func(ctx context.Context, tx pgx.Tx, backend, id string, data []byte) error {
			if !o.FilesToDB && o.Storage != nil {
				if !built {
					built = true
					files, filesErr = o.Storage(ctx, tx)
					if filesErr != nil {
						log.Warn("attachment storage from the restored settings cannot be used; keeping files in the database", "error", filesErr)
					}
				}
				if files != nil {
					st, err := files.Store(backend)
					if err == nil {
						if err = st.Put(ctx, attachments.ObjectKey(id), "application/octet-stream", data); err == nil {
							put = append(put, placed{st, id})
							rep.ToStorage++
							return nil
						}
					}
					log.Warn("could not put the attachment back in its storage; keeping it in the database", "id", id, "storage", backend, "error", err)
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE attachments SET storage = 'db', data = $2 WHERE id::text = $1`, id, data); err != nil {
				return err
			}
			rep.ToDB++
			return nil
		},
	}
	src, err = open()
	if err != nil {
		return rep, err
	}
	rep.Manifest, rep.Summary, err = Read(ctx, conn.Conn(), src, o.Passphrase, hooks)
	src.Close()
	if err != nil {
		for _, p := range put {
			_ = p.st.Delete(context.WithoutCancel(ctx), attachments.ObjectKey(p.id))
		}
		return rep, err
	}
	conn.Release()
	if o.Progress != nil {
		o.Progress("applying newer migrations")
	}
	if err := db.Migrate(ctx, pool, o.Schema, log); err != nil {
		return rep, fmt.Errorf("the data is restored, but newer migrations failed: %w", err)
	}
	if rep.Migrated, err = db.Version(ctx, pool, o.Schema); err != nil {
		return rep, err
	}
	actx := audit.WithActor(ctx, audit.SystemActor)
	if err := audit.Record(actx, pool, audit.Entry{Action: "backup.restore", ObjectType: "backup", ObjectID: "restore",
		After: map[string]any{"createdAt": rep.Manifest.CreatedAt, "appVersion": rep.Manifest.AppVersion, "migration": rep.Manifest.Migration,
			"rows": rep.Summary.Rows, "files": rep.Summary.Files, "filesToDb": rep.ToDB}}); err != nil {
		log.Warn("could not audit the restore", "error", err)
	}
	return rep, nil
}
