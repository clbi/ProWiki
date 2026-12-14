package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/settings"
	"github.com/clbi/prowiki/internal/tools"
)

// AI settings and MCP connection details (backlog G-14).
func (a *api) aiRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/mcp", a.handleMCPInfo)
	mux.HandleFunc("GET /api/v1/admin/ai-settings", a.handleGetAISettings)
	mux.HandleFunc("PUT /api/v1/admin/ai-settings", a.handleSetAISettings)
}

type toolInfo struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Write       bool   `json:"write"`
}

func toolInfos(list []tools.Tool) []toolInfo {
	out := make([]toolInfo, 0, len(list))
	for _, t := range list {
		out = append(out, toolInfo{Name: t.Name, Title: t.Title, Description: t.Description, Write: t.Write})
	}
	return out
}

// handleMCPInfo tells a user how to connect an MCP client.
func (a *api) handleMCPInfo(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	s, err := settings.GetAI(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	crmRole, err := authz.BestCRMRole(r.Context(), a.pool, p)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"enabled": s.MCPEnabled,
		"write":   s.MCPWriteAllowed(p.GroupIDs),
		"url":     a.baseURL + "/mcp",
		"tools":   toolInfos(tools.Available(s.MCPWriteAllowed(p.GroupIDs), crmRole)),
	})
}

type aiSettingsView struct {
	settings.AI
	// WriteTools are the tools that can be auto-applied.
	WriteTools []toolInfo `json:"writeTools"`
	// Keys tells which providers have an API key in the environment.
	Keys aiKeyStatus `json:"keys"`
}

type aiKeyStatus struct {
	Anthropic   bool `json:"anthropic"`
	OpenAI      bool `json:"openai"`
	AzureOpenAI bool `json:"azureOpenai"`
}

func (a *api) aiSettingsView(s settings.AI) aiSettingsView {
	return aiSettingsView{AI: s, WriteTools: writeToolInfos(), Keys: aiKeyStatus{
		Anthropic: a.aiKeys().Anthropic != "", OpenAI: a.aiKeys().OpenAI != "", AzureOpenAI: a.aiKeys().AzureOpenAI != "",
	}}
}

func writeToolInfos() []toolInfo {
	var out []tools.Tool
	for _, t := range tools.All() {
		if t.Write {
			out = append(out, t)
		}
	}
	return toolInfos(out)
}

func (a *api) handleGetAISettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSuperadmin(w, r); !ok {
		return
	}
	s, err := settings.GetAI(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a.aiSettingsView(s))
}

func (a *api) handleSetAISettings(w http.ResponseWriter, r *http.Request) {
	p, ok := requireSuperadmin(w, r)
	if !ok {
		return
	}
	s, err := settings.GetAI(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	saved := s.MCPClients
	s.MCPClients = nil // a fresh list, so removed entries do not linger
	if !httpx.DecodeJSON(w, r, &s) {
		return
	}
	if s.MCPClients == nil {
		s.MCPClients = saved
	}
	if err := validateAISettings(&s); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}
	if s.MCPEntra.Enabled && a.sys != nil {
		pr, ok := a.sys.Current().Provider(s.MCPEntra.ProviderID)
		if !ok || pr.Type != "entra" || !settings.IsGUID(pr.TenantID) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "the identity provider for Entra access tokens must be an Entra provider with a tenant id (a GUID, not common or organizations)")
			return
		}
	}
	if err := settings.Set(r.Context(), a.pool, settings.AIKey, s, p.User.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a.aiSettingsView(s))
}

var regionPattern = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-\d$`)

func validateAISettings(s *settings.AI) error {
	s.Provider = strings.TrimSpace(s.Provider)
	if s.Provider == "" {
		s.Provider = settings.ProviderBedrock
	}
	if !slices.Contains(settings.Providers, s.Provider) {
		return fmt.Errorf("provider must be one of %s", strings.Join(settings.Providers, ", "))
	}
	s.BedrockRegion, s.BedrockModel = strings.TrimSpace(s.BedrockRegion), strings.TrimSpace(s.BedrockModel)
	s.Model, s.BaseURL = strings.TrimSpace(s.Model), strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
	if s.BedrockRegion != "" && !regionPattern.MatchString(s.BedrockRegion) {
		return fmt.Errorf("%q is not an AWS region", s.BedrockRegion)
	}
	if s.BaseURL != "" {
		u, err := url.Parse(s.BaseURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
			return fmt.Errorf("%q is not an http or https URL", s.BaseURL)
		}
	}
	if s.AssistantEnabled && !s.ModelConfigured() {
		switch s.Provider {
		case settings.ProviderBedrock:
			return errors.New("choose a Bedrock region and model before turning the assistant on")
		case settings.ProviderAzureOpenAI:
			return errors.New("enter the Azure OpenAI endpoint and deployment before turning the assistant on")
		default:
			return errors.New("choose a model before turning the assistant on")
		}
	}
	if s.AutoApply == nil {
		s.AutoApply = []string{}
	}
	switch s.MCPWriteAccess {
	case "":
		s.MCPWriteAccess = settings.MCPWriteToEveryone
	case settings.MCPWriteToEveryone, settings.MCPWriteToGroups:
	default:
		return fmt.Errorf("mcpWriteAccess must be %s or %s", settings.MCPWriteToEveryone, settings.MCPWriteToGroups)
	}
	if s.MCPWriteGroups == nil {
		s.MCPWriteGroups = []string{}
	}
	s.MCPWriteGroups = slices.Compact(slices.Sorted(slices.Values(s.MCPWriteGroups)))
	if err := s.MCPClients.Validate(); err != nil {
		return err
	}
	if err := s.MCPEntra.Validate(); err != nil {
		return err
	}
	for _, n := range s.AutoApply {
		if t, ok := tools.Get(n); !ok || !t.Write {
			return fmt.Errorf("%q is not a tool that changes data", n)
		}
	}
	return nil
}
