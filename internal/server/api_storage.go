package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/storage"
	"github.com/clbi/prowiki/internal/sysconfig"
)

// Attachment storage: test a backend's settings and move files between
// backends.
func (a *api) storageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/admin/system-settings/s3/check", a.handleCheckS3)
	mux.HandleFunc("POST /api/v1/admin/system-settings/local-storage/check", a.handleCheckLocalStorage)
	mux.HandleFunc("POST /api/v1/admin/system-settings/sharepoint/check", a.handleCheckSharePoint)
	mux.HandleFunc("POST /api/v1/admin/system-settings/storage/migrate", a.handleStartMigration)
}

// storageFiles is the storage helper, also for a static configuration.
func (a *api) storageFiles() *storage.Files {
	if a.storage != nil {
		return a.storage
	}
	return &storage.Files{Sys: a.sys, Log: a.log}
}

// fileCounts counts attachments per backend, with every backend listed.
func (a *api) fileCounts(ctx context.Context) map[string]int {
	out := map[string]int{}
	for _, b := range attachments.Backends {
		out[b] = 0
	}
	counts, err := attachments.Counts(ctx, a.pool)
	if err != nil {
		a.log.Warn("could not count attachments per storage backend", "error", err)
	}
	for b, n := range counts {
		out[b] = n
	}
	return out
}

func (a *api) migrationStatus(ctx context.Context) *storage.Migration {
	m, err := storage.Status(ctx, a.pool)
	if err != nil {
		a.log.Warn("could not read the storage migration status", "error", err)
	}
	return m
}

var backendNames = map[string]string{
	attachments.BackendDB:         "the database",
	attachments.BackendLocal:      "the server folder",
	attachments.BackendS3:         "the S3 bucket",
	attachments.BackendSharePoint: "SharePoint",
}

// storageStillUsed explains why a patch may not remove a backend's
// settings: files in it would no longer open.
func (a *api) storageStillUsed(ctx context.Context, p sysconfig.Patch) string {
	off := p.TurnsOff()
	if len(off) == 0 {
		return ""
	}
	counts := a.fileCounts(ctx)
	for _, b := range off {
		if n := counts[b]; n > 0 {
			return fmt.Sprintf("%d attachments are stored in %s; move them to another storage first, or they would no longer open", n, backendNames[b])
		}
	}
	return ""
}

func checkResult(w http.ResponseWriter, err error) {
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleCheckS3 writes, reads and deletes a small object with the given
// settings, or the saved secret when none is given.
func (a *api) handleCheckS3(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSystemWrite(w, r); !ok {
		return
	}
	var body sysconfig.S3Patch
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	cfg := sysconfig.S3{Bucket: strings.TrimSpace(body.Bucket), Endpoint: strings.TrimSpace(body.Endpoint), Region: strings.TrimSpace(body.Region),
		AccessKeyID: strings.TrimSpace(body.AccessKeyID), PathStyle: body.PathStyle, Prefix: strings.TrimSpace(body.Prefix)}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = "https://s3." + cfg.Region + ".amazonaws.com"
	}
	if body.SecretAccessKey != nil {
		cfg.SecretAccessKey = *body.SecretAccessKey
	} else {
		cfg.SecretAccessKey = a.sys.Current().S3.SecretAccessKey
	}
	store, err := attachments.NewS3(storage.S3Config(cfg))
	if err == nil {
		err = storage.Check(r.Context(), store)
	}
	checkResult(w, err)
}

// handleCheckLocalStorage writes, reads and deletes a small file in the
// given folder.
func (a *api) handleCheckLocalStorage(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSystemWrite(w, r); !ok {
		return
	}
	var body sysconfig.LocalStoragePatch
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	store, err := attachments.NewLocal(strings.TrimSpace(body.Dir))
	if err == nil {
		err = storage.Check(r.Context(), store)
	}
	checkResult(w, err)
}

// handleCheckSharePoint signs in to Microsoft Graph, finds the library and
// writes, reads and deletes a small file in the folder.
func (a *api) handleCheckSharePoint(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSystemWrite(w, r); !ok {
		return
	}
	var body sysconfig.SharePointPatch
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	sp, err := sysconfig.ValidSharePoint(body)
	if err == nil && !sp.Configured() {
		err = fmt.Errorf("enter the site URL")
	}
	if err != nil {
		checkResult(w, err)
		return
	}
	v := a.sys.Current()
	switch {
	case sp.ProviderID != "":
	case body.ClientSecret != nil:
		sp.ClientSecret = strings.TrimSpace(*body.ClientSecret)
	default:
		sp.ClientSecret = v.SharePoint.ClientSecret
	}
	cfg, err := a.storageFiles().SharePointConfig(v, sp)
	if err != nil {
		checkResult(w, err)
		return
	}
	store, err := attachments.NewSharePoint(cfg)
	if err == nil {
		err = storage.Check(r.Context(), store)
	}
	checkResult(w, err)
}

// handleStartMigration starts moving every attachment in one backend to
// another in the background.
func (a *api) handleStartMigration(w http.ResponseWriter, r *http.Request) {
	p, ok := requireSystemWrite(w, r)
	if !ok {
		return
	}
	var body struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	m, err := a.storageFiles().Start(r.Context(), a.pool, body.From, body.To, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, m)
}
