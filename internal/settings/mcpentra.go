package settings

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
)

// MCPEntra lets apps such as Microsoft 365 Copilot reach the MCP server
// with access tokens from Microsoft Entra ID instead of ProWiki's own OAuth.
// Only tokens for the ProWiki API app, from the tenant of the chosen Entra
// identity provider, for users who have signed in to ProWiki through that
// provider, are accepted.
type MCPEntra struct {
	Enabled bool `json:"enabled"`
	// ProviderID is the Entra identity provider whose tenant and users count.
	ProviderID string `json:"providerId"`
	// APIClientID is the application (client) id of the ProWiki API app
	// registration in Entra. Tokens must be issued for it (aud is the id or
	// api://<id>).
	APIClientID string `json:"apiClientId"`
	// ClientApps optionally limits which client applications (azp or appid
	// in the token) may call. Empty allows any app in the tenant that the
	// API app has granted the scope to.
	ClientApps []string `json:"clientApps"`
}

// MarshalJSON writes a missing ClientApps list as [] rather than null.
func (e MCPEntra) MarshalJSON() ([]byte, error) {
	type plain MCPEntra
	e.ClientApps = orEmpty(e.ClientApps)
	return json.Marshal(plain(e))
}

// Scopes the ProWiki API app in Entra exposes.
const (
	EntraScopeRead  = "MCP.Read"
	EntraScopeWrite = "MCP.Write"
)

var guidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// IsGUID reports whether s looks like an Entra object, app or tenant id.
func IsGUID(s string) bool { return guidPattern.MatchString(s) }

// Validate trims the settings and checks them when they are on.
func (e *MCPEntra) Validate() error {
	e.ProviderID = strings.TrimSpace(e.ProviderID)
	e.APIClientID = strings.ToLower(strings.TrimSpace(e.APIClientID))
	apps := []string{}
	for _, a := range e.ClientApps {
		a = strings.ToLower(strings.TrimSpace(a))
		if a == "" {
			continue
		}
		if !IsGUID(a) {
			return errors.New("allowed client apps must be application (client) ids, such as 00000000-0000-0000-0000-000000000000")
		}
		apps = append(apps, a)
	}
	slices.Sort(apps)
	e.ClientApps = slices.Compact(apps)
	if !e.Enabled {
		return nil
	}
	if e.ProviderID == "" {
		return errors.New("choose the Entra identity provider whose users may use Entra access tokens for MCP")
	}
	if !IsGUID(e.APIClientID) {
		return errors.New("enter the application (client) id of the ProWiki API app in Entra")
	}
	return nil
}
