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
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/ai"
	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/automation"
	"github.com/clbi/prowiki/internal/config"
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
	"github.com/clbi/prowiki/internal/server"
	"github.com/clbi/prowiki/internal/trackers"
	"github.com/clbi/prowiki/internal/web"
	"github.com/clbi/prowiki/internal/webhooks"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version)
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
	var mailer notify.Mailer = notify.LogMailer{Log: func(to, subject string) {
		log.Debug("email not sent: SMTP is not configured", "to", to, "subject", subject)
	}}
	if cfg.SMTPHost != "" {
		mailer = notify.SMTP{Config: notify.SMTPConfig{Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername,
			Password: cfg.SMTPPassword, From: cfg.SMTPFrom, TLS: cfg.SMTPTLS}}
	}
	if err := importer.MarkInterrupted(ctx, pool); err != nil {
		log.Warn("could not mark interrupted imports", "error", err)
	}
	var graph *graphsync.Syncer
	for _, p := range cfg.OIDCProviders {
		if p.GraphSync {
			if graph == nil {
				graph = &graphsync.Syncer{Pool: pool, Log: log}
			}
			graph.Providers = append(graph.Providers, graphsync.Provider{ID: p.ID, TenantID: p.TenantID, ClientID: p.ClientID, ClientSecret: p.ClientSecret})
		}
	}
	go maintain(ctx, pool, log, func(ctx context.Context) {
		if graph != nil {
			graph.Sync(ctx)
		}
		if n, err := recurrences.Generate(ctx, pool, log, time.Now().UTC()); err != nil && ctx.Err() == nil {
			log.Warn("could not create recurring items", "error", err)
		} else if n > 0 {
			log.Info("created recurring items", "count", n)
		}
		if cfg.SMTPHost != "" && time.Now().Hour() == cfg.DigestHour {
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
	worker := jobs.NewWorker(pool, log)
	worker.Handle(trackers.JobPush, issueSync.HandlePush())
	worker.Handle(items.JobItemEvent, automation.HandleItemEvent(pool))
	worker.Handle(gitlab.JobDelivery, gitlab.HandleDelivery(pool))
	worker.Handle(notify.JobEmail, notify.HandleEmail(pool, mailer, cfg.BaseURL))
	worker.Handle(webhooks.JobDelivery, webhooks.HandleDelivery(pool))
	sender := &outbound.Sender{Pool: pool, AllowPrivate: cfg.WebhookAllowPrivate, UserAgent: "ProWiki-Webhooks/" + version}
	worker.Handle(outbound.JobSend, sender.Handle())
	workerDone := make(chan struct{})
	go func() {
		worker.Run(ctx, 2)
		close(workerDone)
	}()
	files := attachments.Service{MaxSize: cfg.AttachmentMaxBytes}
	if cfg.S3Bucket != "" {
		store, err := attachments.NewS3(attachments.S3Config{Endpoint: cfg.S3Endpoint, Region: cfg.S3Region, Bucket: cfg.S3Bucket,
			AccessKeyID: cfg.S3AccessKeyID, SecretAccessKey: cfg.S3SecretAccessKey, PathStyle: cfg.S3PathStyle, Prefix: cfg.S3Prefix})
		if err != nil {
			return err
		}
		files.Store = store
	}
	authSvc := auth.NewService(cfg, pool, log)
	authSvc.SetMailer(mailer, cfg.SMTPHost != "")
	if graph != nil {
		authSvc.SetGroupResolver(graph)
	}
	if len(cfg.OIDCProviders) == 0 && !cfg.LocalAccounts && !cfg.DevMode {
		log.Warn("no way to sign in: set PROWIKI_OIDC_PROVIDERS or PROWIKI_LOCAL_ACCOUNTS=true")
	}
	if cfg.LocalAccounts && cfg.BootstrapAdminEmail == "" && !cfg.DevMode {
		var admins int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE global_role = 'admin'`).Scan(&admins); err == nil && admins == 0 {
			log.Warn("local accounts are on but there is no admin; set PROWIKI_BOOTSTRAP_ADMIN_EMAIL to create one")
		}
	}
	if link, err := authSvc.BootstrapAdmin(ctx); err != nil {
		return fmt.Errorf("bootstrap admin: %w", err)
	} else if link != "" {
		log.Warn("the bootstrap admin has no password yet; open this one-time link within 24 hours to set it",
			"email", cfg.BootstrapAdminEmail, "link", link)
	}

	srv := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: server.New(server.Deps{
			Log:      log,
			DB:       pool,
			Pool:     pool,
			Auth:     authSvc,
			Frontend: web.Handler(),
			Version:  version,

			MembersCanCreateSpaces: cfg.MembersCanCreateSpaces,
			BaseURL:                cfg.BaseURL,
			EmailEnabled:           cfg.SMTPHost != "",
			Attachments:            files,
			LocalAccounts:          cfg.LocalAccounts,
			Mailer:                 mailer,
			WebhookAllowPrivate:    cfg.WebhookAllowPrivate,
			DefaultRole:            cfg.DefaultRole,
			GraphSync:              graph,
			Trackers:               issueSync,
			AIKeys:                 ai.Keys{Anthropic: cfg.AnthropicAPIKey, OpenAI: cfg.OpenAIAPIKey, AzureOpenAI: cfg.AzureOpenAIAPIKey},
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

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
// removal of expired sessions and login states.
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
		hourly(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
