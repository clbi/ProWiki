package storage

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/controls"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/security"
	"github.com/clbi/prowiki/internal/sysconfig"
)

// defaultMaxSize is the attachment size limit when the settings give none.
const defaultMaxSize = 25 << 20

// MaxSize is the largest accepted attachment in bytes.
func (f *Files) MaxSize() int64 {
	if n := f.Sys.Current().AttachmentMaxBytes(); n > 0 {
		return n
	}
	return defaultMaxSize
}

// Upload is one file someone attaches to a page, item or control.
type Upload struct {
	Owner       attachments.Owner
	UploaderID  string // empty for files the system adds, such as from email
	Name        string
	ContentType string // as declared by the sender
	Data        []byte
	// Via says where the file came from in the security log, such as
	// "support email attachment". Empty for uploads in the app.
	Via string
}

// Attach stores u with the backend in effect. Every attachment goes through
// here, wherever it comes from: suspicious files are logged to the security
// log (and still stored), and a file attached to a control is evidence, so
// a new evidence interval starts. db should be the transaction that owns
// the new row.
func (f *Files) Attach(ctx context.Context, db identity.DB, u Upload) (attachments.Attachment, error) {
	detected := http.DetectContentType(u.Data)
	if fs := security.InspectUpload(u.Name, u.ContentType, detected, u.Data); len(fs) > 0 {
		name, sev := security.Worst(fs)
		msg := security.Describe(name)
		if u.Via != "" {
			msg += " (" + u.Via + ")"
		}
		ev := security.Event{Category: security.CategoryUpload, Event: name, Severity: sev, Message: msg,
			Details: map[string]any{"findings": fs, "filename": security.Truncate(u.Name, 200), "size": len(u.Data),
				"declaredType": security.Truncate(u.ContentType, 100), "detectedType": detected,
				"spaceId": u.Owner.SpaceID, "pageId": u.Owner.PageID, "itemId": u.Owner.ItemID, "controlId": u.Owner.ControlID, "blocked": false}}
		if actor, ok := audit.ActorFrom(ctx); ok {
			ev.ActorID, ev.ActorType = actor.ID, string(actor.Type)
		}
		if err := security.Log(ctx, db, ev); err != nil {
			return attachments.Attachment{}, fmt.Errorf("log suspicious upload: %w", err)
		}
	}
	att, err := f.Service(f.MaxSize()).Create(ctx, db, u.Owner, u.UploaderID, u.Name, u.ContentType, u.Data)
	if err != nil || u.Owner.ControlID == "" {
		return att, err
	}
	err = controls.EvidenceCollected(ctx, db, controls.Control{ID: u.Owner.ControlID, SpaceID: u.Owner.SpaceID}, time.Now().UTC())
	return att, err
}

// Open returns the content of a.
func (f *Files) Open(ctx context.Context, db identity.DB, a attachments.Attachment) (io.ReadCloser, error) {
	return f.Service(0).Open(ctx, db, a)
}

// Delete removes a's row. Call cleanup after the transaction commits to
// remove a file kept outside Postgres.
func (f *Files) Delete(ctx context.Context, db identity.DB, a attachments.Attachment) (cleanup func(context.Context), err error) {
	return f.Service(0).Delete(ctx, db, a)
}

// Purge removes files kept outside Postgres whose rows a committed delete
// (of a space, control or page) removed. It runs on its own deadline so a
// cancelled request does not leave files behind; failures leave
// unreferenced objects and are logged.
func (f *Files) Purge(ctx context.Context, what string, stored []attachments.Object) {
	if len(stored) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer cancel()
	if failed := f.Service(0).Purge(ctx, stored); failed > 0 && f.Log != nil {
		f.Log.Warn(what+": some stored attachments were not removed", "failed", failed, "total", len(stored))
	}
}

// Read opens the stored object of attachment id in backend, for backups.
func (f *Files) Read(ctx context.Context, backend, id string) (io.ReadCloser, error) {
	st, err := f.Store(backend)
	if err != nil {
		return nil, err
	}
	return st.Get(ctx, attachments.ObjectKey(id))
}

var backendNames = map[string]string{
	attachments.BackendDB:         "the database",
	attachments.BackendLocal:      "the server folder",
	attachments.BackendS3:         "the S3 bucket",
	attachments.BackendSharePoint: "SharePoint",
}

// CheckPatch refuses a settings change that would remove a backend's
// settings, or point it elsewhere, while files are stored there: those
// files would no longer open (ADR 0009). The refusal is identity.ErrInvalid.
func (f *Files) CheckPatch(ctx context.Context, db identity.DB, p sysconfig.Patch) error {
	off := p.Relocates(f.Sys.Current())
	if len(off) == 0 {
		return nil
	}
	counts, err := attachments.Counts(ctx, db)
	if err != nil {
		return err
	}
	for _, b := range off {
		if n := counts[b]; n > 0 {
			return fmt.Errorf("%w: %d attachments are stored in %s; move them to another storage before removing or moving it, or they would no longer open",
				identity.ErrInvalid, n, backendNames[b])
		}
	}
	return nil
}
