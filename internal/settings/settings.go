// Package settings stores global settings of the installation, which admins
// change in the UI, as one JSON value per key.
package settings

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

// AIKey is the key of the AI settings.
const AIKey = "ai"

// AI holds the switches for the MCP server and the in-app assistant.
type AI struct {
	// MCPEnabled turns the MCP server at /mcp on.
	MCPEnabled bool `json:"mcpEnabled"`
	// MCPWrite lets MCP clients use tools that change data.
	MCPWrite bool `json:"mcpWrite"`
	// MCPWriteAccess says who may use those tools when MCPWrite is on:
	// everyone (limited as always by their own permissions), or only members
	// of MCPWriteGroups.
	MCPWriteAccess string `json:"mcpWriteAccess"`
	// MCPWriteGroups are the groups whose members may change data through MCP
	// when MCPWriteAccess is "groups".
	MCPWriteGroups []string `json:"mcpWriteGroups"`
	// MCPClients are the MCP client apps that may ask users for access.
	MCPClients MCPClients `json:"mcpClients"`
	// MCPEntra lets apps such as Microsoft 365 Copilot use Entra access
	// tokens on the MCP server.
	MCPEntra MCPEntra `json:"mcpEntra"`

	// AssistantEnabled turns the in-app assistant on.
	AssistantEnabled bool `json:"assistantEnabled"`
	// Provider is the model provider: bedrock, anthropic, openai or
	// azure-openai.
	Provider string `json:"provider"`
	// BedrockRegion and BedrockModel select the Bedrock model, such as
	// eu-north-1 and an inference profile id. AWS credentials come from the
	// environment or the instance role, never from settings.
	BedrockRegion string `json:"bedrockRegion"`
	BedrockModel  string `json:"bedrockModel"`
	// Model is the model for the other providers: a Claude model id, an
	// OpenAI model, or the Azure OpenAI deployment name.
	Model string `json:"model"`
	// BaseURL is the Azure OpenAI resource endpoint, the address of an
	// OpenAI-compatible server, or a gateway in front of the Claude API.
	// API keys come from the environment, never from settings.
	BaseURL string `json:"baseUrl"`
	// AutoApply lists write tools the assistant may run without asking the
	// user first. By default every change is a proposal the user confirms.
	AutoApply []string `json:"autoApply"`
}

// DefaultAI is used until an admin saves AI settings: MCP on, with write
// tools, limited as always by each user's own permissions. The assistant is
// off until an admin picks a model.
var DefaultAI = AI{MCPEnabled: true, MCPWrite: true, MCPWriteAccess: MCPWriteToEveryone, MCPWriteGroups: []string{}, MCPClients: DefaultMCPClients, MCPEntra: MCPEntra{ClientApps: []string{}}, Provider: "bedrock", AutoApply: []string{}}

// Who may change data through MCP.
const (
	MCPWriteToEveryone = "everyone"
	MCPWriteToGroups   = "groups"
)

// MCPWriteAllowed reports whether a user in the given groups may use MCP
// tools that change data. Token and space permissions apply on top.
func (a AI) MCPWriteAllowed(groupIDs []string) bool {
	if !a.MCPEnabled || !a.MCPWrite {
		return false
	}
	if a.MCPWriteAccess != MCPWriteToGroups {
		return true
	}
	for _, g := range groupIDs {
		if slices.Contains(a.MCPWriteGroups, g) {
			return true
		}
	}
	return false
}

// Model providers.
const (
	ProviderBedrock     = "bedrock"
	ProviderAnthropic   = "anthropic"
	ProviderOpenAI      = "openai"
	ProviderAzureOpenAI = "azure-openai"
)

// Providers lists the supported model providers.
var Providers = []string{ProviderBedrock, ProviderAnthropic, ProviderOpenAI, ProviderAzureOpenAI}

// AssistantReady reports whether the assistant is on and has a model.
func (a AI) AssistantReady() bool {
	return a.AssistantEnabled && a.ModelConfigured()
}

// ModelConfigured reports whether the chosen provider has what it needs,
// apart from the API key in the environment.
func (a AI) ModelConfigured() bool {
	switch a.Provider {
	case ProviderBedrock:
		return a.BedrockRegion != "" && a.BedrockModel != ""
	case ProviderAnthropic:
		return true // the model has a default
	case ProviderOpenAI:
		return a.Model != ""
	case ProviderAzureOpenAI:
		return a.Model != "" && a.BaseURL != ""
	}
	return false
}

// ActiveModel is the model the assistant uses.
func (a AI) ActiveModel() string {
	switch a.Provider {
	case ProviderBedrock:
		return a.BedrockModel
	case ProviderAnthropic:
		if a.Model == "" {
			return "claude-opus-5-5"
		}
	}
	return a.Model
}

// Get reads the value under key into v. v keeps its contents when the key
// has never been saved, so callers pass it filled with defaults.
func Get(ctx context.Context, db identity.DB, key string, v any) error {
	var raw []byte
	err := db.QueryRow(ctx, `SELECT value FROM app_settings WHERE key = $1`, key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

// GetAI returns the AI settings.
func GetAI(ctx context.Context, db identity.DB) (AI, error) {
	s := DefaultAI
	s.MCPClients = nil // decoding must never write into the default list
	err := Get(ctx, db, AIKey, &s)
	if s.MCPClients == nil {
		s.MCPClients = DefaultMCPClients.Clone()
	}
	// Settings saved by older versions, or saved with null, may lack lists.
	s.MCPWriteGroups = orEmpty(s.MCPWriteGroups)
	s.AutoApply = orEmpty(s.AutoApply)
	return s, err
}

// Set saves v under key and records the change in the audit log.
func Set(ctx context.Context, db identity.DB, key string, v any, userID string) error {
	before := map[string]any{}
	if err := Get(ctx, db, key, &before); err != nil {
		return err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `
		INSERT INTO app_settings (key, value, updated_by) VALUES ($1, $2, NULLIF($3, '')::uuid)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = now()`,
		key, raw, userID); err != nil {
		return err
	}
	var beforeVal any
	if len(before) > 0 {
		beforeVal = before
	}
	return audit.Record(ctx, db, audit.Entry{Action: "settings.update", ObjectType: "settings", ObjectID: key, Before: beforeVal, After: v})
}
