package backup

import (
	"context"
	"fmt"
	"io"
	"log/slog"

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

// RestoreDatabase restores an encrypted backup read from r into the
// database: it migrates an empty database to the backup's migration,
// loads every table, stores the attachments and then applies the newer
// migrations of this build.
func RestoreDatabase(ctx context.Context, pool *pgxpool.Pool, r io.Reader, o RestoreOptions) (RestoreReport, error) {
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
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return rep, err
	}
	defer conn.Release()

	var files *storage.Files
	var filesErr error
	built := false
	hooks := RestoreHooks{
		Progress: o.Progress,
		Prepare: func(ctx context.Context, m Manifest) error {
			if m.Migration > db.Latest() {
				return fmt.Errorf("the backup was taken at migration %d, but this ProWiki only knows migrations up to %d; restore with ProWiki %s or newer",
					m.Migration, db.Latest(), m.AppVersion)
			}
			if current > m.Migration {
				return fmt.Errorf("the database is at migration %d, newer than the backup's %d; restore into an empty database", current, m.Migration)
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
	rep.Manifest, rep.Summary, err = Read(ctx, conn.Conn(), r, o.Passphrase, hooks)
	if err != nil {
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
