package server

import (
	"errors"
	"net/http"
	"net/mail"
	"strings"

	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/sysconfig"
)

// System settings that superadmins change in the app instead of with
// environment variables.
func (a *api) systemRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/system-settings", a.handleGetSystemSettings)
	mux.HandleFunc("PUT /api/v1/admin/system-settings", a.handleSetSystemSettings)
	mux.HandleFunc("POST /api/v1/admin/system-settings/test-email", a.handleTestEmail)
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

type systemSettingsView struct {
	DefaultRole            string         `json:"defaultRole"`
	MembersCanCreateSpaces bool           `json:"membersCanCreateSpaces"`
	SessionTTLMinutes      int            `json:"sessionTtlMinutes"`
	AttachmentMaxMB        int            `json:"attachmentMaxMb"`
	DigestHour             int            `json:"digestHour"`
	SMTP                   systemSMTPView `json:"smtp"`
	// APIKeys tells which model provider keys are set; keys are never returned.
	APIKeys map[string]bool `json:"apiKeys"`
	// Locked maps settings fixed by an environment variable to its name.
	Locked map[string]string `json:"locked"`
	// SecretsEnabled is false when PROWIKI_SECRET_KEY is not set, so
	// passwords and API keys cannot be saved.
	SecretsEnabled bool `json:"secretsEnabled"`
}

var systemSettingNames = []string{sysconfig.DefaultRole, sysconfig.MembersCanCreateSpaces, sysconfig.SessionTTL, sysconfig.AttachmentMax,
	sysconfig.DigestHour, sysconfig.Email, sysconfig.AnthropicAPIKey, sysconfig.OpenAIAPIKey, sysconfig.AzureOpenAIAPIKey}

func (a *api) systemSettingsView() systemSettingsView {
	v := a.sys.Current()
	out := systemSettingsView{
		DefaultRole: v.DefaultRole, MembersCanCreateSpaces: v.MembersCanCreateSpaces, SessionTTLMinutes: v.SessionTTLMinutes,
		AttachmentMaxMB: v.AttachmentMaxMB, DigestHour: v.DigestHour,
		SMTP: systemSMTPView{Host: v.SMTP.Host, Port: v.SMTP.Port, Username: v.SMTP.Username, From: v.SMTP.From, TLS: v.SMTP.TLS,
			PasswordSet: v.SMTP.Password != ""},
		APIKeys: map[string]bool{
			sysconfig.AnthropicAPIKey:   v.AnthropicAPIKey != "",
			sysconfig.OpenAIAPIKey:      v.OpenAIAPIKey != "",
			sysconfig.AzureOpenAIAPIKey: v.AzureOpenAIAPIKey != "",
		},
		Locked:         map[string]string{},
		SecretsEnabled: a.sys.SecretsEnabled(),
	}
	if out.SMTP.TLS == "" {
		out.SMTP.TLS = "starttls"
	}
	for _, name := range systemSettingNames {
		if a.sys.Locked(name) {
			out.Locked[name] = sysconfig.EnvVar(name)
		}
	}
	return out
}

func (a *api) handleGetSystemSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSuperadmin(w, r); !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a.systemSettingsView())
}

func (a *api) handleSetSystemSettings(w http.ResponseWriter, r *http.Request) {
	p, ok := requireSuperadmin(w, r)
	if !ok {
		return
	}
	if p.ReadOnly {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "this token is read-only")
		return
	}
	var body sysconfig.Patch
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if _, err := a.sys.Update(r.Context(), a.pool, body, p.User.ID); err != nil {
		if errors.Is(err, sysconfig.ErrInvalid) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", strings.TrimPrefix(err.Error(), sysconfig.ErrInvalid.Error()+": "))
			return
		}
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a.systemSettingsView())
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
