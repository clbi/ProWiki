package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/backup"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/storage"
	"github.com/clbi/prowiki/internal/sysconfig"
	"github.com/clbi/prowiki/internal/testdb"
)

func TestBackupAndRestore(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DevMode: true, DefaultRole: "member", BootstrapAdminEmail: "root@example.com",
		SecretKey: "k", MembersCanCreateSpaces: true, AttachmentMaxBytes: 25 << 20}
	sys := sysconfig.New(cfg, func(string) string { return "" }, pool, log)
	svc := auth.NewService(cfg, pool, log)
	svc.SetSystem(sys)
	files := &storage.Files{Sys: sys, Log: log}
	backups := &backup.Service{Pool: pool, Files: files, Sys: sys, Log: log, Version: "test", PartSize: 4096}
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: svc, Frontend: http.NotFoundHandler(), Version: "test", BaseURL: cfg.BaseURL,
		System: sys, Storage: files, Backups: backups})
	root := devLogin(t, h, "root@example.com")
	member := devLogin(t, h, "member@example.com")

	// Content: a page with one file in the database and one in a folder.
	root.do("POST", "/api/v1/spaces", `{"key":"DOC","name":"Docs"}`, nil)
	var pg struct{ ID string }
	root.do("POST", "/api/v1/spaces/DOC/pages", `{"title":"Backed up page"}`, &pg)
	root.uploadFiles("/api/v1/pages/"+pg.ID+"/attachments", map[string]string{"in-db.txt": "in the database"})
	dir := filepath.Join(t.TempDir(), "files")
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"localStorage":{"dir":"`+dir+`"},"attachmentStorage":"local"}`, nil); code != 200 {
		t.Fatalf("local storage: %d", code)
	}
	_, onDisk := root.uploadFiles("/api/v1/pages/"+pg.ID+"/attachments", map[string]string{"on-disk.txt": "on the disk"})

	// Backups need a configured storage and a long enough passphrase.
	for _, body := range []string{`{"backup":{"target":"s3","passphrase":"correct horse battery staple"}}`,
		`{"backup":{"target":"local"}}`, `{"backup":{"target":"local","passphrase":"short"}}`,
		`{"backup":{"target":"local","schedule":"someday","passphrase":"correct horse battery staple"}}`,
		`{"backup":{"target":"local","hour":24,"passphrase":"correct horse battery staple"}}`} {
		if code := root.do("PUT", "/api/v1/admin/system-settings", body, nil); code != 400 {
			t.Errorf("%s: %d", body, code)
		}
	}
	if code := root.do("POST", "/api/v1/admin/backups", "", nil); code != 400 {
		t.Fatalf("backup while off: %d", code)
	}
	const pass = "correct horse battery staple"
	var v struct {
		Backup struct {
			Target, Schedule string
			Hour, Keep       int
			PassphraseSet    bool
			Problem          string
		}
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"backup":{"target":"local","schedule":"sunday","hour":3,"keep":2,"passphrase":"`+pass+`"}}`, &v); code != 200 ||
		v.Backup.Target != "local" || v.Backup.Schedule != "sunday" || v.Backup.Keep != 2 || !v.Backup.PassphraseSet || v.Backup.Problem != "" {
		t.Fatalf("save backup settings: %d %+v", code, v)
	}
	// The passphrase is kept when left out, and the storage cannot be removed under the backups.
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"backup":{"target":"local","schedule":"daily","hour":3,"keep":2}}`, &v); code != 200 || !v.Backup.PassphraseSet {
		t.Fatalf("keep passphrase: %d %+v", code, v)
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"attachmentStorage":"db","localStorage":{"dir":""}}`, nil); code != 400 {
		t.Fatalf("remove backup storage: %d", code)
	}
	if code := member.do("POST", "/api/v1/admin/backups", "", nil); code != http.StatusForbidden {
		t.Fatalf("member backup: %d", code)
	}

	// Back up now, in the background.
	var run backup.Run
	if code := root.do("POST", "/api/v1/admin/backups", "", &run); code != http.StatusAccepted || run.State != "running" || run.Trigger != "manual" {
		t.Fatalf("start backup: %d %+v", code, run)
	}
	done := waitBackup(t, root, run.ID)
	if done.State != "succeeded" || done.Parts < 2 || done.Files != 1 || done.Missing != 0 || done.Rows == 0 || done.StartedBy == nil {
		t.Fatalf("backup: %+v", done)
	}
	backupDir := filepath.Join(dir, "backups", run.Name)
	if _, err := os.Stat(filepath.Join(backupDir, "index.json")); err != nil {
		t.Fatalf("index: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(backupDir, "part-00001.age")); err != nil || len(b) != 4096 || string(b[:21]) != "age-encryption.org/v1" {
		t.Fatalf("first part: %v %q", err, b[:min(len(b), 30)])
	}
	var events int
	pool.QueryRow(ctx, `SELECT count(*) FROM security_events WHERE event IN ('backup.start', 'backup.succeed')`).Scan(&events)
	if events != 2 {
		t.Fatalf("security log entries: %d", events)
	}

	// Retention keeps the newest two.
	var second, third backup.Run
	root.do("POST", "/api/v1/admin/backups", "", &second)
	waitBackup(t, root, second.ID)
	root.do("POST", "/api/v1/admin/backups", "", &third)
	waitBackup(t, root, third.ID)
	if _, err := os.Stat(filepath.Join(backupDir, "index.json")); !os.IsNotExist(err) {
		t.Fatalf("oldest backup kept: %v", err)
	}
	var list struct {
		Runs []backup.Run
		Next *time.Time
	}
	if code := root.do("GET", "/api/v1/admin/backups", "", &list); code != 200 || len(list.Runs) != 3 || list.Runs[2].DeletedAt == nil ||
		list.Runs[0].DeletedAt != nil || list.Next == nil || list.Next.Hour() != 3 {
		t.Fatalf("list: %d %+v", code, list)
	}

	// A failure is recorded and superadmins hear of it.
	// A file where the backups folder should be makes the next one fail.
	saved := filepath.Join(dir, "backups.saved")
	if err := os.Rename(filepath.Join(dir, "backups"), saved); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "backups"), []byte("in the way"), 0o600); err != nil {
		t.Fatal(err)
	}
	var bad backup.Run
	root.do("POST", "/api/v1/admin/backups", "", &bad)
	if got := waitBackup(t, root, bad.ID); got.State != "failed" || got.Error == "" {
		t.Fatalf("failed backup: %+v", got)
	}
	var notes int
	pool.QueryRow(ctx, `SELECT count(*) FROM notifications n JOIN users u ON u.id = n.user_id WHERE n.kind = 'backup' AND u.email = 'root@example.com'`).Scan(&notes)
	if notes != 1 {
		t.Fatalf("failure notifications: %d", notes)
	}
	pool.QueryRow(ctx, `SELECT count(*) FROM security_events WHERE event = 'backup.fail' AND severity = 'high'`).Scan(&events)
	if events != 1 {
		t.Fatalf("failure in security log: %d", events)
	}
	_ = os.Remove(filepath.Join(dir, "backups"))
	if err := os.Rename(saved, filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}

	// Restore the newest backup into an empty database.
	target, schema := testdb.Empty(t)
	folder := filepath.Join(dir, "backups", third.Name)
	open := func() (io.ReadCloser, error) { return backup.Open(folder) }
	if _, err := backup.RestoreDatabase(ctx, target, open, backup.RestoreOptions{Schema: schema, Passphrase: "wrong passphrase, not it"}); err == nil {
		t.Fatal("restored with a wrong passphrase")
	}
	// A damaged part is found before anything changes: not even the
	// migrations run.
	damaged := filepath.Join(t.TempDir(), "damaged")
	if err := os.CopyFS(damaged, os.DirFS(folder)); err != nil {
		t.Fatal(err)
	}
	part := filepath.Join(damaged, "part-00001.age")
	b, err := os.ReadFile(part)
	if err != nil {
		t.Fatal(err)
	}
	b[len(b)/2] ^= 0xff
	if err := os.WriteFile(part, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.RestoreDatabase(ctx, target, func() (io.ReadCloser, error) { return backup.Open(damaged) },
		backup.RestoreOptions{Schema: schema, Passphrase: pass}); err == nil {
		t.Fatal("restored a damaged backup")
	}
	if v, err := db.Version(ctx, target, schema); err != nil || v != 0 {
		t.Fatalf("damaged backup changed the database: version %d %v", v, err)
	}
	// The attachment goes back to its folder; a fresh folder shows it was written.
	restoredDir := filepath.Join(t.TempDir(), "restored")
	rep, err := backup.RestoreDatabase(ctx, target, open, backup.RestoreOptions{Schema: schema, Passphrase: pass, Log: log,
		Storage: func(ctx context.Context, q identity.DB) (*storage.Files, error) {
			v := sysconfig.FromConfig(cfg)
			v.LocalStorage.Dir = restoredDir
			return &storage.Files{Sys: sysconfig.Static(v)}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if rep.ToStorage != 1 || rep.ToDB != 0 || rep.Summary.Rows == 0 {
		t.Fatalf("restore: %+v", rep)
	}
	if b, err := os.ReadFile(filepath.Join(restoredDir, "attachments", onDisk[0].ID)); err != nil || string(b) != "on the disk" {
		t.Fatalf("restored file: %v %q", err, b)
	}
	var title string
	var dbFile []byte
	if err := target.QueryRow(ctx, `SELECT title FROM pages WHERE id = $1`, pg.ID).Scan(&title); err != nil || title != "Backed up page" {
		t.Fatalf("restored page: %v %q", err, title)
	}
	if err := target.QueryRow(ctx, `SELECT data FROM attachments WHERE filename = 'in-db.txt'`).Scan(&dbFile); err != nil || string(dbFile) != "in the database" {
		t.Fatalf("restored db file: %v %q", err, dbFile)
	}
	var settingsSaved bool
	target.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app_settings WHERE key = 'system')`).Scan(&settingsSaved)
	if !settingsSaved {
		t.Fatal("settings not restored")
	}
	// Sequences continue after the restored rows.
	var nextHistory, maxHistory int64
	target.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM security_events`).Scan(&maxHistory)
	target.QueryRow(ctx, `INSERT INTO security_events (category, event, severity) VALUES ('admin', 'test', 'info') RETURNING id`).Scan(&nextHistory)
	if nextHistory <= maxHistory {
		t.Fatalf("sequence not restored: next %d, max %d", nextHistory, maxHistory)
	}
	// A second restore over the data needs Replace.
	if _, err := backup.RestoreDatabase(ctx, target, open, backup.RestoreOptions{Schema: schema, Passphrase: pass}); err == nil {
		t.Fatal("restored over existing data")
	}
	if rep, err := backup.RestoreDatabase(ctx, target, open, backup.RestoreOptions{Schema: schema, Passphrase: pass, Replace: true, FilesToDB: true}); err != nil || rep.ToDB != 1 {
		t.Fatalf("replace: %v %+v", err, rep)
	}

	// A run that stopped making progress fails like any other: superadmins
	// hear of it and the security log has it.
	if _, err := pool.Exec(ctx, `INSERT INTO backup_runs (name, trigger, state, target, started_at, updated_at)
		VALUES ('prowiki-stale', 'manual', 'running', 'local', now() - interval '1 hour', now() - interval '1 hour')`); err != nil {
		t.Fatal(err)
	}
	var stale struct{ Runs []backup.Run }
	root.do("GET", "/api/v1/admin/backups", "", &stale)
	pool.QueryRow(ctx, `SELECT count(*) FROM notifications n JOIN users u ON u.id = n.user_id WHERE n.kind = 'backup' AND u.email = 'root@example.com'`).Scan(&notes)
	pool.QueryRow(ctx, `SELECT count(*) FROM security_events WHERE event = 'backup.fail'`).Scan(&events)
	if notes != 2 || events != 2 {
		t.Fatalf("stale run: %d notifications, %d security events", notes, events)
	}

	// The scheduled backup starts once its hour has come.
	now := time.Now().UTC()
	root.do("PUT", "/api/v1/admin/system-settings", `{"backup":{"target":"local","schedule":"daily","hour":`+strconv.Itoa(now.Hour())+`,"keep":2}}`, nil)
	if started, err := backups.Due(ctx, now); err != nil || !started {
		t.Fatalf("due: %v %v", started, err)
	}
	if started, err := backups.Due(ctx, now.Add(time.Minute)); err != nil || started {
		t.Fatalf("due twice: %v %v", started, err)
	}
	var latest struct{ Runs []backup.Run }
	root.do("GET", "/api/v1/admin/backups", "", &latest)
	if got := waitBackup(t, root, latest.Runs[0].ID); got.Trigger != "scheduled" || got.State != "succeeded" || got.StartedBy != nil {
		t.Fatalf("scheduled backup: %+v", got)
	}
}

func waitBackup(t *testing.T, c *apiClient, id string) backup.Run {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		var list struct{ Runs []backup.Run }
		c.do("GET", "/api/v1/admin/backups", "", &list)
		for _, r := range list.Runs {
			if r.ID == id && r.State != "running" {
				return r
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("backup %s did not finish", id)
	return backup.Run{}
}
