package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/storage"
	"github.com/clbi/prowiki/internal/sysconfig"
)

const storageUsage = `usage:
  prowiki storage status
  prowiki storage migrate --from <backend> --to <backend>

Backends: db, local, s3, sharepoint. The backends' settings come from the
environment and the system settings, as for the server.
`

// storageCommand shows where attachments are kept and moves them between
// backends in the foreground, such as before turning a backend off.
func storageCommand(args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, storageUsage)
		return errors.New("missing command")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := newLogger(cfg)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := db.Open(ctx, cfg.DatabaseURL, cfg.DatabaseSchema)
	if err != nil {
		return err
	}
	defer pool.Close()
	system, err := sysconfig.New(cfg, os.Getenv, pool, log)
	if err != nil {
		return err
	}
	if err := system.Load(ctx); err != nil {
		return fmt.Errorf("load system settings: %w", err)
	}
	files := &storage.Files{Sys: system, Log: log}

	switch args[0] {
	case "status":
		return storageStatus(ctx, os.Stdout, pool, system.Current())
	case "migrate":
		fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
		from := fs.String("from", "", "backend to move files out of")
		to := fs.String("to", "", "backend to move files into (default: where new files go)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *to == "" {
			*to = system.Current().Storage()
		}
		if !attachments.ValidBackend(*from) || !attachments.ValidBackend(*to) || *from == *to {
			return errors.New("give two different backends with --from and --to: db, local, s3 or sharepoint")
		}
		moved, failed, err := files.Migrate(ctx, pool, *from, *to, func(r attachments.MigrateResult) {
			if r.LastError != "" {
				fmt.Fprintln(os.Stderr, "failed:", r.LastError)
			}
			fmt.Printf("moved %d, failed %d\n", r.Moved, r.Failed)
		})
		fmt.Printf("done: %d files moved from %s to %s, %d failed\n", moved, *from, *to, failed)
		if err == nil && failed > 0 {
			err = fmt.Errorf("%d files could not be moved; run the command again to retry them", failed)
		}
		return err
	}
	fmt.Fprint(os.Stderr, storageUsage)
	return fmt.Errorf("unknown command %q", args[0])
}

func storageStatus(ctx context.Context, w io.Writer, pool *pgxpool.Pool, v sysconfig.Values) error {
	counts, err := attachments.Counts(ctx, pool)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "new files go to: %s\n", v.Storage())
	for _, b := range attachments.Backends {
		fmt.Fprintf(w, "%-11s %d files\n", b, counts[b])
	}
	return nil
}
