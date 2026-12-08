// Command prowiki runs the ProWiki server.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/automation"
	"github.com/clbi/prowiki/internal/backup"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/contracts"
	"github.com/clbi/prowiki/internal/controls"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/gitlab"
	"github.com/clbi/prowiki/internal/graphsync"
	"github.com/clbi/prowiki/internal/importer"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/jobs"
	"github.com/clbi/prowiki/internal/notify"
	"github.com/clbi/prowiki/internal/outbound"
	"github.com/clbi/prowiki/internal/recurrences"
	"github.com/clbi/prowiki/internal/secretbox"
	"github.com/clbi/prowiki/internal/security"
	"github.com/clbi/prowiki/internal/securityalert"
	"github.com/clbi/prowiki/internal/server"
	"github.com/clbi/prowiki/internal/spacetypes"
	"github.com/clbi/prowiki/internal/storage"
	"github.com/clbi/prowiki/internal/support"
	"github.com/clbi/prowiki/internal/sysconfig"
	"github.com/clbi/prowiki/internal/trackers"
	"github.com/clbi/prowiki/internal/web"
	"github.com/clbi/prowiki/internal/webhooks"
)

// version, commit and buildTime are set at build time with
// -ldflags "-X main.version=... -X main.commit=... -X main.buildTime=...".
// When they are empty, the Go toolchain's VCS stamp fills them in.
var (
	version   = "dev"
	commit    = ""
	buildTime = ""
)

// startedAt is when this process started, shown as "running since".
var startedAt = time.Now().UTC()

// buildInfo returns the commit and build time, falling back to the VCS
// stamp that `go build` records inside a git checkout.
func buildInfo() (string, string) {
	c, t := commit, buildTime
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			switch {
			case s.Key == "vcs.revision" && c == "":
				c = s.Value
			case s.Key == "vcs.time" && t == "":
				t = s.Value
			}
		}
	}
	return c, t
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "storage" {
		if err := storageCommand(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "prowiki storage:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "backup" {
		if err := backupCommand(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "prowiki backup:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "prowiki:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := newLogger(cfg)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL, cfg.DatabaseSchema)
	if err != nil {
		return err
	}
	defer pool.Close()

	if cfg.MigrateOnStart {
		if err := db.Migrate(ctx, pool, cfg.DatabaseSchema, log); err != nil {
			return err
		}
	}
	if err := spacetypes.SeedMigratedCRMKits(ctx, pool); err != nil {
		log.Warn("could not seed workflows for CRM spaces", "error", err)
	}
	// System settings: environment values, overridden by what superadmins
	// save in the app. The store also sends email with the SMTP settings in
	// effect.
	system := sysconfig.New(cfg, os.Getenv, pool, log)
	if err := system.Load(ctx); err != nil {
		log.Warn("could not load system settings; using the environment", "error", err)
	}
	go system.Run(ctx)
	var mailer notify.Mailer = system
	if err := importer.MarkInterrupted(ctx, pool); err != nil {
		log.Warn("could not mark interrupted imports", "error", err)
	}
	// Group sync from Microsoft Graph for Entra providers that have it on,
	// including providers added in the app.
	graph := &graphsync.Syncer{Pool: pool, Log: log, ProvidersFunc: func() []graphsync.Provider {
		var out []graphsync.Provider
		for _, p := range system.Current().Providers {
			if p.GraphSync {
				out = append(out, graphsync.Provider{ID: p.ID, TenantID: p.TenantID, ClientID: p.ClientID, ClientSecret: p.ClientSecret})
			}
		}
		return out
	}}
	go maintain(ctx, pool, log, func(ctx context.Context) {
		if len(graph.List()) > 0 {
			graph.Sync(ctx)
		}
		if n, err := recurrences.Generate(ctx, pool, log, time.Now().UTC()); err != nil && ctx.Err() == nil {
			log.Warn("could not create recurring items", "error", err)
		} else if n > 0 {
			log.Info("created recurring items", "count", n)
		}
		if n, err := contracts.Remind(ctx, pool, log, time.Now().UTC()); err != nil && ctx.Err() == nil {
			log.Warn("could not check contract deadlines", "error", err)
		} else if n > 0 {
			log.Info("contract reminders and renewals", "count", n)
		}
		if n, err := controls.RemindEvidence(ctx, pool, log, time.Now().UTC()); err != nil && ctx.Err() == nil {
			log.Warn("could not check control evidence", "error", err)
		} else if n > 0 {
			log.Info("control evidence reminders", "count", n)
		}
		if v := system.Current(); v.EmailEnabled() && time.Now().Hour() == v.DigestHour {
			if err := notify.SendDigests(ctx, pool, mailer, cfg.BaseURL); err != nil && ctx.Err() == nil {
				log.Warn("could not send notification digests", "error", err)
			}
		}
	})

	issueSync := &trackers.Service{Pool: pool, Log: log, Box: secretbox.New(cfg.SecretKey), BaseURL: cfg.BaseURL, AllowPrivate: cfg.WebhookAllowPrivate}
	go func() {
		t := time.NewTicker(2 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				issueSync.Poll(ctx)
			}
		}
	}()
	// Support mail: the server sets where attachments of incoming mail go;
	// polling starts once it has.
	supportMail := &support.Service{Pool: pool, Log: log, Box: secretbox.New(cfg.SecretKey), AllowPrivate: cfg.WebhookAllowPrivate}
	worker := jobs.NewWorker(pool, log)
	worker.Handle(support.JobSend, supportMail.HandleSend())
	worker.Handle(trackers.JobPush, issueSync.HandlePush())
	worker.Handle(items.JobItemEvent, automation.HandleItemEvent(pool))
	worker.Handle(gitlab.JobDelivery, gitlab.HandleDelivery(pool))
	worker.Handle(notify.JobEmail, notify.HandleEmail(pool, mailer, cfg.BaseURL))
	worker.Handle(webhooks.JobDelivery, webhooks.HandleDelivery(pool))
	sender := &outbound.Sender{Pool: pool, AllowPrivate: cfg.WebhookAllowPrivate, UserAgent: "ProWiki-Webhooks/" + version}
	worker.Handle(outbound.JobSend, sender.Handle())
	// Attachments go to the backend chosen in the system settings; files
	// are moved between backends in the background.
	files := &storage.Files{Sys: system, Log: log}
	if err := system.Current().StorageProblem(); err != nil {
		log.Warn("new attachments cannot be stored", "storage", system.Current().Storage(), "error", err)
	}
	worker.Handle(storage.JobMigrate, files.HandleMigrate(pool))
	// Encrypted backups to the storage chosen in the system settings, on
	// their schedule or when a superadmin asks.
	backups := &backup.Service{Pool: pool, Files: files, Sys: system, Log: log, Version: version, Background: ctx}
	if err := system.Current().BackupProblem(); err != nil {
		log.Warn("backups cannot run", "target", system.Current().Backup.Target, "error", err)
	}
	go backups.Loop(ctx)
	workerDone := make(chan struct{})
	go func() {
		worker.Run(ctx, 2)
		close(workerDone)
	}()
	authSvc := auth.NewService(cfg, pool, log)
	authSvc.SetMailer(mailer, true)
	authSvc.SetSystem(system)
	authSvc.SetGroupResolver(graph)
	if v := system.Current(); len(v.Providers) == 0 && !v.LocalAccounts && !cfg.DevMode {
		log.Warn("no way to sign in: set PROWIKI_OIDC_PROVIDERS or PROWIKI_LOCAL_ACCOUNTS=true")
	}
	if system.Current().LocalAccounts && cfg.BootstrapAdminEmail == "" && !cfg.DevMode {
		var admins int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE global_role = 'superadmin'`).Scan(&admins); err == nil && admins == 0 {
			log.Warn("local accounts are on but there is no admin; set PROWIKI_BOOTSTRAP_ADMIN_EMAIL to create one")
		}
	}
	if link, err := authSvc.BootstrapAdmin(ctx); err != nil {
		return fmt.Errorf("bootstrap admin: %w", err)
	} else if link != "" {
		log.Warn("the bootstrap admin has no password yet; open this one-time link within 24 hours to set it",
			"email", cfg.BootstrapAdminEmail, "link", link)
	}

	rev, built := buildInfo()
	blocks := &security.Blocklist{DB: pool}
	srv := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: server.New(server.Deps{
			Log:      log,
			DB:       pool,
			Pool:     pool,
			Auth:     authSvc,
			Frontend: web.Handler(),
			Version:  version,
			Build:    server.Build{Commit: rev, BuiltAt: built, StartedAt: startedAt},

			BaseURL:             cfg.BaseURL,
			Attachments:         attachments.Service{MaxSize: cfg.AttachmentMaxBytes},
			Storage:             files,
			Backups:             backups,
			LocalAccounts:       cfg.LocalAccounts,
			Mailer:              mailer,
			WebhookAllowPrivate: cfg.WebhookAllowPrivate,
			GraphSync:           graph,
			Trackers:            issueSync,
			Support:             supportMail,
			System:              system,
			Blocklist:           blocks,
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				supportMail.Poll(ctx)
			}
		}
	}()
	// Security alerts look at the security log every 30 seconds.
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				alerts, err := securityalert.Check(ctx, pool, system.Current(), blocks)
				if err != nil && ctx.Err() == nil {
					log.Warn("could not check security alerts", "error", err)
				}
				for _, a := range alerts {
					log.Warn("security alert", "ip", a.IP, "events", a.Count, "blocked", a.Blocked)
				}
			}
		}
	}()

	errCh := make(chan error, 1)
	go func() {
		log.Info("prowiki listening", "addr", cfg.HTTPAddr, "version", version, "dev_mode", cfg.DevMode)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	select {
	case <-workerDone:
	case <-shutdownCtx.Done():
	}
	return nil
}

func newLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.LogFormat == "text" {
		return slog.New(slog.NewTextHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, opts))
}

// maintain runs periodic housekeeping: audit partitions ahead of time and
// removal of expired sessions and login states, and security log entries
// older than a year.
func maintain(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, hourly func(context.Context)) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if err := audit.EnsurePartitions(ctx, pool, 2); err != nil && ctx.Err() == nil {
			log.Warn("could not create audit partitions", "error", err)
		}
		if err := auth.DeleteExpired(ctx, pool); err != nil && ctx.Err() == nil {
			log.Warn("could not delete expired sessions", "error", err)
		}
		if err := jobs.Cleanup(ctx, pool, 7*24*time.Hour); err != nil && ctx.Err() == nil {
			log.Warn("could not clean up jobs", "error", err)
		}
		if err := security.Prune(ctx, pool, 365*24*time.Hour); err != nil && ctx.Err() == nil {
			log.Warn("could not prune the security log", "error", err)
		}
		if err := security.PruneBlocks(ctx, pool); err != nil && ctx.Err() == nil {
			log.Warn("could not prune expired address blocks", "error", err)
		}
		hourly(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
