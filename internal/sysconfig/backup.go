package sysconfig

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/config"
)

// BackupSetting is the name of the backup setting; backupPassphrase is
// the sealed passphrase it owns.
const (
	BackupSetting    = "backup"
	backupPassphrase = "backupPassphrase"
)

// MinBackupPassphrase is the shortest accepted backup passphrase, in
// characters (as the browser counts them for most text).
const MinBackupPassphrase = config.MinBackupPassphrase

// Backup configures encrypted backups of the database and every
// attachment.
type Backup struct {
	// Target is the storage backend backups go to: local, s3 or
	// sharepoint, with that backend's settings. Empty turns backups off.
	Target string `json:"target"`
	// Schedule is daily or a weekday, such as sunday.
	Schedule string `json:"schedule"`
	// Hour is the hour of day (UTC) a scheduled backup starts.
	Hour int `json:"hour"`
	// Keep is how many successful backups are kept; older ones are deleted.
	Keep int `json:"keep"`
	// Passphrase encrypts the backups. It is sealed and never returned.
	Passphrase string `json:"-"`
}

// WithDefaults fills in the default schedule and number to keep.
func (b Backup) WithDefaults() Backup {
	if b.Schedule == "" {
		b.Schedule = config.DefaultBackupSchedule
	}
	if b.Keep == 0 {
		b.Keep = config.DefaultBackupKeep
	}
	return b
}

// Weekly reports whether backups run on one weekday rather than daily.
func (b Backup) Weekly() bool { return b.Schedule != "" && b.Schedule != config.DefaultBackupSchedule }

// Enabled reports whether backups are on.
func (b Backup) Enabled() bool { return b.Target != "" }

// BackupPatch changes the backup settings. A nil Passphrase keeps the
// saved one.
type BackupPatch struct {
	Target     string  `json:"target"`
	Schedule   string  `json:"schedule"`
	Hour       int     `json:"hour"`
	Keep       int     `json:"keep"`
	Passphrase *string `json:"passphrase"`
}

func validBackup(p BackupPatch) (Backup, error) {
	m := Backup{Target: strings.TrimSpace(p.Target), Schedule: strings.ToLower(strings.TrimSpace(p.Schedule)), Hour: p.Hour, Keep: p.Keep}.WithDefaults()
	if !config.ValidBackupTarget(m.Target) {
		return m, invalid("backups go to local, s3 or sharepoint")
	}
	if !slices.Contains(config.BackupSchedules, m.Schedule) {
		return m, invalid("the backup schedule must be daily or a weekday")
	}
	if m.Hour < 0 || m.Hour > 23 {
		return m, invalid("the backup hour must be 0 to 23")
	}
	if m.Keep < 1 || m.Keep > 1000 {
		return m, invalid("keep 1 to 1000 backups")
	}
	if p.Passphrase != nil && *p.Passphrase != "" && utf8.RuneCountInString(*p.Passphrase) < MinBackupPassphrase {
		return m, invalid("the backup passphrase must be at least %d characters", MinBackupPassphrase)
	}
	return m, nil
}

func backupSetting() setting {
	return setting{
		// PROWIKI_BACKUP_TARGET alone locks the setting; the schedule, hour,
		// keep and passphrase variables go with it (config refuses them
		// without it). PROWIKI_BACKUP_PASSPHRASE on its own is only for
		// restoring and leaves the saved setting as it is.
		name: BackupSetting, env: []string{"PROWIKI_BACKUP_TARGET"}, secrets: []string{backupPassphrase},
		apply: func(v *Values, raw json.RawMessage, secret func(string) (string, bool)) error {
			if raw == nil {
				return nil
			}
			v.Backup = Backup{}
			if err := json.Unmarshal(raw, &v.Backup); err != nil {
				return err
			}
			v.Backup.Passphrase, _ = secret(backupPassphrase)
			return nil
		},
		patch: func(s *Store, st *stored, raw json.RawMessage) error {
			var p BackupPatch
			if err := json.Unmarshal(raw, &p); err != nil {
				return invalid("backup: %s", err.Error())
			}
			m, err := validBackup(p)
			if err != nil {
				return err
			}
			st.set(BackupSetting, m)
			if p.Passphrase != nil && *p.Passphrase == "" && m.Enabled() {
				return invalid("backups need a passphrase; turn backups off to remove it")
			}
			if err := s.setSecret(st, backupPassphrase, p.Passphrase); err != nil {
				return err
			}
			if _, ok := st.Secrets[backupPassphrase]; m.Enabled() && !ok {
				return invalid("enter a passphrase to encrypt the backups")
			}
			return nil
		},
	}
}

// BackupProblem explains why backups cannot run with these settings, or
// returns nil. It is nil when backups are off.
func (v Values) BackupProblem() error {
	b := v.Backup
	switch b.Target {
	case "":
		return nil
	case attachments.BackendS3:
		if v.S3.Bucket == "" {
			return invalid("set up the S3 bucket under attachment storage before sending backups to it")
		}
	case attachments.BackendLocal:
		if v.LocalStorage.Dir == "" {
			return invalid("set the server folder under attachment storage before sending backups to it")
		}
	case attachments.BackendSharePoint:
		if !v.SharePoint.Configured() {
			return invalid("set up the SharePoint library under attachment storage before sending backups to it")
		}
		if _, _, _, err := v.SharePointCredentials(); err != nil {
			return err
		}
	default:
		return invalid("backups go to local, s3 or sharepoint")
	}
	if b.Passphrase == "" {
		return invalid("enter a passphrase to encrypt the backups")
	}
	return nil
}
