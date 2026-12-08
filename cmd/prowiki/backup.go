package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/clbi/prowiki/internal/backup"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/storage"
	"github.com/clbi/prowiki/internal/sysconfig"
)

const backupUsage = `usage:
  prowiki backup run
  prowiki backup list
  prowiki backup restore --from <folder or file> [--replace] [--files-to-db]
  prowiki backup restore --name <backup name> [--replace] [--files-to-db]

run makes a backup now with the backup settings in effect. restore reads a
backup from a folder holding its parts (part-00001.age ... and index.json,
as downloaded from the storage) or from the backup storage by name, and
loads it into the database in PROWIKI_DATABASE_URL. The passphrase is read
from PROWIKI_BACKUP_PASSPHRASE, or asked for. Restore into an empty
database with the same PROWIKI_SECRET_KEY as the backed-up server, or saved
passwords and keys cannot be read. See docs/backup.md.
`

// backupCommand makes, lists and restores encrypted backups.
func backupCommand(args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, backupUsage)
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

	switch args[0] {
	case "run", "list":
		system, err := sysconfig.New(cfg, os.Getenv, pool, log)
		if err != nil {
			return err
		}
		if err := system.Load(ctx); err != nil {
			return fmt.Errorf("load system settings: %w", err)
		}
		svc := &backup.Service{Pool: pool, Files: &storage.Files{Sys: system, Log: log}, Sys: system, Log: log, Version: version}
		if args[0] == "list" {
			return backupList(ctx, os.Stdout, svc)
		}
		fmt.Printf("backing up to %s ...\n", system.Current().Backup.Target)
		run, err := svc.RunNow(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("done: %s, %s in %d parts, %d files", run.Name, bytesText(run.Size), run.Parts, run.Files)
		if run.Missing > 0 {
			fmt.Printf(", %d attachments could not be read", run.Missing)
		}
		fmt.Println()
		return nil
	case "restore":
		fs := flag.NewFlagSet("restore", flag.ContinueOnError)
		from := fs.String("from", "", "folder with the backup's parts, or one file with the parts joined")
		name := fs.String("name", "", "name of a backup in the backup storage, such as prowiki-20261208-020000-a1b2c3")
		replace := fs.Bool("replace", false, "overwrite a database that already has data")
		toDB := fs.Bool("files-to-db", false, "keep restored attachments in the database instead of their storage")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if (*from == "") == (*name == "") {
			return errors.New("give either --from <folder or file> or --name <backup name>")
		}
		var open func() (io.ReadCloser, error)
		if *from != "" {
			open = func() (io.ReadCloser, error) { return backup.Open(*from) }
		} else {
			// The backup storage's settings come from the environment and
			// whatever the database holds now.
			system, err := sysconfig.New(cfg, os.Getenv, pool, log)
			if err != nil {
				return err
			}
			if err := system.Load(ctx); err != nil {
				log.Warn("could not load system settings; using the environment", "error", err)
			}
			target := system.Current().Backup.Target
			if target == "" {
				return errors.New("no backup storage is set up; set PROWIKI_BACKUP_TARGET and the storage's settings, or download the backup and use --from")
			}
			st, serr := (&storage.Files{Sys: system, Log: log}).Store(target)
			if serr != nil {
				return serr
			}
			open = func() (io.ReadCloser, error) { return backup.OpenStore(ctx, st, *name) }
		}
		pass := cfg.BackupPassphrase
		if pass == "" {
			if pass, err = askPassphrase(); err != nil {
				return err
			}
		}
		start := time.Now()
		rep, err := backup.RestoreDatabase(ctx, pool, open, backup.RestoreOptions{
			Schema: cfg.DatabaseSchema, Passphrase: pass, Replace: *replace, FilesToDB: *toDB, Log: log,
			Progress: func(msg string) { fmt.Println(msg) },
			Storage: func(ctx context.Context, q identity.DB) (*storage.Files, error) {
				sys, err := sysconfig.New(cfg, os.Getenv, q, log)
				if err != nil {
					return nil, err
				}
				if err := sys.Load(ctx); err != nil {
					return nil, err
				}
				return &storage.Files{Sys: sys, Log: log}, nil
			},
		})
		if err != nil {
			return err
		}
		fmt.Printf("restored the backup from %s (ProWiki %s) in %s: %d tables, %d rows, %d files (%d to their storage, %d to the database)\n",
			rep.Manifest.CreatedAt.Format(time.RFC3339), rep.Manifest.AppVersion, time.Since(start).Round(time.Second),
			rep.Summary.Tables, rep.Summary.Rows, rep.Summary.Files, rep.ToStorage, rep.ToDB)
		if rep.Summary.Missing > 0 {
			fmt.Printf("%d attachments could not be read when the backup was made and are not restored\n", rep.Summary.Missing)
		}
		fmt.Printf("the database is at migration %d; start ProWiki as usual\n", rep.Migrated)
		return nil
	}
	fmt.Fprint(os.Stderr, backupUsage)
	return fmt.Errorf("unknown command %q", args[0])
}

func backupList(ctx context.Context, w io.Writer, svc *backup.Service) error {
	runs, err := svc.List(ctx, 50)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tSTATE\tTARGET\tSIZE\tFILES\tSTARTED")
	for _, r := range runs {
		state := r.State
		if r.DeletedAt != nil {
			state += " (deleted)"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%s\n", r.Name, state, r.Target, bytesText(r.Size), r.Files, r.StartedAt.Format(time.RFC3339))
	}
	return tw.Flush()
}

func bytesText(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// askPassphrase reads the passphrase from the terminal or standard input.
func askPassphrase() (string, error) {
	fmt.Fprint(os.Stderr, "backup passphrase: ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	pass := strings.TrimRight(line, "\r\n")
	if pass == "" {
		return "", errors.New("no passphrase given; set PROWIKI_BACKUP_PASSPHRASE")
	}
	return pass, nil
}
