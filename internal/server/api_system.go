package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/auth"

	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/spacetypes"
	"github.com/clbi/prowiki/internal/sysconfig"
)

// System settings that superadmins change in the app instead of with
// environment variables.
func (a *api) systemRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/branding", a.handleBranding)
	mux.HandleFunc("GET /api/v1/branding/logo", a.handleBrandingLogo)
	mux.HandleFunc("GET /api/v1/admin/system-settings", a.handleGetSystemSettings)
	mux.HandleFunc("PUT /api/v1/admin/system-settings", a.handleSetSystemSettings)
	mux.HandleFunc("POST /api/v1/admin/system-settings/test-email", a.handleTestEmail)
	mux.HandleFunc("PUT /api/v1/admin/system-settings/providers/{id}", a.handleSaveProvider)
	mux.HandleFunc("DELETE /api/v1/admin/system-settings/providers/{id}", a.handleDeleteProvider)
	mux.HandleFunc("POST /api/v1/admin/system-settings/providers/check", a.handleCheckIssuer)
	mux.HandleFunc("POST /api/v1/admin/system-settings/s3/check", a.handleCheckS3)
}

type providerView struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Name        string   `json:"name"`
	Issuer      string   `json:"issuer"`
	TenantID    string   `json:"tenantId"`
	ClientID    string   `json:"clientId"`
	GroupsClaim string   `json:"groupsClaim"`
	Scopes      []string `json:"scopes"`
	GraphSync   bool     `json:"graphSync"`
	TrustEmail  bool     `json:"trustEmail"`
	// FromEnv marks providers set with environment variables.
	FromEnv bool `json:"fromEnv"`
	// CallbackURL is the redirect URI to register at the provider.
	CallbackURL string `json:"callbackUrl"`
}

type systemSMTPView struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	From     string `json:"from"`
	TLS      string `json:"tls"`
	// PasswordSet tells whether a password is saved; it is never returned.
	PasswordSet bool `json:"passwordSet"`
}

type systemS3View struct {
	Bucket      string `json:"bucket"`
	Endpoint    string `json:"endpoint"`
	Region      string `json:"region"`
	AccessKeyID string `json:"accessKeyId"`
	PathStyle   bool   `json:"pathStyle"`
	Prefix      string `json:"prefix"`
	// SecretSet tells whether a secret access key is saved; it is never returned.
	SecretSet bool `json:"secretSet"`
	// StoredFiles counts attachments kept in S3, which need the bucket.
	StoredFiles int `json:"storedFiles"`
}

type systemSettingsView struct {
	// AppName is the name shown in the app; empty means the default.
	AppName string `json:"appName"`
	// LogoURL is where the custom logo is served; empty when none is set.
	LogoURL                string         `json:"logoUrl"`
	DefaultRole            string         `json:"defaultRole"`
	MembersCanCreateSpaces bool           `json:"membersCanCreateSpaces"`
	DisabledSpaceTypes     []string       `json:"disabledSpaceTypes"`
	SessionTTLMinutes      int            `json:"sessionTtlMinutes"`
	AttachmentMaxMB        int            `json:"attachmentMaxMb"`
	DigestHour             int            `json:"digestHour"`
	SMTP                   systemSMTPView `json:"smtp"`
	S3                     systemS3View   `json:"s3"`
	// LocalAccounts allows email and password sign-in.
	LocalAccounts bool `json:"localAccounts"`
	// Providers are the OIDC identity providers; client secrets are never returned.
	Providers []providerView `json:"providers"`
	// APIKeys tells which model provider keys are set; keys are never returned.
	APIKeys map[string]bool `json:"apiKeys"`
	// Locked maps settings fixed by an environment variable to its name.
	Locked map[string]string `json:"locked"`
	// SecretsEnabled is false when PROWIKI_SECRET_KEY is not set, so
	// passwords and API keys cannot be saved.
	SecretsEnabled bool `json:"secretsEnabled"`
}

func (a *api) systemSettingsView(ctx context.Context) systemSettingsView {
	v := a.sys.Current()
	out := systemSettingsView{
		AppName: v.AppName, LogoURL: logoURL(v),
		DefaultRole: v.DefaultRole, MembersCanCreateSpaces: v.MembersCanCreateSpaces, DisabledSpaceTypes: nonNil(v.DisabledSpaceTypes), SessionTTLMinutes: v.SessionTTLMinutes,
		AttachmentMaxMB: v.AttachmentMaxMB, DigestHour: v.DigestHour,
		SMTP: systemSMTPView{Host: v.SMTP.Host, Port: v.SMTP.Port, Username: v.SMTP.Username, From: v.SMTP.From, TLS: v.SMTP.TLS,
			PasswordSet: v.SMTP.Password != ""},
		APIKeys: map[string]bool{
			sysconfig.AnthropicAPIKey:   v.AnthropicAPIKey != "",
			sysconfig.OpenAIAPIKey:      v.OpenAIAPIKey != "",
			sysconfig.AzureOpenAIAPIKey: v.AzureOpenAIAPIKey != "",
		},
		S3: systemS3View{Bucket: v.S3.Bucket, Endpoint: v.S3.Endpoint, Region: v.S3.Region, AccessKeyID: v.S3.AccessKeyID, PathStyle: v.S3.PathStyle,
			Prefix: v.S3.Prefix, SecretSet: v.S3.SecretAccessKey != "", StoredFiles: a.s3FileCount(ctx)},
		LocalAccounts:  v.LocalAccounts,
		Providers:      []providerView{},
		Locked:         map[string]string{},
		SecretsEnabled: a.sys.SecretsEnabled(),
	}
	for _, p := range v.Providers {
		out.Providers = append(out.Providers, providerView{ID: p.ID, Type: p.Type, Name: p.Name, Issuer: p.Issuer, TenantID: p.TenantID,
			ClientID: p.ClientID, GroupsClaim: p.GroupsClaim, Scopes: nonNil(p.Scopes), GraphSync: p.GraphSync, TrustEmail: p.TrustEmail, FromEnv: p.FromEnv,
			CallbackURL: a.baseURL + "/auth/callback/" + p.ID})
	}
	if out.SMTP.TLS == "" {
		out.SMTP.TLS = "starttls"
	}
	for _, name := range sysconfig.Names() {
		if a.sys.Locked(name) {
			out.Locked[name] = sysconfig.EnvVar(name)
		}
	}
	return out
}

// logoURL is the path of the custom logo with a version that changes with
// it, or empty when the default logo shows.
func logoURL(v sysconfig.Values) string {
	if ver := v.LogoVersion(); ver != "" {
		return "/api/v1/branding/logo?v=" + ver
	}
	return ""
}

// handleBranding returns the app name and logo for every page, also before
// sign-in.
func (a *api) handleBranding(w http.ResponseWriter, r *http.Request) {
	v := a.sys.Current()
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"name": v.Name(), "logoUrl": logoURL(v)})
}

// defaultLogo is the logo shown until a custom one is set, the same as
// the web app's favicon.
const defaultLogo = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="4" fill="#183e4f"/>` +
	`<path d="M9 23V9h7a5 5 0 0 1 0 10h-3v4z" fill="#fff"/></svg>`

// handleBrandingLogo serves the custom logo, or the default one.
func (a *api) handleBrandingLogo(w http.ResponseWriter, r *http.Request) {
	v := a.sys.Current()
	ct, data, ok := v.LogoImage()
	etag := `"` + v.LogoVersion() + `"`
	if !ok {
		ct, data, etag = "image/svg+xml", []byte(defaultLogo), `"default"`
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("ETag", etag)
	// The URL carries the logo's version, so a changed logo has a new URL.
	h.Set("Cache-Control", "public, max-age=86400")
	// SVG may hold scripts: never run them, even when opened directly.
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(data)
}

func (a *api) handleGetSystemSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSuperadmin(w, r); !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a.systemSettingsView(r.Context()))
}

func (a *api) handleSetSystemSettings(w http.ResponseWriter, r *http.Request) {
	p, ok := requireSystemWrite(w, r)
	if !ok {
		return
	}
	var body sysconfig.Patch
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if raw, ok := body.Values[sysconfig.DisabledSpaceTypes]; ok {
		var keys []string
		if err := json.Unmarshal(raw, &keys); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "disabledSpaceTypes must be a list of space types")
			return
		}
		if err := spacetypes.CheckKeys(keys); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if body.TurnsOffS3() && a.sys.Current().S3.Bucket != "" && a.s3FileCount(r.Context()) > 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid",
			"attachments are stored in the S3 bucket; they would no longer open without it, so S3 cannot be turned off")
		return
	}
	_, err := a.sys.Update(r.Context(), a.pool, body, p.User.ID)
	a.systemSettingsResult(w, r, err)
}

// s3FileCount counts attachments whose content is in S3.
func (a *api) s3FileCount(ctx context.Context) int {
	var n int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM attachments WHERE storage = 's3'`).Scan(&n); err != nil {
		a.log.Warn("could not count S3 attachments", "error", err)
	}
	return n
}

// handleCheckS3 writes, reads and deletes a small object with the given
// settings, or the saved secret when none is given.
func (a *api) handleCheckS3(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSystemWrite(w, r); !ok {
		return
	}
	var body sysconfig.S3Patch
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	cfg := sysconfig.S3{Bucket: strings.TrimSpace(body.Bucket), Endpoint: strings.TrimSpace(body.Endpoint), Region: strings.TrimSpace(body.Region),
		AccessKeyID: strings.TrimSpace(body.AccessKeyID), PathStyle: body.PathStyle, Prefix: strings.TrimSpace(body.Prefix)}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = "https://s3." + cfg.Region + ".amazonaws.com"
	}
	if body.SecretAccessKey != nil {
		cfg.SecretAccessKey = *body.SecretAccessKey
	} else {
		cfg.SecretAccessKey = a.sys.Current().S3.SecretAccessKey
	}
	store, err := attachments.NewS3(s3Config(cfg))
	if err == nil {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		key := "prowiki-check/" + time.Now().UTC().Format("20060102T150405.000000000")
		if err = store.Put(ctx, key, "text/plain", []byte("ProWiki storage check")); err == nil {
			var rc io.ReadCloser
			if rc, err = store.Get(ctx, key); err == nil {
				rc.Close()
				err = store.Delete(ctx, key)
			}
		}
	}
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *api) systemSettingsResult(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, sysconfig.ErrInvalid):
		httpx.WriteError(w, http.StatusBadRequest, "invalid", strings.TrimPrefix(err.Error(), sysconfig.ErrInvalid.Error()+": "))
	case errors.Is(err, sysconfig.ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "no such identity provider")
	case err != nil:
		a.fail(w, r, err)
	default:
		httpx.WriteJSON(w, http.StatusOK, a.systemSettingsView(r.Context()))
	}
}

// requireSystemWrite is requireSuperadmin for changes.
func requireSystemWrite(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := requireSuperadmin(w, r)
	if ok && p.ReadOnly {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "this token is read-only")
		return p, false
	}
	return p, ok
}

func (a *api) handleSaveProvider(w http.ResponseWriter, r *http.Request) {
	p, ok := requireSystemWrite(w, r)
	if !ok {
		return
	}
	var body sysconfig.ProviderInput
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	body.ID = r.PathValue("id")
	_, err := a.sys.SaveProvider(r.Context(), a.pool, body, p.User.ID)
	a.systemSettingsResult(w, r, err)
}

func (a *api) handleDeleteProvider(w http.ResponseWriter, r *http.Request) {
	p, ok := requireSystemWrite(w, r)
	if !ok {
		return
	}
	_, err := a.sys.DeleteProvider(r.Context(), a.pool, r.PathValue("id"), p.User.ID)
	a.systemSettingsResult(w, r, err)
}

// handleCheckIssuer fetches the provider's OpenID configuration, so a
// superadmin can check the issuer before people try to sign in.
func (a *api) handleCheckIssuer(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSuperadmin(w, r); !ok {
		return
	}
	var body struct {
		Issuer string `json:"issuer"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	issuer := strings.TrimRight(strings.TrimSpace(body.Issuer), "/")
	if !strings.HasPrefix(issuer, "https://") && !strings.HasPrefix(issuer, "http://") {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "the issuer must be an http or https URL")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := auth.CheckIssuer(ctx, issuer); err != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleTestEmail sends a test message with the email settings in effect,
// to the caller unless another address is given.
func (a *api) handleTestEmail(w http.ResponseWriter, r *http.Request) {
	p, ok := requireSuperadmin(w, r)
	if !ok {
		return
	}
	var body struct {
		To string `json:"to"`
	}
	if r.ContentLength != 0 && !httpx.DecodeJSON(w, r, &body) {
		return
	}
	to := strings.TrimSpace(body.To)
	if to == "" {
		to = p.User.Email
	}
	if _, err := mail.ParseAddress(to); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "enter a valid email address")
		return
	}
	if !a.sys.Current().EmailEnabled() {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "save the SMTP settings first")
		return
	}
	if err := a.sys.Send(r.Context(), to, "ProWiki test email",
		"This is a test message from ProWiki at "+a.baseURL+".\n\nEmail notifications are working."); err != nil {
		httpx.WriteError(w, http.StatusBadGateway, "email_failed", "could not send: "+err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"to": to})
}
