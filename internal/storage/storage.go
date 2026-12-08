// Package storage connects the attachment backends to the system settings:
// it builds the attachment service for the backend superadmins chose, checks
// a backend's settings, and moves existing files between backends in the
// background.
package storage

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

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/jobs"
	"github.com/clbi/prowiki/internal/sysconfig"
)

// Files builds the attachment service from the system settings in effect,
// reusing backend clients while their settings stay the same.
type Files struct {
	Sys *sysconfig.Store
	Log *slog.Logger
	// GraphURL and LoginURL point SharePoint at a fake Graph in tests.
	GraphURL, LoginURL string

	mu      sync.Mutex
	s3      *attachments.S3
	s3Cfg   attachments.S3Config
	local   *attachments.Local
	dir     string
	sp      *attachments.SharePoint
	spCfg   attachments.SharePointConfig
	invalid map[string]string // last logged error per backend
}

// Service is the attachment service for the settings in effect: new files
// go to the chosen backend, and every configured backend can be read.
func (f *Files) Service(maxSize int64) attachments.Service {
	v := f.Sys.Current()
	svc := attachments.Service{Target: v.Storage(), MaxSize: maxSize, Stores: map[string]attachments.Store{}}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, b := range attachments.Backends[1:] {
		st, err := f.cached(v, b)
		switch {
		case err != nil:
			if f.invalid == nil {
				f.invalid = map[string]string{}
			}
			if f.invalid[b] != err.Error() && f.Log != nil {
				f.Log.Error("invalid attachment storage settings", "backend", b, "error", err)
			}
			f.invalid[b] = err.Error()
		case st != nil:
			delete(f.invalid, b)
			svc.Stores[b] = st
		}
	}
	return svc
}

// Store returns the client for backend b (local, s3 or sharepoint) with
// the settings in effect, or an error when b is not set up.
func (f *Files) Store(b string) (attachments.Store, error) {
	if b == attachments.BackendDB || !attachments.ValidBackend(b) {
		return nil, fmt.Errorf("%w: %q is not a file storage", identity.ErrInvalid, b)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	st, err := f.cached(f.Sys.Current(), b)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, fmt.Errorf("%w: %s", attachments.ErrNotConfigured, b)
	}
	return st, nil
}

// cached returns the client for backend b, or nil when b has no settings.
func (f *Files) cached(v sysconfig.Values, b string) (attachments.Store, error) {
	switch b {
	case attachments.BackendS3:
		if v.S3.Bucket == "" {
			return nil, nil
		}
		cfg := S3Config(v.S3)
		if f.s3 == nil || f.s3Cfg != cfg {
			st, err := attachments.NewS3(cfg)
			if err != nil {
				return nil, err
			}
			f.s3, f.s3Cfg = st, cfg
		}
		return f.s3, nil
	case attachments.BackendLocal:
		if v.LocalStorage.Dir == "" {
			return nil, nil
		}
		if f.local == nil || f.dir != v.LocalStorage.Dir {
			st, err := attachments.NewLocal(v.LocalStorage.Dir)
			if err != nil {
				return nil, err
			}
			f.local, f.dir = st, v.LocalStorage.Dir
		}
		return f.local, nil
	case attachments.BackendSharePoint:
		if !v.SharePoint.Configured() {
			return nil, nil
		}
		cfg, err := f.SharePointConfig(v, v.SharePoint)
		if err != nil {
			return nil, err
		}
		if f.sp == nil || f.spCfg != cfg {
			st, err := attachments.NewSharePoint(cfg)
			if err != nil {
				return nil, err
			}
			f.sp, f.spCfg = st, cfg
		}
		return f.sp, nil
	}
	return nil, fmt.Errorf("unknown storage backend %q", b)
}

// S3Config converts the S3 settings.
func S3Config(c sysconfig.S3) attachments.S3Config {
	return attachments.S3Config{Endpoint: c.Endpoint, Region: c.Region, Bucket: c.Bucket, AccessKeyID: c.AccessKeyID,
		SecretAccessKey: c.SecretAccessKey, PathStyle: c.PathStyle, Prefix: c.Prefix}
}

// SharePointConfig converts SharePoint settings sp, taking credentials from
// the identity provider it names in v.
func (f *Files) SharePointConfig(v sysconfig.Values, sp sysconfig.SharePoint) (attachments.SharePointConfig, error) {
	v.SharePoint = sp
	tenant, client, secret, err := v.SharePointCredentials()
	if err != nil {
		return attachments.SharePointConfig{}, err
	}
	return attachments.SharePointConfig{TenantID: tenant, ClientID: client, ClientSecret: secret, SiteURL: sp.SiteURL,
		Library: sp.Library, DriveID: sp.DriveID, Folder: sp.Folder, GraphURL: f.GraphURL, LoginURL: f.LoginURL}, nil
}

// Check writes, reads and deletes a test file with st, within 30 seconds.
func Check(ctx context.Context, st attachments.Store) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return attachments.Check(ctx, st)
}

// JobMigrate moves a batch of files between backends and queues the next
// batch until none remain.
const JobMigrate = "storage.migrate"

// statusKey is the app_settings key of the latest migration's progress.
const statusKey = "storage_migration"

// batchSize is how many files one job moves.
const batchSize = 25

// Migration is the progress of moving files between backends.
type Migration struct {
	ID         string     `json:"id"`
	From       string     `json:"from"`
	To         string     `json:"to"`
	State      string     `json:"state"` // running, done or failed
	Moved      int        `json:"moved"`
	Failed     int        `json:"failed"`
	LastError  string     `json:"lastError,omitempty"`
	StartedBy  string     `json:"startedBy,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

type migrationJob struct {
	ID    string `json:"id"`
	After string `json:"after"`
}

// Status returns the latest migration, or nil when none has run.
func Status(ctx context.Context, db identity.DB) (*Migration, error) {
	var raw []byte
	err := db.QueryRow(ctx, `SELECT value FROM app_settings WHERE key = $1`, statusKey).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var m Migration
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func saveStatus(ctx context.Context, db identity.DB, m Migration) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `
		INSERT INTO app_settings (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, statusKey, raw)
	return err
}

// stale is how long a running migration may go without progress before
// another one can start, such as after the server stopped mid-way.
const stale = 15 * time.Minute

// Start queues a migration of every file in from to the backend to. Only
// one migration runs at a time. ctx must carry the audit actor.
func (f *Files) Start(ctx context.Context, pool *pgxpool.Pool, from, to, userID string) (Migration, error) {
	if !attachments.ValidBackend(from) || !attachments.ValidBackend(to) || from == to {
		return Migration{}, fmt.Errorf("%w: pick two different storage backends", identity.ErrInvalid)
	}
	svc := f.Service(0)
	for _, b := range []string{from, to} {
		if b != attachments.BackendDB && svc.Stores[b] == nil {
			return Migration{}, fmt.Errorf("%w: %s storage is not set up", identity.ErrInvalid, b)
		}
	}
	var m Migration
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Serialize starts across replicas.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('prowiki.storage_migration'))`); err != nil {
			return err
		}
		cur, err := Status(ctx, tx)
		if err != nil {
			return err
		}
		if cur != nil && cur.State == "running" && time.Since(cur.UpdatedAt) < stale {
			return fmt.Errorf("%w: files are already being moved from %s to %s", identity.ErrConflict, cur.From, cur.To)
		}
		if err := tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&m.ID); err != nil {
			return err
		}
		now := time.Now().UTC()
		m.From, m.To, m.State, m.StartedBy, m.StartedAt, m.UpdatedAt = from, to, "running", userID, now, now
		if err := saveStatus(ctx, tx, m); err != nil {
			return err
		}
		if err := jobs.EnqueueWith(ctx, tx, JobMigrate, migrationJob{ID: m.ID}, jobs.Options{MaxAttempts: 3}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "storage.migrate", ObjectType: "settings", ObjectID: "storage",
			Metadata: map[string]any{"from": from, "to": to}})
	})
	return m, err
}

// HandleMigrate runs one batch of a migration and queues the next.
func (f *Files) HandleMigrate(pool *pgxpool.Pool) jobs.Handler {
	return func(ctx context.Context, job jobs.Job) error {
		var p migrationJob
		if err := json.Unmarshal(job.Payload, &p); err != nil {
			return err
		}
		m, err := Status(ctx, pool)
		if err != nil {
			return err
		}
		if m == nil || m.ID != p.ID || m.State != "running" {
			return nil // superseded
		}
		res, err := f.Service(0).Migrate(ctx, pool, m.From, m.To, p.After, batchSize)
		now := time.Now().UTC()
		m.UpdatedAt = now
		if err != nil {
			if errors.Is(err, attachments.ErrNotConfigured) || errors.Is(err, identity.ErrInvalid) {
				m.State, m.LastError, m.FinishedAt = "failed", err.Error(), &now
				return saveStatus(ctx, pool, *m)
			}
			return err // retried by the queue
		}
		m.Moved += res.Moved
		m.Failed += res.Failed
		if res.LastError != "" {
			m.LastError = res.LastError
		}
		if res.Done {
			m.State, m.FinishedAt = "done", &now
			if f.Log != nil {
				f.Log.Info("attachment migration finished", "from", m.From, "to", m.To, "moved", m.Moved, "failed", m.Failed)
			}
			return saveStatus(ctx, pool, *m)
		}
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if err := saveStatus(ctx, tx, *m); err != nil {
				return err
			}
			return jobs.EnqueueWith(ctx, tx, JobMigrate, migrationJob{ID: m.ID, After: res.After}, jobs.Options{MaxAttempts: 3})
		})
	}
}

// Migrate moves every file from one backend to another in the foreground,
// for the command line. progress is called after each batch.
func (f *Files) Migrate(ctx context.Context, db identity.DB, from, to string, progress func(attachments.MigrateResult)) (moved, failed int, err error) {
	svc := f.Service(0)
	after := ""
	for {
		res, err := svc.Migrate(ctx, db, from, to, after, batchSize)
		moved += res.Moved
		failed += res.Failed
		if err != nil {
			return moved, failed, err
		}
		if progress != nil {
			progress(res)
		}
		if res.Done {
			return moved, failed, nil
		}
		after = res.After
	}
}
