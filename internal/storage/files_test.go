package storage_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/controls"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/storage"
	"github.com/clbi/prowiki/internal/sysconfig"
	"github.com/clbi/prowiki/internal/testdb"
)

var ctx = audit.WithActor(context.Background(), audit.SystemActor)

func TestAttachOpenPurge(t *testing.T) {
	pool := testdb.New(t)
	u, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: "a", Email: "a@x.se"}, identity.LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := spaces.Create(ctx, pool, u.ID, spaces.New{Key: "SEC", Name: "Security"})
	if err != nil {
		t.Fatal(err)
	}
	var c controls.Control
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) (err error) {
		c, err = controls.As(auth.Principal{User: u}).Create(ctx, tx, s.ID, controls.Input{Ref: "C1", Title: "Backups"}, time.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	files := &storage.Files{Sys: sysconfig.Static(sysconfig.Values{AttachmentStorage: attachments.BackendLocal,
		LocalStorage: sysconfig.LocalStorage{Dir: dir}, AttachmentMaxMB: 1})}
	if files.MaxSize() != 1<<20 {
		t.Fatalf("max size %d", files.MaxSize())
	}

	// A suspicious file on a control is stored, logged and counts as evidence.
	var att attachments.Attachment
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) (err error) {
		att, err = files.Attach(ctx, tx, storage.Upload{Owner: attachments.Owner{SpaceID: s.ID, ControlID: c.ID},
			UploaderID: u.ID, Name: "report.pdf.exe", ContentType: "application/pdf", Data: []byte("MZ\x90\x00 program"), Via: "test"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var backend string
	if err := pool.QueryRow(ctx, `SELECT storage FROM attachments WHERE id = $1`, att.ID).Scan(&backend); err != nil || backend != attachments.BackendLocal {
		t.Fatalf("stored in %q: %v", backend, err)
	}
	var events int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM security_events WHERE category = 'upload' AND message LIKE '%(test)'`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("security events: %d", events)
	}
	var evidence *time.Time
	if err := pool.QueryRow(ctx, `SELECT last_evidence_at FROM controls WHERE id = $1`, c.ID).Scan(&evidence); err != nil {
		t.Fatal(err)
	}
	if evidence == nil {
		t.Fatal("attaching to a control did not record evidence")
	}

	rc, err := files.Open(ctx, pool, att)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(body) != "MZ\x90\x00 program" {
		t.Fatalf("read back %q", body)
	}
	if rc, err := files.Read(ctx, attachments.BackendLocal, att.ID); err != nil {
		t.Fatalf("read for backup: %v", err)
	} else {
		_ = rc.Close()
	}

	// Too large files are refused.
	if _, err := files.Attach(ctx, pool, storage.Upload{Owner: attachments.Owner{SpaceID: s.ID, ControlID: c.ID},
		Name: "big.bin", Data: make([]byte, 2<<20)}); !errors.Is(err, attachments.ErrTooLarge) {
		t.Fatalf("too large: %v", err)
	}

	// The folder cannot be moved while it holds files.
	raw, _ := json.Marshal(sysconfig.LocalStoragePatch{Dir: "/elsewhere"})
	patch := sysconfig.Patch{Values: map[string]json.RawMessage{sysconfig.LocalStorageSetting: raw}}
	if err := files.CheckPatch(ctx, pool, patch); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("relocate a used folder: %v", err)
	}

	// Deleting the space hands back the stored file, which Purge removes.
	var stored []attachments.Object
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) (err error) {
		stored, err = spaces.Delete(ctx, tx, s, "SEC")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	files.Purge(ctx, "test", stored)
	if _, err := files.Read(ctx, attachments.BackendLocal, att.ID); err == nil {
		t.Fatal("purged file can still be read")
	}
	if err := files.CheckPatch(ctx, pool, patch); err != nil {
		t.Fatalf("relocate an empty folder: %v", err)
	}
}
