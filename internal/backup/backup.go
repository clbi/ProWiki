// Package backup makes encrypted backups of the whole database and every
// attachment, sends them to a storage backend (a server folder, an S3
// bucket or SharePoint) on a schedule or on demand, keeps the latest ones
// and restores them (ADR 0010).
//
// A backup is a tar archive (see Dump), compressed with gzip and encrypted
// with age using a passphrase (scrypt). The encrypted stream is cut into
// parts, uploaded as backups/<name>/part-00001.age and so on, followed by
// backups/<name>/index.json. Joining the parts in order gives one age file,
// which the age tool can also decrypt.
package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"filippo.io/age"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/notify"
	"github.com/clbi/prowiki/internal/storage"
	"github.com/clbi/prowiki/internal/sysconfig"
)

// Triggers and states of a run.
const (
	TriggerScheduled = "scheduled"
	TriggerManual    = "manual"

	StateRunning   = "running"
	StateSucceeded = "succeeded"
	StateFailed    = "failed"
)

// DefaultPartSize is the size of each uploaded part.
const DefaultPartSize = 32 << 20

// beat is how often a running backup shows it is alive.
var beat = time.Minute

// stale is how long a running backup may go without a sign of life before
// it counts as interrupted, such as when the server stopped.
const stale = 10 * time.Minute

// errNoProgress fails a backup that stopped making progress.
var errNoProgress = fmt.Errorf("the backup made no progress for %d minutes (a storage call may hang); it was stopped", int(stale.Minutes()))

// lockBackups takes the transaction lock that lets only one replica at a
// time start a backup or report a failed scheduled one.
func lockBackups(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('prowiki.backup'))`)
	return err
}

// window is how late a scheduled backup may still start, such as after
// the server was down at the scheduled hour.
const window = 6 * time.Hour

// Run is one backup.
type Run struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Trigger    string     `json:"trigger"`
	State      string     `json:"state"`
	Target     string     `json:"target"`
	StartedBy  *Person    `json:"startedBy"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
	Parts      int        `json:"parts"`
	Size       int64      `json:"size"`
	Tables     int        `json:"tables"`
	Rows       int64      `json:"rows"`
	Files      int        `json:"files"`
	Missing    int        `json:"missing"`
	Error      string     `json:"error,omitempty"`
	// DeletedAt is when retention deleted the backup's files.
	DeletedAt *time.Time `json:"deletedAt"`
}

// Person started a manual backup.
type Person struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

// Index lists a backup's parts. It is uploaded last and not encrypted; it
// holds no data, only names, sizes and checksums.
type Index struct {
	Format     int       `json:"format"`
	Name       string    `json:"name"`
	AppVersion string    `json:"appVersion"`
	CreatedAt  time.Time `json:"createdAt"`
	Parts      []Part    `json:"parts"`
	Summary    Summary   `json:"summary"`
}

// Part is one uploaded piece of the encrypted stream.
type Part struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Folder is where backups are kept in the target storage.
const Folder = "backups/"

func partName(n int) string               { return fmt.Sprintf("part-%05d.age", n) }
func key(backup, file string) string      { return Folder + backup + "/" + file }
func indexKey(backup string) string       { return key(backup, "index.json") }
func partKey(backup string, n int) string { return key(backup, partName(n)) }

// Service runs backups with the system settings in effect.
type Service struct {
	Pool    *pgxpool.Pool
	Files   *storage.Files
	Sys     *sysconfig.Store
	Log     *slog.Logger
	Version string
	// PartSize overrides DefaultPartSize, for tests.
	PartSize int
	// Background is the lifetime of backups started with Start; they stop
	// when it ends. Without it they run to the end.
	Background context.Context
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// Encrypt returns a writer that encrypts to w with the passphrase. Close
// it to finish the stream.
func Encrypt(w io.Writer, passphrase string) (io.WriteCloser, error) {
	r, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return nil, err
	}
	return age.Encrypt(w, r)
}

// Decrypt returns the plain stream of an encrypted backup.
func Decrypt(r io.Reader, passphrase string) (io.Reader, error) {
	id, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return nil, err
	}
	out, err := age.Decrypt(r, id)
	if err != nil {
		var wrong *age.NoIdentityMatchError
		if errors.As(err, &wrong) {
			return nil, errors.New("wrong passphrase, or not a ProWiki backup")
		}
		return nil, err
	}
	return out, nil
}

// Write dumps the database and attachments to w, compressed and encrypted.
func Write(ctx context.Context, conn *pgx.Conn, files FileSource, appVersion, passphrase string, w io.Writer) (Summary, error) {
	enc, err := Encrypt(w, passphrase)
	if err != nil {
		return Summary{}, err
	}
	gz, _ := gzip.NewWriterLevel(enc, gzip.BestSpeed)
	sum, err := Dump(ctx, conn, files, appVersion, gz)
	if err != nil {
		return sum, err
	}
	if err := gz.Close(); err != nil {
		return sum, err
	}
	return sum, enc.Close()
}

// Read restores a compressed and encrypted backup from r.
func Read(ctx context.Context, conn *pgx.Conn, r io.Reader, passphrase string, h RestoreHooks) (Manifest, Summary, error) {
	plain, err := Decrypt(r, passphrase)
	if err != nil {
		return Manifest{}, Summary{}, err
	}
	gz, err := gzip.NewReader(plain)
	if err != nil {
		return Manifest{}, Summary{}, fmt.Errorf("not a ProWiki backup: %w", err)
	}
	m, sum, err := Restore(ctx, conn, gz, h)
	if err != nil {
		err = checkErr(err)
	}
	return m, sum, err
}

// Check reads a whole backup without touching the database: it decrypts
// it, checks every part (when r checks them) and makes sure the archive is
// complete. It returns the manifest.
func Check(r io.Reader, passphrase string) (Manifest, error) {
	var m Manifest
	plain, err := Decrypt(r, passphrase)
	if err != nil {
		return m, err
	}
	gz, err := gzip.NewReader(plain)
	if err != nil {
		return m, fmt.Errorf("not a ProWiki backup: %w", err)
	}
	tr := tar.NewReader(gz)
	complete := false
	for first := true; ; first = false {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return m, checkErr(err)
		}
		switch {
		case first && hdr.Name != "manifest.json":
			return m, fmt.Errorf("not a ProWiki backup: no manifest")
		case first:
			if err := json.NewDecoder(tr).Decode(&m); err != nil {
				return m, fmt.Errorf("read the manifest: %w", err)
			}
		case hdr.Name == "end.json":
			complete = true
		}
		if _, err := io.Copy(io.Discard, tr); err != nil {
			return m, checkErr(err)
		}
	}
	if !complete {
		return m, ErrIncomplete
	}
	return m, nil
}

func checkErr(err error) error {
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%w: a part is missing or cut short", ErrIncomplete)
	}
	return err
}

// partWriter uploads the stream in parts of a fixed size.
type partWriter struct {
	ctx   context.Context
	st    attachments.Store
	name  string
	size  int
	buf   []byte
	parts []Part
	total int64
	// written counts the bytes streamed so far; the heartbeat reads it
	// from another goroutine to tell progress from a hung run.
	written atomic.Int64
}

func (p *partWriter) Write(b []byte) (int, error) {
	p.written.Add(int64(len(b)))
	n := 0
	for len(b) > 0 {
		k := min(p.size-len(p.buf), len(b))
		p.buf = append(p.buf, b[:k]...)
		b, n = b[k:], n+k
		if len(p.buf) == p.size {
			if err := p.flush(); err != nil {
				return n, err
			}
		}
	}
	return n, nil
}

func (p *partWriter) flush() error {
	if len(p.buf) == 0 {
		return nil
	}
	sum := sha256.Sum256(p.buf)
	part := Part{Name: partName(len(p.parts) + 1), Size: int64(len(p.buf)), SHA256: hex.EncodeToString(sum[:])}
	if err := p.st.Put(p.ctx, key(p.name, part.Name), "application/octet-stream", p.buf); err != nil {
		return fmt.Errorf("upload %s: %w", part.Name, err)
	}
	p.parts = append(p.parts, part)
	p.total += part.Size
	p.buf = p.buf[:0]
	return nil
}

// newName names a backup after its start time, with a random suffix.
func newName(t time.Time) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return "prowiki-" + t.UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

// ErrRunning is returned when a backup is already running.
var ErrRunning = fmt.Errorf("%w: a backup is already running", identity.ErrConflict)

// claim records a new running backup, unless one is running already.
// ctx carries the audit actor.
func (s *Service) claim(ctx context.Context, trigger, userID string, v sysconfig.Values) (Run, error) {
	if !v.Backup.Enabled() {
		return Run{}, fmt.Errorf("%w: backups are off; choose where they go in the system settings", identity.ErrInvalid)
	}
	if err := v.BackupProblem(); err != nil {
		return Run{}, err
	}
	var run Run
	err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := lockBackups(ctx, tx); err != nil {
			return err
		}
		if err := failStale(ctx, tx); err != nil {
			return err
		}
		var running int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM backup_runs WHERE state = 'running'`).Scan(&running); err != nil {
			return err
		}
		if running > 0 {
			return ErrRunning
		}
		now := time.Now().UTC()
		run = Run{Name: newName(now), Trigger: trigger, State: StateRunning, Target: v.Backup.Target, StartedAt: now}
		if err := tx.QueryRow(ctx, `
			INSERT INTO backup_runs (name, trigger, state, target, started_by, started_at, updated_at)
			VALUES ($1, $2, 'running', $3, NULLIF($4, '')::uuid, $5, $5) RETURNING id`,
			run.Name, trigger, run.Target, userID, now).Scan(&run.ID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "backup.start", ObjectType: "backup", ObjectID: run.ID,
			After: map[string]any{"name": run.Name, "trigger": trigger, "target": run.Target}})
	})
	return run, err
}

// staleError is the error of a run that stopped making progress.
const staleError = "interrupted: the server stopped or lost its connection while the backup ran"

// failStale marks backups that stopped making progress as failed, and
// records and reports each like any failed backup. Run it in a
// transaction.
func failStale(ctx context.Context, db identity.DB) error {
	rows, err := db.Query(ctx, `
		UPDATE backup_runs SET state = 'failed', finished_at = now(), updated_at = now(), error = $2
		WHERE state = 'running' AND updated_at < now() - make_interval(secs => $1)
		RETURNING id, name, target`, stale.Seconds(), staleError)
	if err != nil {
		return err
	}
	runs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Run, error) {
		var run Run
		return run, r.Scan(&run.ID, &run.Name, &run.Target)
	})
	if err != nil {
		return err
	}
	ctx = audit.WithActor(ctx, audit.SystemActor)
	for _, run := range runs {
		if err := reportFailure(ctx, db, run, staleError); err != nil {
			return err
		}
	}
	return nil
}

// reportFailure writes a failed backup to the audit and security logs and
// tells the superadmins. The run is already marked failed.
func reportFailure(ctx context.Context, db identity.DB, run Run, msg string) error {
	if err := audit.Record(ctx, db, audit.Entry{Action: "backup.fail", ObjectType: "backup", ObjectID: run.ID,
		After: map[string]any{"name": run.Name, "target": run.Target, "error": msg}}); err != nil {
		return err
	}
	return notify.Superadmins(ctx, db, notify.KindBackup, "Backup failed",
		"could not finish the backup "+run.Name+": "+msg, "/settings/system")
}

// Start begins a backup in the background and returns it at once. ctx
// carries the audit actor.
func (s *Service) Start(ctx context.Context, trigger, userID string) (Run, error) {
	v := s.Sys.Current()
	run, err := s.claim(ctx, trigger, userID, v)
	if err != nil {
		return run, err
	}
	base := s.Background
	if base == nil {
		base = context.WithoutCancel(ctx)
	}
	go func() { _ = s.execute(base, run, v) }()
	return run, nil
}

// RunNow makes a backup in the foreground, for the command line.
func (s *Service) RunNow(ctx context.Context) (Run, error) {
	ctx = audit.WithActor(ctx, audit.SystemActor)
	v := s.Sys.Current()
	run, err := s.claim(ctx, TriggerManual, "", v)
	if err != nil {
		return run, err
	}
	err = s.execute(ctx, run, v)
	got, gerr := s.Get(context.WithoutCancel(ctx), run.ID)
	if gerr == nil {
		run = got
	}
	return run, err
}

// execute makes the backup claimed as run, records how it went and
// deletes old backups after a success.
func (s *Service) execute(ctx context.Context, run Run, v sysconfig.Values) (err error) {
	ctx = audit.WithActor(ctx, audit.SystemActor)
	start := time.Now()
	st, err := s.Files.Store(v.Backup.Target)
	var pw *partWriter
	var sum Summary
	if err == nil {
		pw, sum, err = s.write(ctx, run, st, v.Backup.Passphrase)
	}
	done := context.WithoutCancel(ctx)
	if err != nil {
		s.log().Error("backup failed", "name", run.Name, "error", err)
		if pw != nil {
			// The part being uploaded when it failed may be there too.
			_ = s.deleteParts(done, st, run.Name, len(pw.parts)+1)
		}
		if ferr := s.fail(done, run, err); ferr != nil {
			s.log().Error("could not record the failed backup", "name", run.Name, "error", ferr)
		}
		return err
	}
	if err := db.WithTx(done, s.Pool, func(tx pgx.Tx) error {
		// Only a run still running succeeds; one failed as stale meanwhile
		// stays failed, and its parts go.
		tag, err := tx.Exec(done, `
			UPDATE backup_runs SET state = 'succeeded', finished_at = now(), updated_at = now(),
				parts = $2, size = $3, tables = $4, rows = $5, files = $6, missing = $7
			WHERE id = $1 AND state = 'running'`, run.ID, len(pw.parts), pw.total, sum.Tables, sum.Rows, sum.Files, sum.Missing)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errAlreadyFailed
		}
		return audit.Record(done, tx, audit.Entry{Action: "backup.succeed", ObjectType: "backup", ObjectID: run.ID,
			After: map[string]any{"name": run.Name, "target": run.Target, "size": pw.total, "parts": len(pw.parts), "files": sum.Files,
				"missing": sum.Missing, "seconds": int(time.Since(start).Seconds())}})
	}); err != nil {
		if errors.Is(err, errAlreadyFailed) {
			_ = s.deleteParts(done, st, run.Name, len(pw.parts))
		}
		return err
	}
	s.log().Info("backup finished", "name", run.Name, "target", run.Target, "bytes", pw.total, "files", sum.Files, "missing", sum.Missing)
	if sum.Missing > 0 {
		msg := fmt.Sprintf("The backup %s finished, but %d attachments could not be read and are not in it.", run.Name, sum.Missing)
		if err := notify.Superadmins(done, s.Pool, notify.KindBackup, "Backup incomplete", msg, "/settings/system"); err != nil {
			s.log().Warn("could not notify superadmins", "error", err)
		}
	}
	if err := s.prune(done, v.Backup.Keep); err != nil {
		s.log().Warn("could not delete old backups", "error", err)
	}
	return nil
}

// write streams the backup to the store and uploads its index.
func (s *Service) write(ctx context.Context, run Run, st attachments.Store, passphrase string) (*partWriter, Summary, error) {
	size := s.PartSize
	if size <= 0 {
		size = DefaultPartSize
	}
	// The heartbeat shows other replicas the run is alive while data keeps
	// flowing. A run that makes no progress for the stale time (such as a
	// storage call that hangs) is cancelled, so it fails and frees the way
	// for the next backup instead of blocking it.
	work, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	ctx = work
	pw := &partWriter{ctx: ctx, st: st, name: run.Name, size: size}
	go func() {
		t := time.NewTicker(beat)
		defer t.Stop()
		last, quiet := int64(0), time.Now()
		for {
			select {
			case <-work.Done():
				return
			case <-t.C:
			}
			if n := pw.written.Load(); n != last {
				last, quiet = n, time.Now()
				_, _ = s.Pool.Exec(context.WithoutCancel(work), `UPDATE backup_runs SET updated_at = now() WHERE id = $1`, run.ID)
			} else if time.Since(quiet) >= stale {
				cancel(errNoProgress)
				return
			}
		}
	}()
	// reason is err, or errNoProgress when the stall check cancelled the
	// work, which is why err happened.
	reason := func(err error) error {
		if cause := context.Cause(work); errors.Is(cause, errNoProgress) {
			return cause
		}
		return err
	}
	conn, err := s.Pool.Acquire(ctx)
	if err != nil {
		return pw, Summary{}, reason(err)
	}
	defer conn.Release()
	svc := s.Files.Service(0)
	files := func(ctx context.Context, backend, id string) (io.ReadCloser, error) {
		store := svc.Stores[backend]
		if store == nil {
			return nil, fmt.Errorf("%w: %s", attachments.ErrNotConfigured, backend)
		}
		return store.Get(ctx, attachments.ObjectKey(id))
	}
	sum, err := Write(ctx, conn.Conn(), files, s.Version, passphrase, pw)
	if err == nil {
		err = pw.flush()
	}
	if err != nil {
		return pw, sum, reason(err)
	}
	idx := Index{Format: Format, Name: run.Name, AppVersion: s.Version, CreatedAt: run.StartedAt, Parts: pw.parts, Summary: sum}
	raw, _ := json.MarshalIndent(idx, "", "  ")
	if err := st.Put(ctx, indexKey(run.Name), "application/json", raw); err != nil {
		return pw, sum, fmt.Errorf("upload index.json: %w", reason(err))
	}
	return pw, sum, nil
}

// fail records a failed backup, in the security log too, and tells the
// superadmins.
func (s *Service) fail(ctx context.Context, run Run, cause error) error {
	msg := cause.Error()
	if len(msg) > 2000 {
		msg = msg[:2000]
	}
	return db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		// A run already failed as stale was reported then.
		tag, err := tx.Exec(ctx, `UPDATE backup_runs SET state = 'failed', finished_at = now(), updated_at = now(), error = $2
			WHERE id = $1 AND state = 'running'`, run.ID, msg)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return reportFailure(ctx, tx, run, msg)
	})
}

// errAlreadyFailed is returned when a backup finishes after it was failed
// as stale.
var errAlreadyFailed = errors.New("the backup was stopped as stale before it finished")

// deleteParts removes a backup's parts and index from st.
func (s *Service) deleteParts(ctx context.Context, st attachments.Store, name string, parts int) error {
	var errs []error
	for n := 1; n <= parts; n++ {
		if err := st.Delete(ctx, partKey(name, n)); err != nil {
			errs = append(errs, err)
		}
	}
	if err := st.Delete(ctx, indexKey(name)); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// prune deletes the files of successful backups beyond the newest keep.
// ctx carries the audit actor.
func (s *Service) prune(ctx context.Context, keep int) error {
	if keep < 1 {
		return nil
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT id, name, target, parts FROM backup_runs
		WHERE state = 'succeeded' AND deleted_at IS NULL
		ORDER BY started_at DESC OFFSET $1`, keep)
	if err != nil {
		return err
	}
	type old struct {
		id, name, target string
		parts            int
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (old, error) {
		var o old
		return o, r.Scan(&o.id, &o.name, &o.target, &o.parts)
	})
	if err != nil {
		return err
	}
	var errs []error
	for _, o := range list {
		st, err := s.Files.Store(o.target)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", o.name, err))
			continue
		}
		if derr := s.deleteParts(ctx, st, o.name, o.parts); derr != nil {
			errs = append(errs, fmt.Errorf("%s: %w", o.name, derr))
			continue
		}
		if err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE backup_runs SET deleted_at = now() WHERE id = $1`, o.id); err != nil {
				return err
			}
			return audit.Record(ctx, tx, audit.Entry{Action: "backup.delete", ObjectType: "backup", ObjectID: o.id,
				After: map[string]any{"name": o.name, "target": o.target, "reason": "retention"}})
		}); err != nil {
			return err
		}
		s.log().Info("deleted old backup", "name", o.name)
	}
	return errors.Join(errs...)
}

const selectRun = `SELECT r.id, r.name, r.trigger, r.state, r.target, r.started_at, r.finished_at, r.parts, r.size, r.tables, r.rows,
	r.files, r.missing, coalesce(r.error, ''), r.deleted_at, u.id, u.display_name
	FROM backup_runs r LEFT JOIN users u ON u.id = r.started_by`

func scanRun(row pgx.CollectableRow) (Run, error) {
	var r Run
	var uid, uname *string
	err := row.Scan(&r.ID, &r.Name, &r.Trigger, &r.State, &r.Target, &r.StartedAt, &r.FinishedAt, &r.Parts, &r.Size, &r.Tables, &r.Rows,
		&r.Files, &r.Missing, &r.Error, &r.DeletedAt, &uid, &uname)
	if uid != nil {
		r.StartedBy = &Person{ID: *uid, DisplayName: *uname}
	}
	return r, err
}

// List returns the latest backups, newest first.
func (s *Service) List(ctx context.Context, limit int) ([]Run, error) {
	if err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error { return failStale(ctx, tx) }); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, selectRun+` ORDER BY r.started_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanRun)
}

// Get returns one backup.
func (s *Service) Get(ctx context.Context, id string) (Run, error) {
	rows, err := s.Pool.Query(ctx, selectRun+` WHERE r.id = $1`, id)
	if err != nil {
		return Run{}, err
	}
	r, err := pgx.CollectExactlyOneRow(rows, scanRun)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, identity.ErrNotFound
	}
	return r, err
}

// Slot is the latest scheduled start at or before now, for the schedule
// in b.
func Slot(b sysconfig.Backup, now time.Time) time.Time {
	now = now.UTC()
	t := time.Date(now.Year(), now.Month(), now.Day(), b.Hour, 0, 0, 0, time.UTC)
	if t.After(now) {
		t = t.AddDate(0, 0, -1)
	}
	if b.Weekly() {
		for strings.ToLower(t.Weekday().String()) != b.Schedule {
			t = t.AddDate(0, 0, -1)
		}
	}
	return t
}

// Next is the next scheduled start after now.
func Next(b sysconfig.Backup, now time.Time) time.Time {
	days := 1
	if b.Weekly() {
		days = 7
	}
	return Slot(b, now).AddDate(0, 0, days)
}

// Due starts the scheduled backup if its time has come and it has not run
// yet. It reports whether one was started.
func (s *Service) Due(ctx context.Context, now time.Time) (bool, error) {
	v := s.Sys.Current()
	if !v.Backup.Enabled() {
		return false, nil
	}
	slot := Slot(v.Backup, now)
	if now.Sub(slot) > window {
		return false, nil
	}
	var started bool
	if err := s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM backup_runs WHERE trigger = 'scheduled' AND started_at >= $1)`, slot).
		Scan(&started); err != nil || started {
		return false, err
	}
	_, err := s.Start(audit.WithActor(ctx, audit.SystemActor), TriggerScheduled, "")
	if errors.Is(err, ErrRunning) {
		return false, nil
	}
	if err != nil {
		// A broken setup fails the scheduled backup, so superadmins hear of
		// it: once, even with several replicas checking.
		ctx := audit.WithActor(ctx, audit.SystemActor)
		return false, db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
			if lerr := lockBackups(ctx, tx); lerr != nil {
				return lerr
			}
			var done bool
			if qerr := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM backup_runs WHERE trigger = 'scheduled' AND started_at >= $1)`, slot).
				Scan(&done); qerr != nil || done {
				return qerr
			}
			msg := err.Error()
			run := Run{Name: newName(now), Trigger: TriggerScheduled, Target: v.Backup.Target}
			if ierr := tx.QueryRow(ctx, `
				INSERT INTO backup_runs (name, trigger, state, target, started_at, updated_at, finished_at, error)
				VALUES ($1, 'scheduled', 'failed', $2, $3, $3, $3, $4) RETURNING id`, run.Name, run.Target, now, msg).Scan(&run.ID); ierr != nil {
				return errors.Join(err, ierr)
			}
			return reportFailure(ctx, tx, run, msg)
		})
	}
	return true, nil
}

// Loop checks every minute whether a scheduled backup is due, until ctx
// ends.
func (s *Service) Loop(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if _, err := s.Due(ctx, time.Now()); err != nil && ctx.Err() == nil {
			s.log().Warn("could not check the backup schedule", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
