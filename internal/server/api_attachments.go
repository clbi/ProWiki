package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/controls"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/pages"
	"github.com/clbi/prowiki/internal/security"
	"github.com/clbi/prowiki/internal/sysconfig"
)

// Attachments (P-06). Reading a page or item lets you list and download its
// files; editing it lets you upload and delete them.
func (a *api) attachmentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/pages/{id}/attachments", a.handleListPageAttachments)
	mux.HandleFunc("POST /api/v1/pages/{id}/attachments", a.handleUploadPageAttachments)
	mux.HandleFunc("GET /api/v1/items/{item}/attachments", a.handleListItemAttachments)
	mux.HandleFunc("POST /api/v1/items/{item}/attachments", a.handleUploadItemAttachments)
	mux.HandleFunc("GET /api/v1/controls/{id}/attachments", a.handleListControlAttachments)
	mux.HandleFunc("POST /api/v1/controls/{id}/attachments", a.handleUploadControlAttachments)
	mux.HandleFunc("GET /api/v1/attachments/{id}", a.handleDownloadAttachment)
	mux.HandleFunc("DELETE /api/v1/attachments/{id}", a.handleDeleteAttachment)
}

func (a *api) pageOwner(w http.ResponseWriter, r *http.Request, needEdit bool) (auth.Principal, attachments.Owner, bool) {
	p, _, ok := a.loadPage(w, r, needEdit)
	if !ok {
		return p, attachments.Owner{}, false
	}
	pg, err := pages.Get(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return p, attachments.Owner{}, false
	}
	return p, attachments.Owner{SpaceID: pg.SpaceID, PageID: pg.ID}, true
}

func (a *api) itemOwner(w http.ResponseWriter, r *http.Request, action authz.Action) (auth.Principal, attachments.Owner, bool) {
	p, it, _, ok := a.loadItem(w, r, action)
	if !ok {
		return p, attachments.Owner{}, false
	}
	return p, attachments.Owner{SpaceID: it.SpaceID, ItemID: it.ID}, true
}

// controlOwner opens the control for its evidence files: seeing the control
// lets you list them, editing it lets you upload.
func (a *api) controlOwner(w http.ResponseWriter, r *http.Request, needEdit bool) (auth.Principal, attachments.Owner, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, attachments.Owner{}, false
	}
	o, err := controls.As(p).Open(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return p, attachments.Owner{}, false
	}
	if needEdit && !o.CanEdit() {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "you cannot change the attachments here")
		return p, attachments.Owner{}, false
	}
	return p, attachments.Owner{SpaceID: o.SpaceID, ControlID: o.ID}, true
}

func (a *api) handleListControlAttachments(w http.ResponseWriter, r *http.Request) {
	if _, o, ok := a.controlOwner(w, r, false); ok {
		a.listAttachments(w, r, o)
	}
}

func (a *api) handleUploadControlAttachments(w http.ResponseWriter, r *http.Request) {
	if p, o, ok := a.controlOwner(w, r, true); ok {
		a.upload(w, r, p, o)
	}
}

func (a *api) handleListPageAttachments(w http.ResponseWriter, r *http.Request) {
	if _, o, ok := a.pageOwner(w, r, false); ok {
		a.listAttachments(w, r, o)
	}
}

func (a *api) handleListItemAttachments(w http.ResponseWriter, r *http.Request) {
	if _, o, ok := a.itemOwner(w, r, authz.ViewSpace); ok {
		a.listAttachments(w, r, o)
	}
}

func (a *api) handleUploadPageAttachments(w http.ResponseWriter, r *http.Request) {
	if p, o, ok := a.pageOwner(w, r, true); ok {
		a.upload(w, r, p, o)
	}
}

func (a *api) handleUploadItemAttachments(w http.ResponseWriter, r *http.Request) {
	if p, o, ok := a.itemOwner(w, r, authz.EditContent); ok {
		a.upload(w, r, p, o)
	}
}

func (a *api) listAttachments(w http.ResponseWriter, r *http.Request, o attachments.Owner) {
	list, err := attachments.List(r.Context(), a.pool, o)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"attachments": nonNil(list)})
}

// upload stores every "file" part of a multipart body.
func (a *api) upload(w http.ResponseWriter, r *http.Request, p auth.Principal, o attachments.Owner) {
	limit := a.attachmentLimit()
	r.Body = http.MaxBytesReader(w, r.Body, 10*limit+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "send the files as multipart/form-data in a field named file")
		return
	}
	var created []attachments.Attachment
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			a.uploadError(w, r, err)
			return
		}
		if part.FormName() != "file" || part.FileName() == "" {
			_ = part.Close()
			continue
		}
		data, err := io.ReadAll(io.LimitReader(part, limit+1))
		_ = part.Close()
		if err != nil {
			a.uploadError(w, r, err)
			return
		}
		if int64(len(data)) > limit {
			a.uploadError(w, r, attachments.ErrTooLarge)
			return
		}
		if fs := security.InspectUpload(part.FileName(), part.Header.Get("Content-Type"), http.DetectContentType(data), data); len(fs) > 0 {
			name, sev := security.Worst(fs)
			a.logSecurity(r, security.Event{Category: security.CategoryUpload, Event: name, Severity: sev, Message: security.Describe(name),
				Details: map[string]any{"findings": fs, "filename": security.Truncate(part.FileName(), 200), "size": len(data),
					"declaredType": security.Truncate(part.Header.Get("Content-Type"), 100), "detectedType": http.DetectContentType(data),
					"spaceId": o.SpaceID, "pageId": o.PageID, "itemId": o.ItemID, "controlId": o.ControlID, "blocked": false}})
		}
		var att attachments.Attachment
		if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
			svc := a.files()
			att, err = svc.Create(r.Context(), tx, o, p.User.ID, part.FileName(), part.Header.Get("Content-Type"), data)
			if err != nil || o.ControlID == "" {
				return err
			}
			// A file attached to a control is evidence: a new interval starts.
			return controls.EvidenceCollected(r.Context(), tx, controls.Control{ID: o.ControlID, SpaceID: o.SpaceID}, time.Now().UTC())
		}); err != nil {
			a.uploadError(w, r, err)
			return
		}
		created = append(created, att)
	}
	if len(created) == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "no file in the request")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"attachments": created})
}

// files is the attachment service with the storage and size limit in
// effect. With system settings, the S3 bucket can change at runtime.
func (a *api) files() attachments.Service {
	svc := a.attachments
	svc.MaxSize = a.attachmentLimit()
	if a.dynamicFiles {
		svc.Store = a.s3Store(a.sys.Current().S3)
	}
	return svc
}

// s3Store returns a client for cfg, reusing the last one while the settings
// stay the same. An empty bucket gives nil: new files go to Postgres.
func (a *api) s3Store(cfg sysconfig.S3) attachments.Store {
	if cfg.Bucket == "" {
		return nil
	}
	a.s3Mu.Lock()
	defer a.s3Mu.Unlock()
	if a.s3 != nil && a.s3Cfg == cfg {
		return a.s3
	}
	store, err := attachments.NewS3(s3Config(cfg))
	if err != nil {
		a.log.Error("invalid S3 settings; storing attachments in Postgres", "error", err)
		return nil
	}
	a.s3, a.s3Cfg = store, cfg
	return store
}

func s3Config(c sysconfig.S3) attachments.S3Config {
	return attachments.S3Config{Endpoint: c.Endpoint, Region: c.Region, Bucket: c.Bucket, AccessKeyID: c.AccessKeyID,
		SecretAccessKey: c.SecretAccessKey, PathStyle: c.PathStyle, Prefix: c.Prefix}
}

// attachmentLimit is the largest accepted attachment in bytes.
func (a *api) attachmentLimit() int64 {
	if n := a.sys.Current().AttachmentMaxBytes(); n > 0 {
		return n
	}
	return 25 << 20
}

func (a *api) uploadError(w http.ResponseWriter, r *http.Request, err error) {
	var maxErr *http.MaxBytesError
	if errors.Is(err, attachments.ErrTooLarge) || errors.As(err, &maxErr) {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "too_large",
			fmt.Sprintf("files can be at most %d MB", a.attachmentLimit()>>20))
		return
	}
	a.fail(w, r, err)
}

// loadAttachment returns the attachment if the caller can see its page or
// item, and can edit it when needEdit is set.
func (a *api) loadAttachment(w http.ResponseWriter, r *http.Request, needEdit bool) (attachments.Attachment, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return attachments.Attachment{}, false
	}
	att, err := attachments.Get(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return att, false
	}
	canView, canEdit, err := a.attachmentAccess(r.Context(), p, att)
	if err != nil {
		a.fail(w, r, err)
		return att, false
	}
	if !canView {
		a.fail(w, r, authz.ErrForbidden)
		return att, false
	}
	if needEdit && !canEdit {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "you cannot change the attachments here")
		return att, false
	}
	return att, true
}

func (a *api) attachmentAccess(ctx context.Context, p auth.Principal, att attachments.Attachment) (view, edit bool, err error) {
	if att.PageID != nil {
		acc, err := authz.PageAccessFor(ctx, a.pool, p, *att.PageID)
		if err != nil {
			return false, false, err
		}
		return acc.CanView, acc.CanEdit, nil
	}
	role, err := authz.SpaceRole(ctx, a.pool, p, att.SpaceID)
	if err != nil {
		return false, false, err
	}
	if att.ItemID != nil && role.Allows(authz.ViewSpace) {
		ok, err := authz.CanViewItem(ctx, a.pool, p, *att.ItemID)
		if err != nil || !ok {
			return false, false, err
		}
	}
	return role.Allows(authz.ViewSpace), role.Allows(authz.EditContent), nil
}

func (a *api) handleDownloadAttachment(w http.ResponseWriter, r *http.Request) {
	att, ok := a.loadAttachment(w, r, false)
	if !ok {
		return
	}
	body, err := a.files().Open(r.Context(), a.pool, att)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer body.Close()
	h := w.Header()
	disposition := "attachment"
	if attachments.Inline(att.ContentType) && r.URL.Query().Get("download") == "" {
		disposition = "inline"
	}
	h.Set("Content-Type", att.ContentType)
	h.Set("Content-Length", strconv.FormatInt(att.Size, 10))
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": att.Filename}))
	// Content never changes for an id; the browser may keep it privately.
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	h.Set("ETag", `"`+att.SHA256+`"`)
	// Files are untrusted: no scripts, and a sandbox except for PDFs, which
	// browsers will not render inside one.
	csp := "default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'"
	if att.ContentType != "application/pdf" {
		csp += "; sandbox"
	}
	h.Set("Content-Security-Policy", csp)
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	if r.Header.Get("If-None-Match") == `"`+att.SHA256+`"` {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if _, err := io.Copy(w, body); err != nil {
		a.log.WarnContext(r.Context(), "attachment download interrupted", "id", att.ID, "error", err)
	}
}

func (a *api) handleDeleteAttachment(w http.ResponseWriter, r *http.Request) {
	att, ok := a.loadAttachment(w, r, true)
	if !ok {
		return
	}
	var cleanup func(context.Context)
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		cleanup, err = a.files().Delete(r.Context(), tx, att)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Second)
	defer cancel()
	cleanup(ctx)
	w.WriteHeader(http.StatusNoContent)
}
