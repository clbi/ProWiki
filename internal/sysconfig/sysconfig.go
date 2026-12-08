// Package sysconfig holds the system settings that superadmins change in the
// app, such as email delivery and sign-in defaults. Each setting has a value
// from the environment (or its default) and may be overridden in the
// database. A setting whose environment variable is set is locked: the
// environment always wins, so an installation configured with variables
// behaves as before and cannot be changed from the UI. Passwords and API
// keys are stored encrypted with PROWIKI_SECRET_KEY.
package sysconfig

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/notify"
	"github.com/clbi/prowiki/internal/secretbox"
)

// Key is the app_settings key of the system settings.
const Key = "system"

// SMTP configures notification email. An empty Host turns email off.
type SMTP struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"-"`
	From     string `json:"from"`
	// TLS is starttls, tls or none.
	TLS string `json:"tls"`
}

// S3 stores attachment content in an S3-compatible bucket. An empty Bucket
// keeps new attachments in Postgres.
type S3 struct {
	Bucket          string `json:"bucket"`
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	AccessKeyID     string `json:"accessKeyId"`
	SecretAccessKey string `json:"-"`
	PathStyle       bool   `json:"pathStyle"`
	Prefix          string `json:"prefix"`
}

// LocalStorage keeps attachment content in a folder on the server.
type LocalStorage struct {
	// Dir is an absolute path; empty means the backend is not configured.
	Dir string `json:"dir"`
}

// SharePoint keeps attachment content in a SharePoint or OneDrive document
// library through Microsoft Graph. The app credentials are its own or, with
// ProviderID, those of an Entra identity provider.
type SharePoint struct {
	SiteURL      string `json:"siteUrl"`
	Library      string `json:"library"`
	DriveID      string `json:"driveId"`
	Folder       string `json:"folder"`
	ProviderID   string `json:"providerId"`
	TenantID     string `json:"tenantId"`
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"-"`
}

// Configured reports whether a library is set.
func (sp SharePoint) Configured() bool { return sp.SiteURL != "" || sp.DriveID != "" }

// Values are the system settings in effect.
type Values struct {
	// AppName replaces ProWiki as the name shown in the app; see Name.
	AppName string `json:"appName"`
	// AccentColor replaces the default petrol accent, as #rrggbb; see Accent.
	AccentColor string `json:"accentColor"`
	// Logo is a custom logo image as a data URL; empty shows the default.
	Logo string `json:"-"`

	// DefaultRole is the global role of users created at first sign-in or
	// by SCIM: member or guest.
	DefaultRole string `json:"defaultRole"`
	// MembersCanCreateSpaces lets users with the member role create spaces.
	MembersCanCreateSpaces bool `json:"membersCanCreateSpaces"`
	// DisabledSpaceTypes are space type keys that only superadmins may
	// create. Existing spaces of these types keep working.
	DisabledSpaceTypes []string `json:"disabledSpaceTypes"`
	// SessionTTLMinutes is how long a browser session lasts without activity.
	SessionTTLMinutes int `json:"sessionTtlMinutes"`
	// AttachmentMaxMB is the largest accepted attachment.
	AttachmentMaxMB int `json:"attachmentMaxMb"`
	// DigestHour is the hour of day (server time zone) for daily digests.
	DigestHour int  `json:"digestHour"`
	SMTP       SMTP `json:"smtp"`
	// AttachmentStorage is the backend new attachments go to; see Storage.
	AttachmentStorage string `json:"attachmentStorage"`
	// S3, LocalStorage and SharePoint configure the backends. A backend
	// keeps its settings while it holds files, even when new files go
	// elsewhere.
	S3           S3           `json:"s3"`
	LocalStorage LocalStorage `json:"localStorage"`
	SharePoint   SharePoint   `json:"sharepoint"`
	// Backup configures encrypted backups to one of the storage backends.
	Backup Backup `json:"backup"`

	// LocalAccounts allows email and password sign-in.
	LocalAccounts bool `json:"localAccounts"`

	// Security alerts: superadmins are alerted when one address causes
	// SecurityAlertThreshold suspicious events (0 = off) within
	// SecurityAlertWindowMinutes; with SecurityAutoBlock the address is
	// also blocked for SecurityBlockMinutes.
	SecurityAlertThreshold     int  `json:"securityAlertThreshold"`
	SecurityAlertWindowMinutes int  `json:"securityAlertWindowMinutes"`
	SecurityAutoBlock          bool `json:"securityAutoBlock"`
	SecurityBlockMinutes       int  `json:"securityBlockMinutes"`
	// Providers are the OIDC identity providers, from the environment first.
	Providers []Provider `json:"-"`

	// API keys of the assistant's model providers.
	AnthropicAPIKey   string `json:"-"`
	OpenAIAPIKey      string `json:"-"`
	AzureOpenAIAPIKey string `json:"-"`
}

// Provider is an OIDC identity provider and where it is configured.
type Provider struct {
	config.OIDCProvider
	// FromEnv marks providers set with PROWIKI_OIDC_* variables, which
	// cannot be changed in the app.
	FromEnv bool
}

// Provider returns the provider with the id.
func (v Values) Provider(id string) (Provider, bool) {
	for _, p := range v.Providers {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// Storage is the backend new attachments go to: the saved choice, or S3
// when only a bucket is set (as before the choice existed), or Postgres.
func (v Values) Storage() string {
	switch {
	case v.AttachmentStorage != "":
		return v.AttachmentStorage
	case v.S3.Bucket != "":
		return "s3"
	}
	return "db"
}

// SharePointCredentials returns the app credentials for the SharePoint
// backend: those of the Entra provider it names, or its own.
func (v Values) SharePointCredentials() (tenantID, clientID, secret string, err error) {
	sp := v.SharePoint
	if sp.ProviderID != "" {
		p, ok := v.Provider(sp.ProviderID)
		if !ok {
			return "", "", "", invalid("the identity provider %s does not exist", sp.ProviderID)
		}
		if p.TenantID == "" || p.ClientSecret == "" {
			return "", "", "", invalid("the identity provider %s needs a tenant id and client secret to reach SharePoint", sp.ProviderID)
		}
		return p.TenantID, p.ClientID, p.ClientSecret, nil
	}
	if sp.TenantID == "" || sp.ClientID == "" || sp.ClientSecret == "" {
		return "", "", "", invalid("enter the tenant id, client id and client secret for SharePoint, or pick an Entra identity provider")
	}
	return sp.TenantID, sp.ClientID, sp.ClientSecret, nil
}

// StorageProblem explains why new attachments cannot go to the chosen
// backend, or returns nil.
func (v Values) StorageProblem() error {
	switch v.Storage() {
	case "db":
	case "s3":
		if v.S3.Bucket == "" {
			return invalid("set up the S3 bucket before storing files in it")
		}
	case "local":
		if v.LocalStorage.Dir == "" {
			return invalid("set the folder before storing files on the server's disk")
		}
	case "sharepoint":
		if !v.SharePoint.Configured() {
			return invalid("set up the SharePoint library before storing files in it")
		}
		if _, _, _, err := v.SharePointCredentials(); err != nil {
			return err
		}
	default:
		return invalid("attachment storage must be db, local, s3 or sharepoint")
	}
	return nil
}

// EmailEnabled reports whether notification email can be sent.
func (v Values) EmailEnabled() bool { return v.SMTP.Host != "" }

// SessionTTL is SessionTTLMinutes as a duration.
func (v Values) SessionTTL() time.Duration { return time.Duration(v.SessionTTLMinutes) * time.Minute }

// AttachmentMaxBytes is AttachmentMaxMB in bytes.
func (v Values) AttachmentMaxBytes() int64 { return int64(v.AttachmentMaxMB) << 20 }

func providerSecret(id string) string { return "oidc:" + id }

type storedProvider struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Name        string   `json:"name"`
	Issuer      string   `json:"issuer"`
	ClientID    string   `json:"clientId"`
	GroupsClaim string   `json:"groupsClaim"`
	Scopes      []string `json:"scopes"`
	TenantID    string   `json:"tenantId,omitempty"`
	GraphSync   bool     `json:"graphSync,omitempty"`
	// TrustEmail is nil for providers saved before it existed, which get
	// the default for their type.
	TrustEmail *bool `json:"trustEmail,omitempty"`
}

func (p storedProvider) config(secret string) config.OIDCProvider {
	trust := config.DefaultTrustEmail(p.Type)
	if p.TrustEmail != nil {
		trust = *p.TrustEmail
	}
	return config.OIDCProvider{ID: p.ID, Type: p.Type, Name: p.Name, Issuer: p.Issuer, ClientID: p.ClientID, ClientSecret: secret,
		GroupsClaim: p.GroupsClaim, Scopes: p.Scopes, TenantID: p.TenantID, GraphSync: p.GraphSync, TrustEmail: trust}
}

func storeProvider(c config.OIDCProvider) storedProvider {
	trust := c.TrustEmail
	return storedProvider{ID: c.ID, Type: c.Type, Name: c.Name, Issuer: c.Issuer, ClientID: c.ClientID, GroupsClaim: c.GroupsClaim,
		Scopes: c.Scopes, TenantID: c.TenantID, GraphSync: c.GraphSync, TrustEmail: &trust}
}

// Store keeps the settings in effect. It is safe for concurrent use.
type Store struct {
	db     identity.DB
	box    secretbox.Box
	log    *slog.Logger
	env    Values
	locked map[string]bool

	checks []func(context.Context, identity.DB, Patch) error

	mu     sync.Mutex // serializes Update and Load
	cur    atomic.Pointer[Values]
	stored stored
}

// New returns a store with the environment's values; call Load to apply
// what is saved in the database. It fails when an environment variable of
// a setting has an invalid value.
func New(cfg config.Config, getenv func(string) string, db identity.DB, log *slog.Logger) (*Store, error) {
	s := &Store{db: db, box: secretbox.New(cfg.SecretKey), log: log, locked: map[string]bool{}, env: FromConfig(cfg)}
	if err := envValues(getenv, &s.env); err != nil {
		return nil, err
	}
	for _, d := range settings {
		for _, v := range d.env {
			if strings.TrimSpace(getenv(v)) != "" {
				s.locked[d.name] = true
			}
		}
	}
	v := s.env
	s.cur.Store(&v)
	return s, nil
}

// Static returns a store that always has v, for tests and tools.
func Static(v Values) *Store {
	s := &Store{locked: map[string]bool{}, env: v}
	s.cur.Store(&v)
	return s
}

// FromConfig takes the values that package config reads from the
// environment: structured settings and those other packages also use at
// start. Plain settings read their own variable (see fromEnv in
// settings.go).
func FromConfig(cfg config.Config) Values {
	v := Values{
		DefaultRole:       cfg.DefaultRole,
		SessionTTLMinutes: int(cfg.SessionTTL / time.Minute),
		LocalAccounts:     cfg.LocalAccounts,
		Providers:         envProviders(cfg.OIDCProviders),
		SMTP: SMTP{Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword,
			From: cfg.SMTPFrom, TLS: cfg.SMTPTLS},
		S3: S3{Bucket: cfg.S3Bucket, Endpoint: cfg.S3Endpoint, Region: cfg.S3Region, AccessKeyID: cfg.S3AccessKeyID,
			SecretAccessKey: cfg.S3SecretAccessKey, PathStyle: cfg.S3PathStyle, Prefix: cfg.S3Prefix},
		LocalStorage: LocalStorage{Dir: cfg.StorageDir},
		SharePoint: SharePoint{SiteURL: cfg.SharePointSiteURL, Library: cfg.SharePointLibrary, DriveID: cfg.SharePointDriveID,
			Folder: cfg.SharePointFolder, ProviderID: cfg.SharePointProvider, TenantID: cfg.SharePointTenantID,
			ClientID: cfg.SharePointClientID, ClientSecret: cfg.SharePointClientSecret},
		Backup: Backup{Target: cfg.BackupTarget, Schedule: cfg.BackupSchedule, Hour: cfg.BackupHour, Keep: cfg.BackupKeep,
			Passphrase: cfg.BackupPassphrase},
		AnthropicAPIKey:   cfg.AnthropicAPIKey,
		OpenAIAPIKey:      cfg.OpenAIAPIKey,
		AzureOpenAIAPIKey: cfg.AzureOpenAIAPIKey,
	}
	if len(cfg.Logo) > 0 {
		v.Logo = LogoDataURL(cfg.LogoType, cfg.Logo)
	}
	return v
}

func envProviders(list []config.OIDCProvider) []Provider {
	out := make([]Provider, 0, len(list))
	for _, p := range list {
		out = append(out, Provider{OIDCProvider: p, FromEnv: true})
	}
	return out
}

// Current returns the settings in effect.
func (s *Store) Current() Values { return *s.cur.Load() }

// Locked reports whether an environment variable fixes the setting.
func (s *Store) Locked(name string) bool { return s.locked[name] }

// SecretsEnabled reports whether passwords and API keys can be saved.
func (s *Store) SecretsEnabled() bool { return s.box.Enabled() }

// Load reads the saved settings and puts them in effect.
func (s *Store) Load(ctx context.Context) error {
	if s.db == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.read(ctx, s.db)
	if err != nil {
		return err
	}
	return s.apply(st)
}

func (s *Store) read(ctx context.Context, db identity.DB) (stored, error) {
	var st stored
	var raw []byte
	err := db.QueryRow(ctx, `SELECT value FROM app_settings WHERE key = $1`, Key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	return st, json.Unmarshal(raw, &st)
}

// apply computes the values in effect from the environment and st.
func (s *Store) apply(st stored) error {
	v := s.env
	var errs []error
	secret := func(name string) (string, bool) {
		sealed, ok := st.Secrets[name]
		if !ok {
			return "", false
		}
		plain, err := s.box.Open(sealed, []byte(Key+":"+name))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			return "", false
		}
		return string(plain), true
	}
	// Providers come first: whether password sign-in is on by default
	// depends on them.
	v.Providers = append([]Provider(nil), s.env.Providers...)
	for _, sp := range st.Providers {
		if _, taken := s.env.Provider(sp.ID); taken {
			continue // the environment wins
		}
		clientSecret, _ := secret(providerSecret(sp.ID))
		v.Providers = append(v.Providers, Provider{OIDCProvider: sp.config(clientSecret)})
	}
	for _, d := range settings {
		if s.locked[d.name] {
			continue
		}
		if err := d.apply(&v, st.Settings[d.name], secret); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", d.name, err))
		}
	}
	s.stored = st
	s.cur.Store(&v)
	return errors.Join(errs...)
}

// SMTPPatch changes the email settings. A nil Password keeps the saved one
// and an empty one removes it.
type SMTPPatch struct {
	Host     string  `json:"host"`
	Port     int     `json:"port"`
	Username string  `json:"username"`
	Password *string `json:"password"`
	From     string  `json:"from"`
	TLS      string  `json:"tls"`
}

// S3Patch changes the attachment storage. An empty bucket keeps new
// attachments in Postgres. A nil SecretAccessKey keeps the saved one.
type S3Patch struct {
	Bucket          string  `json:"bucket"`
	Endpoint        string  `json:"endpoint"`
	Region          string  `json:"region"`
	AccessKeyID     string  `json:"accessKeyId"`
	SecretAccessKey *string `json:"secretAccessKey"`
	PathStyle       bool    `json:"pathStyle"`
	Prefix          string  `json:"prefix"`
}

// ErrInvalid wraps validation errors; the message is safe to show.
var ErrInvalid = errors.New("invalid settings")

// Message returns the part of a validation error to show a person,
// without the ErrInvalid prefix.
func Message(err error) string {
	return strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": ")
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
}

// Update validates and saves p, records it in the audit log and puts it in
// effect. ctx must carry the audit actor.
//
// Checks added with Check run first, so rules that belong to other
// packages hold for every caller.
func (s *Store) Update(ctx context.Context, db identity.DB, p Patch, userID string) (Values, error) {
	for _, check := range s.checks {
		if err := check(ctx, db, p); err != nil {
			return Values{}, err
		}
	}
	return s.mutate(ctx, db, userID, func(st *stored) error { return s.patch(st, p) })
}

// Check adds a rule that every Update must pass, for settings whose valid
// values another package knows, such as the space types or whether a
// storage backend still holds files. Call it before serving requests.
func (s *Store) Check(check func(ctx context.Context, db identity.DB, p Patch) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.checks = append(s.checks, check)
}

// ProviderInput adds or changes an identity provider in the app. A nil
// ClientSecret keeps the saved one.
type ProviderInput struct {
	ID           string   `json:"id"`
	Type         string   `json:"type"`
	Name         string   `json:"name"`
	Issuer       string   `json:"issuer"`
	TenantID     string   `json:"tenantId"`
	ClientID     string   `json:"clientId"`
	ClientSecret *string  `json:"clientSecret"`
	GroupsClaim  string   `json:"groupsClaim"`
	Scopes       []string `json:"scopes"`
	GraphSync    bool     `json:"graphSync"`
	// TrustEmail nil uses the default for the type (true for Entra).
	TrustEmail *bool `json:"trustEmail"`
}

// SaveProvider adds or replaces an identity provider set in the app.
func (s *Store) SaveProvider(ctx context.Context, db identity.DB, in ProviderInput, userID string) (Values, error) {
	return s.mutate(ctx, db, userID, func(st *stored) error {
		in.ID = strings.TrimSpace(strings.ToLower(in.ID))
		if _, ok := s.env.Provider(in.ID); ok {
			return invalid("the provider %s is set by environment variables", in.ID)
		}
		c := config.OIDCProvider{ID: in.ID, Type: in.Type, Name: in.Name, Issuer: in.Issuer, TenantID: in.TenantID, ClientID: in.ClientID,
			GroupsClaim: in.GroupsClaim, GraphSync: in.GraphSync, TrustEmail: config.DefaultTrustEmail(in.Type)}
		if in.TrustEmail != nil {
			c.TrustEmail = *in.TrustEmail
		}
		for _, sc := range in.Scopes {
			if sc = strings.TrimSpace(sc); sc != "" {
				c.Scopes = append(c.Scopes, sc)
			}
		}
		idx := -1
		for i, sp := range st.Providers {
			if sp.ID == in.ID {
				idx = i
			}
		}
		switch {
		case in.ClientSecret != nil:
			c.ClientSecret = strings.TrimSpace(*in.ClientSecret)
		case idx >= 0:
			if cur, ok := s.Current().Provider(in.ID); ok {
				c.ClientSecret = cur.ClientSecret
			}
		}
		c, err := config.NormalizeProvider(c)
		if err != nil {
			return invalid("%s", err.Error())
		}
		if st.Secrets == nil {
			st.Secrets = map[string][]byte{}
		}
		if err := s.setSecret(st, providerSecret(c.ID), &c.ClientSecret); err != nil {
			return err
		}
		// Adding the first provider must not turn password sign-in off by
		// default, or the superadmin could lock themselves out.
		if _, saved := st.Settings[LocalAccounts]; !saved && !s.locked[LocalAccounts] {
			st.set(LocalAccounts, s.Current().LocalAccounts)
		}
		if idx >= 0 {
			st.Providers[idx] = storeProvider(c)
		} else {
			st.Providers = append(st.Providers, storeProvider(c))
		}
		return nil
	})
}

// DeleteProvider removes an identity provider set in the app.
func (s *Store) DeleteProvider(ctx context.Context, db identity.DB, id, userID string) (Values, error) {
	return s.mutate(ctx, db, userID, func(st *stored) error {
		if _, ok := s.env.Provider(id); ok {
			return invalid("the provider %s is set by environment variables", id)
		}
		out := st.Providers[:0]
		found := false
		for _, sp := range st.Providers {
			if sp.ID == id {
				found = true
				continue
			}
			out = append(out, sp)
		}
		if !found {
			return ErrNotFound
		}
		st.Providers = out
		delete(st.Secrets, providerSecret(id))
		return nil
	})
}

// ErrNotFound is returned for an unknown identity provider.
var ErrNotFound = errors.New("not found")

// mutate changes the saved settings with fn, checks that someone can still
// sign in, saves, audits and applies them.
func (s *Store) mutate(ctx context.Context, db identity.DB, userID string, fn func(*stored) error) (Values, error) {
	if s.db == nil {
		return Values{}, errors.New("sysconfig: static store")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.read(ctx, db)
	if err != nil {
		return Values{}, err
	}
	before := s.publicStored(st)
	if err := fn(&st); err != nil {
		return Values{}, err
	}
	if len(st.Secrets) == 0 {
		st.Secrets = nil
	}
	if len(st.Providers) == 0 {
		st.Providers = nil
	}
	prev := s.stored
	// A change may not break attachment storage or backups (such as by
	// removing the storage they go to); settings that were broken before
	// (such as by environment variables) do not block other changes.
	guards := []func(Values) error{Values.StorageProblem, Values.BackupProblem}
	brokenBefore := make([]bool, len(guards))
	for i, problem := range guards {
		brokenBefore[i] = problem(s.Current()) != nil
	}
	if err := s.apply(st); err != nil && s.log != nil {
		// A secret saved under another PROWIKI_SECRET_KEY cannot be read;
		// that must not block fixing the settings.
		s.log.Warn("could not decrypt a saved secret", "error", err)
	}
	if v := s.Current(); !v.LocalAccounts && len(v.Providers) == 0 {
		_ = s.apply(prev)
		return Values{}, invalid("add an identity provider before turning password sign-in off, so people can still sign in")
	}
	for i, problem := range guards {
		if err := problem(s.Current()); err != nil && !brokenBefore[i] {
			_ = s.apply(prev)
			return Values{}, err
		}
	}
	raw, err := json.Marshal(st)
	if err == nil {
		_, err = db.Exec(ctx, `
			INSERT INTO app_settings (key, value, updated_by) VALUES ($1, $2, NULLIF($3, '')::uuid)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			Key, raw, userID)
	}
	if err == nil {
		err = audit.Record(ctx, db, audit.Entry{Action: "settings.update", ObjectType: "settings", ObjectID: Key,
			Before: before, After: s.publicStored(st)})
	}
	if err != nil {
		_ = s.apply(prev)
		return Values{}, err
	}
	return s.Current(), nil
}

// publicStored is st without secret values, for the audit log.
func (s *Store) publicStored(st stored) map[string]any {
	raw, _ := json.Marshal(st)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	if len(st.Secrets) > 0 {
		names := map[string]bool{}
		for k := range st.Secrets {
			names[k] = true
		}
		out["secrets"] = names
	}
	// The logo image is too large for the audit log; its hash shows a change.
	if raw, ok := st.Settings[Logo]; ok {
		var dataURL string
		_ = json.Unmarshal(raw, &dataURL)
		out[Logo] = "sha256:" + logoHash(dataURL)
	}
	return out
}

func (s *Store) patch(st *stored, p Patch) error {
	if st.Secrets == nil {
		st.Secrets = map[string][]byte{}
	}
	for _, name := range p.Reset {
		d, ok := lookup(name)
		if !ok {
			return invalid("unknown setting %q", name)
		}
		delete(st.Settings, name)
		for _, sec := range d.secrets {
			delete(st.Secrets, sec)
		}
	}
	var errs []error
	for _, name := range Names() {
		if _, ok := p.Values[name]; ok && s.locked[name] {
			errs = append(errs, invalid("%s is set by the environment variable %s", name, EnvVar(name)))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	for _, d := range settings {
		if raw, ok := p.Values[d.name]; ok {
			if err := d.patch(s, st, raw); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) setSecret(st *stored, name string, v *string) error {
	switch {
	case v == nil:
		return nil
	case *v == "":
		delete(st.Secrets, name)
		return nil
	case !s.box.Enabled():
		return invalid("set PROWIKI_SECRET_KEY on the server to save passwords and API keys")
	}
	sealed, err := s.box.Seal([]byte(*v), []byte(Key+":"+name))
	if err != nil {
		return err
	}
	st.Secrets[name] = sealed
	return nil
}

// LocalStoragePatch changes the local folder; an empty Dir removes it.
type LocalStoragePatch struct {
	Dir string `json:"dir"`
}

func validLocal(p LocalStoragePatch) (LocalStorage, error) {
	m := LocalStorage{Dir: strings.TrimSpace(p.Dir)}
	if m.Dir != "" && !strings.HasPrefix(m.Dir, "/") && !(len(m.Dir) > 2 && m.Dir[1] == ':') {
		return m, invalid("the folder must be an absolute path, such as /data/prowiki")
	}
	return m, nil
}

// SharePointPatch changes the SharePoint library. An empty SiteURL and
// DriveID remove it. A nil ClientSecret keeps the saved one.
type SharePointPatch struct {
	SiteURL      string  `json:"siteUrl"`
	Library      string  `json:"library"`
	DriveID      string  `json:"driveId"`
	Folder       string  `json:"folder"`
	ProviderID   string  `json:"providerId"`
	TenantID     string  `json:"tenantId"`
	ClientID     string  `json:"clientId"`
	ClientSecret *string `json:"clientSecret"`
}

// ValidSharePoint checks and tidies a SharePoint patch.
func ValidSharePoint(p SharePointPatch) (SharePoint, error) {
	m := SharePoint{SiteURL: strings.TrimRight(strings.TrimSpace(p.SiteURL), "/"), Library: strings.TrimSpace(p.Library),
		DriveID: strings.TrimSpace(p.DriveID), Folder: strings.Trim(strings.TrimSpace(p.Folder), "/"),
		ProviderID: strings.TrimSpace(p.ProviderID), TenantID: strings.TrimSpace(p.TenantID), ClientID: strings.TrimSpace(p.ClientID)}
	if !m.Configured() {
		return SharePoint{}, nil
	}
	if m.DriveID == "" {
		u, err := url.Parse(m.SiteURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" {
			return m, invalid("the site URL must be an https URL, such as https://contoso.sharepoint.com/sites/ProWiki")
		}
	}
	if strings.Contains(m.Folder, "..") || strings.ContainsAny(m.Folder, `\:*?"<>|#%`) {
		return m, invalid("the folder name contains characters SharePoint does not allow")
	}
	if m.ProviderID != "" {
		m.TenantID, m.ClientID = "", ""
	} else if m.TenantID == "" || m.ClientID == "" {
		return m, invalid("enter the tenant id and client id, or pick an Entra identity provider")
	}
	return m, nil
}

// ValidS3 checks S3 settings and fills in the default region and endpoint.
func ValidS3(p S3Patch) (S3, error) {
	m := S3{Bucket: strings.TrimSpace(p.Bucket), Endpoint: strings.TrimRight(strings.TrimSpace(p.Endpoint), "/"), Region: strings.TrimSpace(p.Region),
		AccessKeyID: strings.TrimSpace(p.AccessKeyID), PathStyle: p.PathStyle, Prefix: strings.TrimSpace(p.Prefix)}
	if m.Bucket == "" {
		return S3{}, nil
	}
	if m.Region == "" {
		m.Region = "us-east-1"
	}
	if m.Endpoint == "" {
		m.Endpoint = "https://s3." + m.Region + ".amazonaws.com"
	}
	if u, err := url.Parse(m.Endpoint); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return m, invalid("the S3 endpoint must be an http or https URL")
	}
	if m.AccessKeyID == "" {
		return m, invalid("enter the access key id")
	}
	return m, nil
}

func validSMTP(p SMTPPatch) (SMTP, error) {
	m := SMTP{Host: strings.TrimSpace(p.Host), Port: p.Port, Username: strings.TrimSpace(p.Username), From: strings.TrimSpace(p.From), TLS: p.TLS}
	if m.Host == "" {
		return SMTP{}, nil // email off
	}
	if strings.ContainsAny(m.Host, " /:") {
		return m, invalid("enter the SMTP server's host name without a port or scheme")
	}
	if m.TLS == "" {
		m.TLS = "starttls"
	}
	if m.TLS != "starttls" && m.TLS != "tls" && m.TLS != "none" {
		return m, invalid("TLS must be starttls, tls or none")
	}
	if m.Port == 0 {
		m.Port = 587
		if m.TLS == "tls" {
			m.Port = 465
		}
	}
	if m.Port < 1 || m.Port > 65535 {
		return m, invalid("the SMTP port must be 1 to 65535")
	}
	if _, err := mail.ParseAddress(m.From); err != nil {
		return m, invalid("enter a valid sender address")
	}
	return m, nil
}

// Send delivers email with the SMTP settings in effect, or logs it when
// email is off. Store is the mailer for notifications and password links.
func (s *Store) Send(ctx context.Context, to, subject, body string) error {
	m := s.Current().SMTP
	if m.Host == "" {
		if s.log != nil {
			s.log.Debug("email not sent: SMTP is not configured", "to", to, "subject", subject)
		}
		return nil
	}
	return notify.SMTP{Config: notify.SMTPConfig{Host: m.Host, Port: m.Port, Username: m.Username, Password: m.Password, From: m.From, TLS: m.TLS}}.
		Send(ctx, to, subject, body)
}
