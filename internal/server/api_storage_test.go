package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/jobs"
	"github.com/clbi/prowiki/internal/storage"
	"github.com/clbi/prowiki/internal/sysconfig"
	"github.com/clbi/prowiki/internal/testdb"
)

func TestAttachmentStorageBackends(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DevMode: true, DefaultRole: "member", BootstrapAdminEmail: "root@example.com",
		SecretKey: "k", MembersCanCreateSpaces: true, AttachmentMaxBytes: 25 << 20}
	sys := sysconfig.New(cfg, func(string) string { return "" }, pool, log)
	svc := auth.NewService(cfg, pool, log)
	svc.SetSystem(sys)
	files := &storage.Files{Sys: sys, Log: log}
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: svc, Frontend: http.NotFoundHandler(), Version: "test", BaseURL: cfg.BaseURL,
		System: sys, Storage: files})
	worker := jobs.NewWorker(pool, log)
	worker.Handle(storage.JobMigrate, files.HandleMigrate(pool))
	root := devLogin(t, h, "root@example.com")

	type view struct {
		Storage struct {
			Target    string
			Files     map[string]int
			Migration *storage.Migration
		}
		LocalStorage struct{ Dir string }
	}
	var v view
	if code := root.do("GET", "/api/v1/admin/system-settings", "", &v); code != 200 || v.Storage.Target != "db" || len(v.Storage.Files) != 4 {
		t.Fatalf("view: %d %+v", code, v)
	}
	root.do("POST", "/api/v1/spaces", `{"key":"DOC","name":"Docs"}`, nil)
	var pg struct{ ID string }
	root.do("POST", "/api/v1/spaces/DOC/pages", `{"title":"Notes"}`, &pg)
	if code, _ := root.uploadFiles("/api/v1/pages/"+pg.ID+"/attachments", map[string]string{"in-db.txt": "in the database"}); code != http.StatusCreated {
		t.Fatalf("upload to db: %d", code)
	}

	// A backend must be set up before new files go to it.
	for _, body := range []string{`{"attachmentStorage":"local"}`, `{"attachmentStorage":"sharepoint"}`, `{"attachmentStorage":"s3"}`, `{"attachmentStorage":"ftp"}`,
		`{"localStorage":{"dir":"relative"}}`, `{"sharepoint":{"siteUrl":"https://contoso.sharepoint.com/sites/x"}}`,
		`{"sharepoint":{"siteUrl":"https://contoso.sharepoint.com/sites/x","providerId":"nope"},"attachmentStorage":"sharepoint"}`} {
		if code := root.do("PUT", "/api/v1/admin/system-settings", body, nil); code != 400 {
			t.Errorf("%s: %d", body, code)
		}
	}
	var check struct {
		OK    bool
		Error string
	}
	if code := root.do("POST", "/api/v1/admin/system-settings/sharepoint/check", `{"siteUrl":"https://contoso.sharepoint.com/sites/x","providerId":"nope"}`, &check); code != 200 || check.OK {
		t.Fatalf("sharepoint check: %d %+v", code, check)
	}

	dir := filepath.Join(t.TempDir(), "prowiki")
	if code := root.do("POST", "/api/v1/admin/system-settings/local-storage/check", `{"dir":"`+dir+`"}`, &check); code != 200 || !check.OK {
		t.Fatalf("local check: %d %+v", code, check)
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"localStorage":{"dir":"`+dir+`"},"attachmentStorage":"local"}`, &v); code != 200 ||
		v.Storage.Target != "local" || v.LocalStorage.Dir != dir {
		t.Fatalf("save local: %d %+v", code, v)
	}
	code, list := root.uploadFiles("/api/v1/pages/"+pg.ID+"/attachments", map[string]string{"on-disk.txt": "on the disk"})
	if code != http.StatusCreated {
		t.Fatalf("upload to disk: %d", code)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "attachments", list[0].ID)); err != nil || string(b) != "on the disk" {
		t.Fatalf("file on disk: %v %q", err, b)
	}
	if rec := root.download(list[0].URL); rec.Code != 200 || rec.Body.String() != "on the disk" {
		t.Fatalf("download: %d %s", rec.Code, rec.Body)
	}
	root.do("GET", "/api/v1/admin/system-settings", "", &v)
	if v.Storage.Files["local"] != 1 || v.Storage.Files["db"] != 1 {
		t.Fatalf("counts: %+v", v.Storage.Files)
	}
	// The folder holds a file, so its settings stay, and it cannot point
	// somewhere else either.
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"localStorage":{"dir":""}}`, nil); code != 400 {
		t.Fatalf("remove folder in use: %d", code)
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"localStorage":{"dir":"`+dir+`-other"}}`, nil); code != 400 {
		t.Fatalf("move folder in use: %d", code)
	}

	// Deleting a control removes its evidence files from the folder too.
	root.do("POST", "/api/v1/spaces", `{"key":"ISMS","name":"ISMS","type":"management-system"}`, nil)
	var ctl struct{ ID string }
	if code := root.do("POST", "/api/v1/spaces/ISMS/controls", `{"ref":"C-9","title":"Evidence","status":"implemented"}`, &ctl); code != http.StatusCreated {
		t.Fatalf("control: %d", code)
	}
	code, ev := root.uploadFiles("/api/v1/controls/"+ctl.ID+"/attachments", map[string]string{"evidence.txt": "proof"})
	if code != http.StatusCreated {
		t.Fatalf("evidence upload: %d", code)
	}
	if code := root.do("DELETE", "/api/v1/controls/"+ctl.ID, "", nil); code != http.StatusNoContent {
		t.Fatalf("delete control: %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "attachments", ev[0].ID)); !os.IsNotExist(err) {
		t.Fatalf("evidence file left on disk: %v", err)
	}

	// Move everything into the folder, then back into the database.
	var m storage.Migration
	if code := root.do("POST", "/api/v1/admin/system-settings/storage/migrate", `{"from":"db","to":"local"}`, &m); code != http.StatusAccepted || m.State != "running" {
		t.Fatalf("start: %d %+v", code, m)
	}
	if code := root.do("POST", "/api/v1/admin/system-settings/storage/migrate", `{"from":"local","to":"db"}`, nil); code != http.StatusConflict {
		t.Fatalf("second migration: %d", code)
	}
	if err := worker.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	root.do("GET", "/api/v1/admin/system-settings", "", &v)
	if v.Storage.Files["local"] != 2 || v.Storage.Files["db"] != 0 || v.Storage.Migration == nil || v.Storage.Migration.State != "done" || v.Storage.Migration.Moved != 1 {
		t.Fatalf("after migration to disk: %+v %+v", v.Storage.Files, v.Storage.Migration)
	}
	if code := root.do("POST", "/api/v1/admin/system-settings/storage/migrate", `{"from":"local","to":"s3"}`, nil); code != 400 {
		t.Fatalf("migrate to unconfigured: %d", code)
	}
	if code := root.do("POST", "/api/v1/admin/system-settings/storage/migrate", `{"from":"local","to":"db"}`, nil); code != http.StatusAccepted {
		t.Fatalf("start back: %d", code)
	}
	if err := worker.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	root.do("GET", "/api/v1/admin/system-settings", "", &v)
	if v.Storage.Files["local"] != 0 || v.Storage.Files["db"] != 2 || v.Storage.Migration.Moved != 2 || v.Storage.Migration.Failed != 0 {
		t.Fatalf("after migration to db: %+v %+v", v.Storage.Files, v.Storage.Migration)
	}
	if _, err := os.Stat(filepath.Join(dir, "attachments", list[0].ID)); !os.IsNotExist(err) {
		t.Fatalf("old copy left on disk: %v", err)
	}
	if rec := root.download(list[0].URL); rec.Code != 200 || rec.Body.String() != "on the disk" {
		t.Fatalf("download after move: %d %s", rec.Code, rec.Body)
	}
	// Empty now, the folder can be removed once new files go elsewhere.
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"localStorage":{"dir":""}}`, nil); code != 400 {
		t.Fatalf("remove folder still chosen: %d", code)
	}
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"localStorage":{"dir":""},"attachmentStorage":"db"}`, &v); code != 200 || v.Storage.Target != "db" {
		t.Fatalf("remove folder: %d %+v", code, v)
	}
}
