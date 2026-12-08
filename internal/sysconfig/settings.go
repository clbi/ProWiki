package sysconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/identity"
)

// Setting names, as used in Patch, the API and Locked.
const (
	AppName                = "appName"
	Logo                   = "logo"
	AccentColor            = "accentColor"
	DefaultRole            = "defaultRole"
	MembersCanCreateSpaces = "membersCanCreateSpaces"
	DisabledSpaceTypes     = "disabledSpaceTypes"
	SessionTTL             = "sessionTtlMinutes"
	AttachmentMax          = "attachmentMaxMb"
	DigestHour             = "digestHour"
	LocalAccounts          = "localAccounts"
	Email                  = "smtp"
	Storage                = "s3"
	AttachmentStorage      = "attachmentStorage"
	LocalStorageSetting    = "localStorage"
	SharePointSetting      = "sharepoint"
	SecurityAlertThreshold = "securityAlertThreshold"
	SecurityAlertWindow    = "securityAlertWindowMinutes"
	SecurityAutoBlock      = "securityAutoBlock"
	SecurityBlockMinutes   = "securityBlockMinutes"
	AnthropicAPIKey        = "anthropicApiKey"
	OpenAIAPIKey           = "openaiApiKey"
	AzureOpenAIAPIKey      = "azureOpenaiApiKey"
)

// Sealed secrets that belong to a setting but have a name of their own.
const (
	smtpPassword = "smtpPassword"
	s3Secret     = "s3SecretAccessKey"
	spSecret     = "sharepointClientSecret"
)

// setting describes one system setting. Everything that differs between
// settings is here; Store locks, saves, resets, audits and applies every
// setting the same way.
type setting struct {
	name string
	// env are the environment variables that lock the setting; the first
	// is the one shown in the UI.
	env []string
	// secrets are the sealed secrets the setting owns; resetting the
	// setting removes them.
	secrets []string
	// apply puts the saved value raw (nil when none is saved) into v.
	// secret returns a sealed secret and whether one is saved.
	apply func(v *Values, raw json.RawMessage, secret func(string) (string, bool)) error
	// patch validates the new value raw and saves it in st.
	patch func(s *Store, st *stored, raw json.RawMessage) error
	// fromEnv, when set, reads the setting's environment variable (or its
	// default when unset) into v with the same checks as patch. Settings
	// without it are read by package config (FromConfig).
	fromEnv func(v *Values, raw string) error
}

// settings are the system settings, in the order the API lists them.
var settings = []setting{
	fromEnv(value(AppName, "PROWIKI_APP_NAME", func(v *Values) *string { return &v.AppName }, validAppName), ""),
	logo(),
	fromEnv(value(AccentColor, "PROWIKI_ACCENT_COLOR", func(v *Values) *string { return &v.AccentColor }, validAccentColor), "", strings.ToLower),
	value(DefaultRole, "PROWIKI_DEFAULT_ROLE", func(v *Values) *string { return &v.DefaultRole }, func(r string) error {
		if r != identity.RoleMember && r != identity.RoleGuest {
			return invalid("the default role must be member or guest")
		}
		return nil
	}).setting,
	fromEnv(value(MembersCanCreateSpaces, "PROWIKI_MEMBERS_CAN_CREATE_SPACES", func(v *Values) *bool { return &v.MembersCanCreateSpaces }, nil), true),
	fromEnv(value(DisabledSpaceTypes, "PROWIKI_DISABLED_SPACE_TYPES", func(v *Values) *[]string { return &v.DisabledSpaceTypes }, nil), nil),
	value(SessionTTL, "PROWIKI_SESSION_TTL", func(v *Values) *int { return &v.SessionTTLMinutes }, between(5, 60*24*90, "sessions must last 5 minutes to 90 days")).setting,
	fromEnv(value(AttachmentMax, "PROWIKI_ATTACHMENT_MAX_MB", func(v *Values) *int { return &v.AttachmentMaxMB }, between(1, 5120, "the attachment limit must be 1 to 5120 MB")), 25),
	fromEnv(value(DigestHour, "PROWIKI_DIGEST_HOUR", func(v *Values) *int { return &v.DigestHour }, between(0, 23, "the digest hour must be 0 to 23")), 7),
	localAccounts(),
	fromEnv(value(SecurityAlertThreshold, "PROWIKI_SECURITY_ALERT_THRESHOLD", func(v *Values) *int { return &v.SecurityAlertThreshold },
		between(0, 10000, "the alert threshold must be 0 (off) to 10000 events")), 20),
	fromEnv(value(SecurityAlertWindow, "PROWIKI_SECURITY_ALERT_WINDOW_MINUTES", func(v *Values) *int { return &v.SecurityAlertWindowMinutes },
		between(1, 1440, "the alert window must be 1 to 1440 minutes")), 10),
	fromEnv(value(SecurityAutoBlock, "PROWIKI_SECURITY_AUTO_BLOCK", func(v *Values) *bool { return &v.SecurityAutoBlock }, nil), false),
	fromEnv(value(SecurityBlockMinutes, "PROWIKI_SECURITY_BLOCK_MINUTES", func(v *Values) *int { return &v.SecurityBlockMinutes },
		between(1, 43200, "blocks must last 1 minute to 30 days")), 60),
	{
		name: Email, env: []string{"PROWIKI_SMTP_HOST"}, secrets: []string{smtpPassword},
		apply: func(v *Values, raw json.RawMessage, secret func(string) (string, bool)) error {
			if raw == nil {
				return nil
			}
			v.SMTP = SMTP{}
			if err := json.Unmarshal(raw, &v.SMTP); err != nil {
				return err
			}
			v.SMTP.Password, _ = secret(smtpPassword)
			return nil
		},
		patch: func(s *Store, st *stored, raw json.RawMessage) error {
			var p SMTPPatch
			if err := json.Unmarshal(raw, &p); err != nil {
				return invalid("smtp: %s", err.Error())
			}
			m, err := validSMTP(p)
			if err != nil {
				return err
			}
			st.set(Email, m)
			if m.Host == "" {
				delete(st.Secrets, smtpPassword)
				return nil
			}
			return s.setSecret(st, smtpPassword, p.Password)
		},
	},
	{
		name: Storage, env: []string{"PROWIKI_S3_BUCKET"}, secrets: []string{s3Secret},
		apply: func(v *Values, raw json.RawMessage, secret func(string) (string, bool)) error {
			if raw == nil {
				return nil
			}
			v.S3 = S3{}
			if err := json.Unmarshal(raw, &v.S3); err != nil {
				return err
			}
			v.S3.SecretAccessKey, _ = secret(s3Secret)
			return nil
		},
		patch: func(s *Store, st *stored, raw json.RawMessage) error {
			var p S3Patch
			if err := json.Unmarshal(raw, &p); err != nil {
				return invalid("s3: %s", err.Error())
			}
			m, err := ValidS3(p)
			if err != nil {
				return err
			}
			st.set(Storage, m) // an empty bucket saved turns S3 off
			if m.Bucket == "" {
				delete(st.Secrets, s3Secret)
				return nil
			}
			if err := s.setSecret(st, s3Secret, p.SecretAccessKey); err != nil {
				return err
			}
			if _, ok := st.Secrets[s3Secret]; !ok {
				return invalid("enter the secret access key")
			}
			return nil
		},
	},
	fromEnv(value(AttachmentStorage, "PROWIKI_ATTACHMENT_STORAGE", func(v *Values) *string { return &v.AttachmentStorage }, func(b string) error {
		switch b {
		case "db", "local", "s3", "sharepoint":
			return nil
		}
		return invalid("attachment storage must be db, local, s3 or sharepoint")
	}), "", strings.ToLower),
	{
		name: LocalStorageSetting, env: []string{"PROWIKI_STORAGE_DIR"},
		apply: func(v *Values, raw json.RawMessage, _ func(string) (string, bool)) error {
			if raw == nil {
				return nil
			}
			v.LocalStorage = LocalStorage{}
			return json.Unmarshal(raw, &v.LocalStorage)
		},
		patch: func(_ *Store, st *stored, raw json.RawMessage) error {
			var p LocalStoragePatch
			if err := json.Unmarshal(raw, &p); err != nil {
				return invalid("localStorage: %s", err.Error())
			}
			m, err := validLocal(p)
			if err != nil {
				return err
			}
			st.set(LocalStorageSetting, m)
			return nil
		},
	},
	{
		name: SharePointSetting, env: []string{"PROWIKI_SHAREPOINT_SITE_URL", "PROWIKI_SHAREPOINT_DRIVE_ID"}, secrets: []string{spSecret},
		apply: func(v *Values, raw json.RawMessage, secret func(string) (string, bool)) error {
			if raw == nil {
				return nil
			}
			v.SharePoint = SharePoint{}
			if err := json.Unmarshal(raw, &v.SharePoint); err != nil {
				return err
			}
			v.SharePoint.ClientSecret, _ = secret(spSecret)
			return nil
		},
		patch: func(s *Store, st *stored, raw json.RawMessage) error {
			var p SharePointPatch
			if err := json.Unmarshal(raw, &p); err != nil {
				return invalid("sharepoint: %s", err.Error())
			}
			m, err := ValidSharePoint(p)
			if err != nil {
				return err
			}
			st.set(SharePointSetting, m)
			if !m.Configured() || m.ProviderID != "" {
				delete(st.Secrets, spSecret)
				return nil
			}
			if err := s.setSecret(st, spSecret, p.ClientSecret); err != nil {
				return err
			}
			if _, ok := st.Secrets[spSecret]; !ok {
				return invalid("enter the client secret")
			}
			return nil
		},
	},
	backupSetting(),
	apiKey(AnthropicAPIKey, "ANTHROPIC_API_KEY", func(v *Values) *string { return &v.AnthropicAPIKey }),
	apiKey(OpenAIAPIKey, "OPENAI_API_KEY", func(v *Values) *string { return &v.OpenAIAPIKey }),
	apiKey(AzureOpenAIAPIKey, "AZURE_OPENAI_API_KEY", func(v *Values) *string { return &v.AzureOpenAIAPIKey }),
}

// typed is a plain-valued setting with what fromEnv needs to read its
// environment variable.
type typed[T any] struct {
	setting
	field func(*Values) *T
	valid func(T) error
}

// value is a setting with a plain JSON value, checked by valid (nil
// accepts any value).
func value[T any](name, env string, field func(*Values) *T, valid func(T) error) typed[T] {
	return typed[T]{field: field, valid: valid, setting: setting{
		name: name, env: []string{env},
		apply: func(v *Values, raw json.RawMessage, _ func(string) (string, bool)) error {
			if raw == nil {
				return nil
			}
			return json.Unmarshal(raw, field(v))
		},
		patch: func(_ *Store, st *stored, raw json.RawMessage) error {
			var x T
			if err := json.Unmarshal(raw, &x); err != nil {
				return invalid("%s: %s", name, err.Error())
			}
			if valid != nil {
				if err := valid(x); err != nil {
					return err
				}
			}
			st.set(name, x)
			return nil
		},
	}}
}

// fromEnv makes t read its environment variable, with def when it is unset
// and the same checks as a value saved in the app. norm, if given, is
// applied to the environment value first (such as lower case).
func fromEnv[T any](t typed[T], def T, norm ...func(T) T) setting {
	d := t.setting
	d.fromEnv = func(v *Values, raw string) error {
		x := def
		if strings.TrimSpace(raw) != "" {
			var err error
			if x, err = parseEnv[T](raw); err != nil {
				return err
			}
			for _, f := range norm {
				x = f(x)
			}
			if t.valid != nil {
				if err := t.valid(x); err != nil {
					return errors.New(Message(err))
				}
			}
		}
		*t.field(v) = x
		return nil
	}
	return d
}

// parseEnv reads an environment variable as a string, bool, whole number
// or comma-separated list.
func parseEnv[T any](raw string) (T, error) {
	var x T
	raw = strings.TrimSpace(raw)
	switch p := any(&x).(type) {
	case *string:
		*p = raw
	case *bool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return x, errors.New("must be true or false")
		}
		*p = b
	case *int:
		n, err := strconv.Atoi(raw)
		if err != nil {
			return x, errors.New("must be a whole number")
		}
		*p = n
	case *[]string:
		for _, s := range strings.Split(raw, ",") {
			if s = strings.TrimSpace(s); s != "" {
				*p = append(*p, s)
			}
		}
	default:
		return x, fmt.Errorf("unsupported type %T", x)
	}
	return x, nil
}

// envValues reads the settings that parse their own environment variable
// into v. An invalid value is an error naming the variable.
func envValues(getenv func(string) string, v *Values) error {
	for _, d := range settings {
		if d.fromEnv == nil {
			continue
		}
		if err := d.fromEnv(v, getenv(d.env[0])); err != nil {
			return fmt.Errorf("%s: %w", d.env[0], err)
		}
	}
	return nil
}

func between(lo, hi int, msg string) func(int) error {
	return func(n int) error {
		if n < lo || n > hi {
			return invalid("%s", msg)
		}
		return nil
	}
}

// localAccounts is password sign-in. Unless saved or set by the
// environment, it is on exactly when there is no identity provider.
func localAccounts() setting {
	d := value(LocalAccounts, "PROWIKI_LOCAL_ACCOUNTS", func(v *Values) *bool { return &v.LocalAccounts }, nil).setting
	d.apply = func(v *Values, raw json.RawMessage, _ func(string) (string, bool)) error {
		if raw == nil {
			v.LocalAccounts = len(v.Providers) == 0
			return nil
		}
		return json.Unmarshal(raw, &v.LocalAccounts)
	}
	return d
}

// apiKey is a model provider API key, kept only as a sealed secret. The
// PROWIKI_ variable and the provider's own variable both lock it.
func apiKey(name, env string, field func(*Values) *string) setting {
	return setting{
		name: name, env: []string{"PROWIKI_" + env, env}, secrets: []string{name},
		apply: func(v *Values, _ json.RawMessage, secret func(string) (string, bool)) error {
			if key, ok := secret(name); ok {
				*field(v) = key
			}
			return nil
		},
		patch: func(s *Store, st *stored, raw json.RawMessage) error {
			var key string
			if err := json.Unmarshal(raw, &key); err != nil {
				return invalid("%s: %s", name, err.Error())
			}
			key = strings.TrimSpace(key)
			return s.setSecret(st, name, &key)
		},
	}
}

func lookup(name string) (setting, bool) {
	i := slices.IndexFunc(settings, func(d setting) bool { return d.name == name })
	if i < 0 {
		return setting{}, false
	}
	return settings[i], true
}

// Names lists the system settings, in the order the API lists them.
func Names() []string {
	out := make([]string, len(settings))
	for i, d := range settings {
		out[i] = d.name
	}
	return out
}

// EnvVar returns the main environment variable of a setting.
func EnvVar(name string) string {
	if d, ok := lookup(name); ok {
		return d.env[0]
	}
	return ""
}

// Patch changes system settings: each key is a setting name with its new
// value (see the setting for its shape), and Reset lists settings to
// return to their environment value. A null value leaves a setting as it
// is. Secrets such as the SMTP password keep their saved value when left
// out, and are removed when empty.
type Patch struct {
	Values map[string]json.RawMessage
	Reset  []string
}

// UnmarshalJSON reads a patch object, refusing unknown settings.
func (p *Patch) UnmarshalJSON(b []byte) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*p = Patch{Values: map[string]json.RawMessage{}}
	for k, raw := range m {
		switch {
		case k == "reset":
			if err := json.Unmarshal(raw, &p.Reset); err != nil {
				return fmt.Errorf("reset: %w", err)
			}
		case string(raw) == "null":
		default:
			if _, ok := lookup(k); !ok {
				return fmt.Errorf("unknown field %q", k)
			}
			p.Values[k] = raw
		}
	}
	return nil
}

// stored is what the database holds: only the settings a superadmin has
// set, by name, plus identity providers and sealed secrets. In JSON the
// settings sit beside "providers" and "secrets" in one object.
type stored struct {
	Settings map[string]json.RawMessage
	// Providers are the identity providers added in the app; their client
	// secrets are in Secrets under "oidc:<id>".
	Providers []storedProvider
	// Secrets maps secret names (smtpPassword, API key names, oidc:<id>)
	// to sealed values.
	Secrets map[string][]byte
}

func (st *stored) set(name string, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err) // settings are plain values
	}
	if st.Settings == nil {
		st.Settings = map[string]json.RawMessage{}
	}
	st.Settings[name] = raw
}

func (st stored) MarshalJSON() ([]byte, error) {
	m := map[string]any{}
	for k, v := range st.Settings {
		m[k] = v
	}
	if len(st.Providers) > 0 {
		m["providers"] = st.Providers
	}
	if len(st.Secrets) > 0 {
		m["secrets"] = st.Secrets
	}
	return json.Marshal(m)
}

func (st *stored) UnmarshalJSON(b []byte) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*st = stored{}
	for k, raw := range m {
		var err error
		switch k {
		case "providers":
			err = json.Unmarshal(raw, &st.Providers)
		case "secrets":
			err = json.Unmarshal(raw, &st.Secrets)
		default:
			if string(raw) != "null" {
				if st.Settings == nil {
					st.Settings = map[string]json.RawMessage{}
				}
				st.Settings[k] = raw
			}
		}
		if err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	return nil
}

// TurnsOff lists the storage backends whose settings the patch removes,
// by saving them empty or resetting them.
func (p Patch) TurnsOff() []string {
	var out []string
	check := func(backend, name string, empty func(json.RawMessage) bool) {
		if slices.Contains(p.Reset, name) {
			out = append(out, backend)
			return
		}
		if raw, ok := p.Values[name]; ok && empty(raw) {
			out = append(out, backend)
		}
	}
	check(attachments.BackendS3, Storage, func(raw json.RawMessage) bool {
		var x S3Patch
		return json.Unmarshal(raw, &x) == nil && strings.TrimSpace(x.Bucket) == ""
	})
	check(attachments.BackendLocal, LocalStorageSetting, func(raw json.RawMessage) bool {
		var x LocalStoragePatch
		return json.Unmarshal(raw, &x) == nil && strings.TrimSpace(x.Dir) == ""
	})
	check(attachments.BackendSharePoint, SharePointSetting, func(raw json.RawMessage) bool {
		var x SharePointPatch
		return json.Unmarshal(raw, &x) == nil && strings.TrimSpace(x.SiteURL) == "" && strings.TrimSpace(x.DriveID) == ""
	})
	return out
}

// Relocates lists the storage backends whose files the patch would make
// unreachable: those it turns off and those it points at another place
// (folder; bucket, endpoint or prefix; site, library, drive or folder).
// Credentials may change freely.
func (p Patch) Relocates(cur Values) []string {
	out := p.TurnsOff()
	moved := func(backend string, changed bool) {
		if changed && !slices.Contains(out, backend) {
			out = append(out, backend)
		}
	}
	if raw, ok := p.Values[Storage]; ok && cur.S3.Bucket != "" {
		var x S3Patch
		if json.Unmarshal(raw, &x) == nil {
			if n, _ := ValidS3(x); n.Bucket != "" {
				moved(attachments.BackendS3, n.Bucket != cur.S3.Bucket || n.Endpoint != cur.S3.Endpoint || n.Prefix != cur.S3.Prefix)
			}
		}
	}
	if raw, ok := p.Values[LocalStorageSetting]; ok && cur.LocalStorage.Dir != "" {
		var x LocalStoragePatch
		if json.Unmarshal(raw, &x) == nil {
			if n, _ := validLocal(x); n.Dir != "" {
				moved(attachments.BackendLocal, n.Dir != cur.LocalStorage.Dir)
			}
		}
	}
	if raw, ok := p.Values[SharePointSetting]; ok && (cur.SharePoint.SiteURL != "" || cur.SharePoint.DriveID != "") {
		var x SharePointPatch
		if json.Unmarshal(raw, &x) == nil {
			if n, _ := ValidSharePoint(x); n.SiteURL != "" || n.DriveID != "" {
				c := cur.SharePoint
				moved(attachments.BackendSharePoint, n.SiteURL != c.SiteURL || n.Library != c.Library || n.DriveID != c.DriveID || n.Folder != c.Folder)
			}
		}
	}
	return out
}
