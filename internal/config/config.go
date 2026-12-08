// Package config loads ProWiki configuration from environment variables.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/clbi/prowiki/internal/attachments"
)

// Config holds all runtime configuration.
type Config struct {
	// HTTPAddr is the listen address, for example ":8080".
	HTTPAddr string
	// BaseURL is the public URL of the installation, used for OIDC redirects and links.
	BaseURL string
	// DatabaseURL is a PostgreSQL connection string.
	DatabaseURL string
	// DatabaseSchema is the schema that holds ProWiki tables.
	DatabaseSchema string
	// MigrateOnStart applies pending migrations at startup.
	MigrateOnStart bool
	// LogLevel is debug, info, warn or error.
	LogLevel slog.Level
	// LogFormat is json or text.
	LogFormat string
	// ShutdownTimeout bounds graceful shutdown.
	ShutdownTimeout time.Duration
	// DevMode enables development helpers. Never enable in production.
	DevMode bool

	// OIDCProviders are the configured identity providers, in display order.
	OIDCProviders []OIDCProvider
	// BootstrapAdminEmail always gets the admin role when signing in.
	BootstrapAdminEmail string
	// LocalAccounts enables email and password sign-in with accounts stored
	// in ProWiki. On by default when no OIDC provider is configured.
	LocalAccounts bool
	// DefaultRole is the global role for users created at first login.
	DefaultRole string
	// SessionTTL is how long a browser session lasts without activity.
	SessionTTL time.Duration
	// MembersCanCreateSpaces lets users with the member role create spaces.
	MembersCanCreateSpaces bool
	// DisabledSpaceTypes are space types that only superadmins may create.
	DisabledSpaceTypes []string

	// AppName replaces ProWiki as the name shown in the app.
	AppName string
	// AccentColor replaces the default petrol accent, as #rrggbb.
	AccentColor string
	// Logo is a custom logo image read from PROWIKI_LOGO_FILE, of LogoType.
	Logo     []byte
	LogoType string

	// SMTP sends notification email; an empty host turns email off.
	SMTPHost     string
	SMTPPort     int
	SMTPUsername string
	SMTPPassword string
	SMTPFrom     string
	// SMTPTLS is starttls, tls or none.
	SMTPTLS string
	// DigestHour is the hour of day (server time zone) for daily digests.
	DigestHour int

	// WebhookAllowPrivate lets outbound webhooks reach private and loopback
	// addresses. Off by default so space admins cannot probe the network.
	WebhookAllowPrivate bool

	// AttachmentMaxBytes is the largest accepted attachment.
	AttachmentMaxBytes int64

	// Security alerts: superadmins are alerted when one address causes
	// SecurityAlertThreshold suspicious events (0 turns alerts off) within
	// SecurityAlertWindowMinutes; SecurityAutoBlock also blocks the address
	// for SecurityBlockMinutes.
	SecurityAlertThreshold     int
	SecurityAlertWindowMinutes int
	SecurityAutoBlock          bool
	SecurityBlockMinutes       int
	// S3 stores attachment content in a bucket; an empty bucket keeps it in Postgres.
	S3Endpoint        string
	S3Region          string
	S3Bucket          string
	S3AccessKeyID     string
	S3SecretAccessKey string
	S3PathStyle       bool
	S3Prefix          string
	// AttachmentStorage picks the backend for new files: db, local, s3 or
	// sharepoint. Empty means s3 when a bucket is set, otherwise db.
	AttachmentStorage string
	// StorageDir is the folder for the local backend.
	StorageDir string
	// SharePoint* configure a SharePoint or OneDrive document library.
	// SharePointProvider takes the app credentials from an Entra provider.
	SharePointSiteURL      string
	SharePointLibrary      string
	SharePointDriveID      string
	SharePointFolder       string
	SharePointTenantID     string
	SharePointClientID     string
	SharePointClientSecret string
	SharePointProvider     string

	// Backup* configure encrypted backups. BackupTarget is the storage
	// backend they go to (local, s3 or sharepoint); empty turns them off.
	// BackupSchedule is daily or a weekday such as sunday, BackupHour the
	// hour (UTC) they start and BackupKeep how many are kept.
	BackupTarget     string
	BackupSchedule   string
	BackupHour       int
	BackupKeep       int
	BackupPassphrase string

	// API keys for the assistant's model providers. Bedrock uses the AWS
	// credential chain instead.
	AnthropicAPIKey string
	// SecretKey encrypts stored access tokens, such as for issue sync.
	SecretKey         string
	OpenAIAPIKey      string
	AzureOpenAIAPIKey string
}

// OIDCProvider configures one OpenID Connect identity provider.
type OIDCProvider struct {
	ID           string // short id used in URLs, e.g. "entra"
	Type         string // entra, keycloak or generic
	Name         string // shown on the login page
	Issuer       string // issuer URL
	ClientID     string
	ClientSecret string
	GroupsClaim  string   // token claim holding group ids
	Scopes       []string // requested scopes
	// TenantID is the Entra directory id.
	TenantID string
	// GraphSync reads group members from Microsoft Graph (Entra only):
	// hourly for mapped groups, and at sign-in when the token has too many
	// groups to list them.
	GraphSync bool
	// TrustEmail treats the email in a token without an email_verified
	// claim as verified. Entra leaves that claim out but only issues
	// addresses its administrators manage, so it defaults to true there and
	// to false for other types. A token with email_verified false is never
	// trusted. Only a verified email links a sign-in to an existing user or
	// matches the bootstrap admin.
	TrustEmail bool
}

// DefaultTrustEmail is TrustEmail for a provider type when it is not set.
func DefaultTrustEmail(typ string) bool { return typ == "entra" }

// SecureCookies reports whether cookies should be marked Secure.
func (c Config) SecureCookies() bool { return strings.HasPrefix(c.BaseURL, "https://") }

// Load reads configuration from the environment.
func Load() (Config, error) {
	return load(os.Getenv)
}

func load(getenv func(string) string) (Config, error) {
	c := Config{
		HTTPAddr:        valueOr(getenv("PROWIKI_HTTP_ADDR"), ":8080"),
		BaseURL:         strings.TrimRight(valueOr(getenv("PROWIKI_BASE_URL"), "http://localhost:8080"), "/"),
		DatabaseURL:     getenv("PROWIKI_DATABASE_URL"),
		DatabaseSchema:  valueOr(getenv("PROWIKI_DATABASE_SCHEMA"), "prowiki"),
		LogFormat:       valueOr(getenv("PROWIKI_LOG_FORMAT"), "json"),
		ShutdownTimeout: 15 * time.Second,
	}

	var err error
	if c.MigrateOnStart, err = parseBool(getenv("PROWIKI_MIGRATE_ON_START"), true); err != nil {
		return c, fmt.Errorf("PROWIKI_MIGRATE_ON_START: %w", err)
	}
	if c.MembersCanCreateSpaces, err = parseBool(getenv("PROWIKI_MEMBERS_CAN_CREATE_SPACES"), true); err != nil {
		return c, fmt.Errorf("PROWIKI_MEMBERS_CAN_CREATE_SPACES: %w", err)
	}
	c.DisabledSpaceTypes = splitList(getenv("PROWIKI_DISABLED_SPACE_TYPES"))
	if c.WebhookAllowPrivate, err = parseBool(getenv("PROWIKI_WEBHOOK_ALLOW_PRIVATE"), false); err != nil {
		return c, fmt.Errorf("PROWIKI_WEBHOOK_ALLOW_PRIVATE: %w", err)
	}
	if c.DevMode, err = parseBool(getenv("PROWIKI_DEV_MODE"), false); err != nil {
		return c, fmt.Errorf("PROWIKI_DEV_MODE: %w", err)
	}
	if v := getenv("PROWIKI_SHUTDOWN_TIMEOUT"); v != "" {
		if c.ShutdownTimeout, err = time.ParseDuration(v); err != nil {
			return c, fmt.Errorf("PROWIKI_SHUTDOWN_TIMEOUT: %w", err)
		}
	}
	if err := c.LogLevel.UnmarshalText([]byte(valueOr(getenv("PROWIKI_LOG_LEVEL"), "info"))); err != nil {
		return c, fmt.Errorf("PROWIKI_LOG_LEVEL: %w", err)
	}

	c.BootstrapAdminEmail = strings.TrimSpace(getenv("PROWIKI_BOOTSTRAP_ADMIN_EMAIL"))
	c.DefaultRole = valueOr(getenv("PROWIKI_DEFAULT_ROLE"), "member")
	if c.DefaultRole != "member" && c.DefaultRole != "guest" {
		return c, fmt.Errorf("PROWIKI_DEFAULT_ROLE must be member or guest")
	}
	c.SessionTTL = 8 * time.Hour
	if v := getenv("PROWIKI_SESSION_TTL"); v != "" {
		if c.SessionTTL, err = time.ParseDuration(v); err != nil {
			return c, fmt.Errorf("PROWIKI_SESSION_TTL: %w", err)
		}
	}
	if c.OIDCProviders, err = loadProviders(getenv); err != nil {
		return c, err
	}
	if err := loadSMTP(&c, getenv); err != nil {
		return c, err
	}
	if err := loadBranding(&c, getenv, os.ReadFile); err != nil {
		return c, err
	}
	if c.LocalAccounts, err = parseBool(getenv("PROWIKI_LOCAL_ACCOUNTS"), len(c.OIDCProviders) == 0); err != nil {
		return c, fmt.Errorf("PROWIKI_LOCAL_ACCOUNTS: %w", err)
	}
	if err := loadSecurity(&c, getenv); err != nil {
		return c, err
	}
	if err := loadAttachments(&c, getenv); err != nil {
		return c, err
	}
	if err := loadBackup(&c, getenv); err != nil {
		return c, err
	}
	c.SecretKey = getenv("PROWIKI_SECRET_KEY")
	c.AnthropicAPIKey = valueOr(getenv("PROWIKI_ANTHROPIC_API_KEY"), getenv("ANTHROPIC_API_KEY"))
	c.OpenAIAPIKey = valueOr(getenv("PROWIKI_OPENAI_API_KEY"), getenv("OPENAI_API_KEY"))
	c.AzureOpenAIAPIKey = valueOr(getenv("PROWIKI_AZURE_OPENAI_API_KEY"), getenv("AZURE_OPENAI_API_KEY"))

	if c.DatabaseURL == "" {
		return c, fmt.Errorf("PROWIKI_DATABASE_URL is required")
	}
	if c.LogFormat != "json" && c.LogFormat != "text" {
		return c, fmt.Errorf("PROWIKI_LOG_FORMAT must be json or text")
	}
	if !validIdentifier(c.DatabaseSchema) {
		return c, fmt.Errorf("PROWIKI_DATABASE_SCHEMA must contain only lowercase letters, digits and underscores")
	}
	return c, nil
}

// BackupSchedules are the accepted backup schedules: daily or one weekday.
var BackupSchedules = []string{"daily", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

// Backup defaults and limits, shared with the in-app setting.
const (
	DefaultBackupSchedule = "daily"
	DefaultBackupHour     = 2
	DefaultBackupKeep     = 14
	MinBackupPassphrase   = 16
)

// ValidBackupTarget reports whether target names a storage backups can go
// to; empty turns backups off. The names are attachment storage backends.
func ValidBackupTarget(target string) bool {
	return slices.Contains([]string{"", attachments.BackendLocal, attachments.BackendS3, attachments.BackendSharePoint}, target)
}

func loadBackup(c *Config, getenv func(string) string) error {
	c.BackupTarget = strings.ToLower(strings.TrimSpace(getenv("PROWIKI_BACKUP_TARGET")))
	if !ValidBackupTarget(c.BackupTarget) {
		return fmt.Errorf("PROWIKI_BACKUP_TARGET must be local, s3 or sharepoint")
	}
	if c.BackupTarget == "" {
		for _, name := range []string{"PROWIKI_BACKUP_SCHEDULE", "PROWIKI_BACKUP_HOUR", "PROWIKI_BACKUP_KEEP"} {
			if getenv(name) != "" {
				return fmt.Errorf("%s only applies with PROWIKI_BACKUP_TARGET; set both, or neither to manage backups in the app", name)
			}
		}
	}
	c.BackupSchedule = strings.ToLower(strings.TrimSpace(valueOr(getenv("PROWIKI_BACKUP_SCHEDULE"), DefaultBackupSchedule)))
	if !slices.Contains(BackupSchedules, c.BackupSchedule) {
		return fmt.Errorf("PROWIKI_BACKUP_SCHEDULE must be daily or a weekday such as sunday")
	}
	hour, err := strconv.Atoi(valueOr(getenv("PROWIKI_BACKUP_HOUR"), strconv.Itoa(DefaultBackupHour)))
	if err != nil || hour < 0 || hour > 23 {
		return fmt.Errorf("PROWIKI_BACKUP_HOUR must be 0 to 23")
	}
	c.BackupHour = hour
	keep, err := strconv.Atoi(valueOr(getenv("PROWIKI_BACKUP_KEEP"), strconv.Itoa(DefaultBackupKeep)))
	if err != nil || keep < 1 || keep > 1000 {
		return fmt.Errorf("PROWIKI_BACKUP_KEEP must be 1 to 1000")
	}
	c.BackupKeep = keep
	// Without a target the passphrase is only used to restore.
	c.BackupPassphrase = getenv("PROWIKI_BACKUP_PASSPHRASE")
	if c.BackupTarget != "" && utf8.RuneCountInString(c.BackupPassphrase) < MinBackupPassphrase {
		return fmt.Errorf("PROWIKI_BACKUP_PASSPHRASE of at least %d characters is required when PROWIKI_BACKUP_TARGET is set", MinBackupPassphrase)
	}
	return nil
}

func valueOr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// splitList splits a comma-separated list, dropping empty entries.
func splitList(v string) []string {
	var out []string
	for _, x := range strings.Split(v, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

func parseBool(v string, def bool) (bool, error) {
	if v == "" {
		return def, nil
	}
	return strconv.ParseBool(v)
}

func validIdentifier(s string) bool {
	if s == "" || len(s) > 63 || (s[0] >= '0' && s[0] <= '9') {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

// loadProviders reads PROWIKI_OIDC_PROVIDERS (comma-separated ids) and
// PROWIKI_OIDC_<ID>_* settings for each.
func loadProviders(getenv func(string) string) ([]OIDCProvider, error) {
	var out []OIDCProvider
	for _, id := range strings.Split(getenv("PROWIKI_OIDC_PROVIDERS"), ",") {
		id = strings.TrimSpace(strings.ToLower(id))
		if id == "" {
			continue
		}
		if !validIdentifier(id) {
			return nil, fmt.Errorf("PROWIKI_OIDC_PROVIDERS: invalid id %q", id)
		}
		key := func(k string) string { return getenv("PROWIKI_OIDC_" + strings.ToUpper(id) + "_" + k) }
		p := OIDCProvider{
			ID:           id,
			Type:         valueOr(key("TYPE"), id),
			Name:         key("NAME"),
			Issuer:       key("ISSUER"),
			ClientID:     key("CLIENT_ID"),
			ClientSecret: key("CLIENT_SECRET"),
			GroupsClaim:  key("GROUPS_CLAIM"),
			TenantID:     key("TENANT_ID"),
		}
		var err error
		if p.GraphSync, err = parseBool(key("GRAPH_SYNC"), false); err != nil {
			return nil, fmt.Errorf("PROWIKI_OIDC_%s_GRAPH_SYNC: %w", strings.ToUpper(id), err)
		}
		if p.TrustEmail, err = parseBool(key("TRUST_EMAIL"), DefaultTrustEmail(p.Type)); err != nil {
			return nil, fmt.Errorf("PROWIKI_OIDC_%s_TRUST_EMAIL: %w", strings.ToUpper(id), err)
		}
		if extra := key("SCOPES"); extra != "" {
			p.Scopes = strings.Fields(strings.ReplaceAll(extra, ",", " "))
		}
		if p, err = NormalizeProvider(p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// NormalizeProvider fills in defaults, such as the Entra issuer from the
// tenant id, and checks that p is complete. The error is safe to show.
func NormalizeProvider(p OIDCProvider) (OIDCProvider, error) {
	p.ID = strings.TrimSpace(strings.ToLower(p.ID))
	if !validIdentifier(p.ID) || len(p.ID) > 30 {
		return p, fmt.Errorf("provider id %q must be lowercase letters, digits and underscores", p.ID)
	}
	p.Name, p.ClientID, p.TenantID = strings.TrimSpace(p.Name), strings.TrimSpace(p.ClientID), strings.TrimSpace(p.TenantID)
	p.Issuer = strings.TrimRight(strings.TrimSpace(p.Issuer), "/")
	p.GroupsClaim = valueOr(strings.TrimSpace(p.GroupsClaim), "groups")
	switch p.Type {
	case "entra":
		if p.TenantID == "" {
			// https://login.microsoftonline.com/<tenant>/v2.0
			if rest, ok := strings.CutPrefix(p.Issuer, "https://login.microsoftonline.com/"); ok {
				p.TenantID, _, _ = strings.Cut(rest, "/")
			}
		}
		if p.Issuer == "" {
			if p.TenantID == "" {
				return p, fmt.Errorf("provider %s: set the Entra tenant id or the issuer", p.ID)
			}
			p.Issuer = "https://login.microsoftonline.com/" + p.TenantID + "/v2.0"
		}
		p.Name = valueOr(p.Name, "Microsoft")
	case "keycloak":
		p.Name = valueOr(p.Name, "Keycloak")
	case "generic":
		p.Name = valueOr(p.Name, p.ID)
	default:
		return p, fmt.Errorf("provider %s: type must be entra, keycloak or generic", p.ID)
	}
	if p.Issuer == "" || p.ClientID == "" || p.ClientSecret == "" {
		return p, fmt.Errorf("provider %s: issuer, client id and client secret are required", p.ID)
	}
	if !strings.HasPrefix(p.Issuer, "https://") && !strings.HasPrefix(p.Issuer, "http://") {
		return p, fmt.Errorf("provider %s: the issuer must be an http or https URL", p.ID)
	}
	if p.GraphSync && (p.Type != "entra" || p.TenantID == "") {
		return p, fmt.Errorf("provider %s: Graph sync needs an entra provider with a tenant id", p.ID)
	}
	if len(p.Scopes) == 0 {
		p.Scopes = []string{"openid", "profile", "email"}
	}
	return p, nil
}

// Branding limits, shared with the in-app setting.
const (
	MaxAppNameLength = 40        // characters
	MaxLogoBytes     = 512 << 10 // bytes
)

// ValidAccentColor reports whether c is a #rrggbb colour.
func ValidAccentColor(c string) bool {
	if len(c) != 7 || c[0] != '#' {
		return false
	}
	for _, r := range c[1:] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return false
		}
	}
	return true
}

// LogoTypes maps logo file extensions to their content type.
var LogoTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp", ".svg": "image/svg+xml",
}

func loadBranding(c *Config, getenv func(string) string, readFile func(string) ([]byte, error)) error {
	c.AppName = strings.TrimSpace(getenv("PROWIKI_APP_NAME"))
	if utf8.RuneCountInString(c.AppName) > MaxAppNameLength {
		return fmt.Errorf("PROWIKI_APP_NAME can be at most %d characters", MaxAppNameLength)
	}
	c.AccentColor = strings.ToLower(strings.TrimSpace(getenv("PROWIKI_ACCENT_COLOR")))
	if c.AccentColor != "" && !ValidAccentColor(c.AccentColor) {
		return fmt.Errorf("PROWIKI_ACCENT_COLOR must be a colour like #1f6f8b")
	}
	file := strings.TrimSpace(getenv("PROWIKI_LOGO_FILE"))
	if file == "" {
		return nil
	}
	ext := strings.ToLower(file[strings.LastIndex(file, ".")+1:])
	ct, ok := LogoTypes["."+ext]
	if !ok || !strings.Contains(file, ".") {
		return fmt.Errorf("PROWIKI_LOGO_FILE must be a .png, .jpg, .gif, .webp or .svg file")
	}
	data, err := readFile(file)
	if err != nil {
		return fmt.Errorf("PROWIKI_LOGO_FILE: %w", err)
	}
	if len(data) == 0 || len(data) > MaxLogoBytes {
		return fmt.Errorf("PROWIKI_LOGO_FILE must be an image of at most 512 KB")
	}
	c.Logo, c.LogoType = data, ct
	return nil
}

func loadSMTP(c *Config, getenv func(string) string) error {
	c.SMTPHost = strings.TrimSpace(getenv("PROWIKI_SMTP_HOST"))
	c.SMTPUsername = getenv("PROWIKI_SMTP_USERNAME")
	c.SMTPPassword = getenv("PROWIKI_SMTP_PASSWORD")
	c.SMTPFrom = strings.TrimSpace(getenv("PROWIKI_SMTP_FROM"))
	c.SMTPTLS = valueOr(getenv("PROWIKI_SMTP_TLS"), "starttls")
	if c.SMTPTLS != "starttls" && c.SMTPTLS != "tls" && c.SMTPTLS != "none" {
		return fmt.Errorf("PROWIKI_SMTP_TLS must be starttls, tls or none")
	}
	defPort := "587"
	if c.SMTPTLS == "tls" {
		defPort = "465"
	}
	port, err := strconv.Atoi(valueOr(getenv("PROWIKI_SMTP_PORT"), defPort))
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("PROWIKI_SMTP_PORT must be a port number")
	}
	c.SMTPPort = port
	if c.SMTPHost != "" && c.SMTPFrom == "" {
		return fmt.Errorf("PROWIKI_SMTP_FROM is required when PROWIKI_SMTP_HOST is set")
	}
	hour, err := strconv.Atoi(valueOr(getenv("PROWIKI_DIGEST_HOUR"), "7"))
	if err != nil || hour < 0 || hour > 23 {
		return fmt.Errorf("PROWIKI_DIGEST_HOUR must be 0 to 23")
	}
	c.DigestHour = hour
	return nil
}

func loadSecurity(c *Config, getenv func(string) string) error {
	for _, v := range []struct {
		name     string
		def      string
		lo, hi   int
		dst      *int
		errorMsg string
	}{
		{"PROWIKI_SECURITY_ALERT_THRESHOLD", "20", 0, 10000, &c.SecurityAlertThreshold, "0 (off) to 10000"},
		{"PROWIKI_SECURITY_ALERT_WINDOW_MINUTES", "10", 1, 1440, &c.SecurityAlertWindowMinutes, "1 to 1440"},
		{"PROWIKI_SECURITY_BLOCK_MINUTES", "60", 1, 43200, &c.SecurityBlockMinutes, "1 to 43200"},
	} {
		n, err := strconv.Atoi(valueOr(getenv(v.name), v.def))
		if err != nil || n < v.lo || n > v.hi {
			return fmt.Errorf("%s must be %s", v.name, v.errorMsg)
		}
		*v.dst = n
	}
	var err error
	if c.SecurityAutoBlock, err = parseBool(getenv("PROWIKI_SECURITY_AUTO_BLOCK"), false); err != nil {
		return fmt.Errorf("PROWIKI_SECURITY_AUTO_BLOCK: %w", err)
	}
	return nil
}

func loadAttachments(c *Config, getenv func(string) string) error {
	mb, err := strconv.Atoi(valueOr(getenv("PROWIKI_ATTACHMENT_MAX_MB"), "25"))
	if err != nil || mb < 1 || mb > 5120 {
		return fmt.Errorf("PROWIKI_ATTACHMENT_MAX_MB must be 1 to 5120")
	}
	c.AttachmentMaxBytes = int64(mb) << 20
	c.AttachmentStorage = strings.ToLower(strings.TrimSpace(getenv("PROWIKI_ATTACHMENT_STORAGE")))
	switch c.AttachmentStorage {
	case "", "db", "local", "s3", "sharepoint":
	default:
		return fmt.Errorf("PROWIKI_ATTACHMENT_STORAGE must be db, local, s3 or sharepoint")
	}
	c.StorageDir = strings.TrimSpace(getenv("PROWIKI_STORAGE_DIR"))
	c.SharePointSiteURL = strings.TrimSpace(getenv("PROWIKI_SHAREPOINT_SITE_URL"))
	c.SharePointLibrary = strings.TrimSpace(getenv("PROWIKI_SHAREPOINT_LIBRARY"))
	c.SharePointDriveID = strings.TrimSpace(getenv("PROWIKI_SHAREPOINT_DRIVE_ID"))
	c.SharePointFolder = strings.TrimSpace(valueOr(getenv("PROWIKI_SHAREPOINT_FOLDER"), "ProWiki"))
	c.SharePointTenantID = strings.TrimSpace(getenv("PROWIKI_SHAREPOINT_TENANT_ID"))
	c.SharePointClientID = strings.TrimSpace(getenv("PROWIKI_SHAREPOINT_CLIENT_ID"))
	c.SharePointClientSecret = getenv("PROWIKI_SHAREPOINT_CLIENT_SECRET")
	c.SharePointProvider = strings.TrimSpace(getenv("PROWIKI_SHAREPOINT_PROVIDER"))
	c.S3Bucket = strings.TrimSpace(getenv("PROWIKI_S3_BUCKET"))
	c.S3Endpoint = strings.TrimSpace(getenv("PROWIKI_S3_ENDPOINT"))
	c.S3Region = valueOr(strings.TrimSpace(getenv("PROWIKI_S3_REGION")), "us-east-1")
	c.S3AccessKeyID = getenv("PROWIKI_S3_ACCESS_KEY_ID")
	c.S3SecretAccessKey = getenv("PROWIKI_S3_SECRET_ACCESS_KEY")
	c.S3Prefix = getenv("PROWIKI_S3_PREFIX")
	if c.S3PathStyle, err = parseBool(getenv("PROWIKI_S3_PATH_STYLE"), false); err != nil {
		return fmt.Errorf("PROWIKI_S3_PATH_STYLE: %w", err)
	}
	if c.S3Bucket == "" {
		return nil
	}
	if c.S3Endpoint == "" {
		c.S3Endpoint = "https://s3." + c.S3Region + ".amazonaws.com"
	}
	if c.S3AccessKeyID == "" || c.S3SecretAccessKey == "" {
		return fmt.Errorf("PROWIKI_S3_ACCESS_KEY_ID and PROWIKI_S3_SECRET_ACCESS_KEY are required when PROWIKI_S3_BUCKET is set")
	}
	return nil
}
