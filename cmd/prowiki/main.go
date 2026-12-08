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
	"github.com/clbi/prowiki/internal/schedule"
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
	system, err := sysconfig.New(cfg, os.Getenv, pool, log)
	if err != nil {
		return err
	}
	if err := system.Load(ctx); err != nil {
		log.Warn("could not load system settings; using the environment", "error", err)
	}
	// Periodic work runs through one scheduler: each task once per
	// interval across replicas, with its last run shown to superadmins.
	tasks := &schedule.Scheduler{Pool: pool, Log: log}
	tasks.Add(schedule.Task{Name: "reload settings", Every: time.Minute, Local: true, Run: system.Load})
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
	tasks.Every("housekeeping", time.Hour, func(ctx context.Context) error { return housekeeping(ctx, pool) })
	tasks.Every("group sync", time.Hour, func(ctx context.Context) error {
		if len(graph.List()) > 0 {
			graph.Sync(ctx)
		}
		return nil
	})
	tasks.Every("recurring items", time.Hour, func(ctx context.Context) error {
		n, err := recurrences.Generate(ctx, pool, log, time.Now().UTC())
		if n > 0 {
			log.Info("created recurring items", "count", n)
		}
		return err
	})
	tasks.Every("contract deadlines", time.Hour, func(ctx context.Context) error {
		n, err := contracts.Remind(ctx, pool, log, time.Now().UTC())
		if n > 0 {
			log.Info("contract reminders and renewals", "count", n)
		}
		return err
	})
	tasks.Every("control evidence", time.Hour, func(ctx context.Context) error {
		n, err := controls.RemindEvidence(ctx, pool, log, time.Now().UTC())
		if n > 0 {
			log.Info("control evidence reminders", "count", n)
		}
		return err
	})
	tasks.Every("notification digests", time.Hour, func(ctx context.Context) error {
		if v := system.Current(); v.EmailEnabled() && time.Now().Hour() == v.DigestHour {
			return notify.SendDigests(ctx, pool, mailer, cfg.BaseURL)
		}
		return nil
	})

	issueSync := &trackers.Service{Pool: pool, Log: log, Box: secretbox.New(cfg.SecretKey), BaseURL: cfg.BaseURL, AllowPrivate: cfg.WebhookAllowPrivate}
	tasks.Every("issue sync", 2*time.Minute, func(ctx context.Context) error {
		issueSync.Poll(ctx)
		return nil
	})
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
	tasks.Every("backups", time.Minute, func(ctx context.Context) error {
		_, err := backups.Due(ctx, time.Now())
		return err
	})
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
			Scheduler:           tasks,
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	tasks.Every("support mail", time.Minute, func(ctx context.Context) error {
		supportMail.Poll(ctx)
		return nil
	})
	tasks.Every("security alerts", 30*time.Second, func(ctx context.Context) error {
		alerts, err := securityalert.Check(ctx, pool, system.Current(), blocks)
		for _, a := range alerts {
			log.Warn("security alert", "ip", a.IP, "events", a.Count, "blocked", a.Blocked)
		}
		return err
	})
	go tasks.Run(ctx)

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

// housekeeping creates audit partitions ahead of time and removes expired
// sessions and login states, finished jobs, unused dynamic OAuth clients,
// expired address blocks and security log entries older than a year.
func housekeeping(ctx context.Context, pool *pgxpool.Pool) error {
	return errors.Join(
		audit.EnsurePartitions(ctx, pool, 2),
		auth.DeleteExpired(ctx, pool),
		auth.DeleteUnusedClients(ctx, pool),
		jobs.Cleanup(ctx, pool, 7*24*time.Hour),
		security.Prune(ctx, pool, 365*24*time.Hour),
		security.PruneBlocks(ctx, pool),
	)
}
