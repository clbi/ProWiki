package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/clbi/prowiki/internal/backup"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/sysconfig"
)

// Encrypted backups: history and "back up now", for superadmins. The
// settings are part of the system settings.
func (a *api) backupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/backups", a.handleListBackups)
	mux.HandleFunc("POST /api/v1/admin/backups", a.handleStartBackup)
}

// backups is the backup service, also for a static configuration.
func (a *api) backups() *backup.Service {
	if a.backupSvc != nil {
		return a.backupSvc
	}
	return &backup.Service{Pool: a.pool, Files: a.storageFiles(), Sys: a.sys, Log: a.log, Version: a.version}
}

type backupSettingsView struct {
	// Target is the storage backups go to; empty when backups are off.
	Target   string `json:"target"`
	Schedule string `json:"schedule"`
	Hour     int    `json:"hour"`
	Keep     int    `json:"keep"`
	// PassphraseSet tells whether a passphrase is saved; it is never returned.
	PassphraseSet bool `json:"passphraseSet"`
	// Problem explains why backups cannot run, if they cannot.
	Problem string `json:"problem"`
}

func backupView(v sysconfig.Values) backupSettingsView {
	b := v.Backup
	out := backupSettingsView{Target: b.Target, Schedule: b.Schedule, Hour: b.Hour, Keep: b.Keep, PassphraseSet: b.Passphrase != ""}
	if out.Schedule == "" {
		out.Schedule = "daily"
	}
	if out.Keep == 0 {
		out.Keep = 14
	}
	if err := v.BackupProblem(); err != nil {
		out.Problem = strings.TrimPrefix(err.Error(), sysconfig.ErrInvalid.Error()+": ")
	}
	return out
}

func (a *api) handleListBackups(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSuperadmin(w, r); !ok {
		return
	}
	runs, err := a.backups().List(r.Context(), 30)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := map[string]any{"runs": nonNil(runs), "next": nil}
	if b := a.sys.Current().Backup; b.Enabled() {
		out["next"] = backup.Next(b, time.Now())
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (a *api) handleStartBackup(w http.ResponseWriter, r *http.Request) {
	p, ok := requireSystemWrite(w, r)
	if !ok {
		return
	}
	run, err := a.backups().Start(r.Context(), backup.TriggerManual, p.User.ID)
	if errors.Is(err, sysconfig.ErrInvalid) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", strings.TrimPrefix(err.Error(), sysconfig.ErrInvalid.Error()+": "))
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, run)
}
