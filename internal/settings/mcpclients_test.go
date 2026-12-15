package settings

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMatchURIPattern(t *testing.T) {
	for _, c := range []struct {
		pattern, uri string
		want         bool
	}{
		{"https://claude.ai/api/mcp/auth_callback", "https://claude.ai/api/mcp/auth_callback", true},
		{"https://claude.ai/api/mcp/auth_callback", "https://CLAUDE.ai/api/mcp/auth_callback", true},
		{"https://claude.ai/api/mcp/auth_callback", "https://claude.ai/api/mcp/auth_callback/x", false},
		{"https://claude.ai/api/mcp/auth_callback", "https://claude.ai:8443/api/mcp/auth_callback", false},
		{"https://claude.ai/api/mcp/auth_callback", "https://claude.ai.evil.example/api/mcp/auth_callback", false},
		{"https://claude.ai/api/mcp/auth_callback", "https://user@claude.ai/api/mcp/auth_callback", false},
		{"https://claude.ai/api/mcp/auth_callback", "https://claude.ai/api/mcp/auth_callback#x", false},
		{"https://claude.ai/api/mcp/auth_callback", "https://claude.ai/api/mcp/auth_callback?x=1", false},
		{"https://claude.ai/api/mcp/auth_callback", "http://claude.ai/api/mcp/auth_callback", false},
		{"https://chatgpt.com/connector/oauth/*", "https://chatgpt.com/connector/oauth/abc123", true},
		{"https://chatgpt.com/connector/oauth/*", "https://chatgpt.com/connector/oauth/abc/def", false},
		{"https://chatgpt.com/connector/oauth/*", "https://chatgpt.com/connector/oauth/..", false},
		{"https://chatgpt.com/oauth/*/client.json", "https://chatgpt.com/oauth/abc/client.json", true},
		{"https://chatgpt.com/oauth/*/client.json", "https://chatgpt.com/oauth/client.json", false},
		{"http://127.0.0.1:*/*", "http://127.0.0.1:33418/", true},
		{"http://127.0.0.1:*/*", "http://127.0.0.1/callback", true},
		{"http://127.0.0.1:*/*", "http://127.0.0.1:1234/a/b", false},
		{"http://127.0.0.1:*/*", "http://127.0.0.1:1@evil.example/", false},
		{"http://localhost:*/*", "http://localhost:8787/callback", true},
		{"http://localhost:*/*", "http://localhost.evil.example:8787/callback", false},
		{"http://[::1]:*/*", "http://[::1]:5000/cb", true},
		{"cursor://anysphere.cursor-mcp/oauth/callback", "cursor://anysphere.cursor-mcp/oauth/callback", true},
		{"cursor://anysphere.cursor-mcp/oauth/callback", "cursor://other/oauth/callback", false},
		{"https://*.example/cb", "https://a.example/cb", false},
	} {
		if got := MatchURIPattern(c.pattern, c.uri); got != c.want {
			t.Errorf("%s ~ %s: got %v", c.pattern, c.uri, got)
		}
	}
}

func TestDefaultMCPClients(t *testing.T) {
	cs := DefaultMCPClients.Clone()
	if err := cs.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"https://claude.ai/oauth/mcp-oauth-client-metadata", "https://claude.ai/oauth/claude-code-client-metadata",
		"https://vscode.dev/oauth/client-metadata.json", "https://chatgpt.com/oauth/client.json"} {
		if !cs.AllowsClientID(id) {
			t.Errorf("client id %s refused", id)
		}
	}
	if cs.AllowsClientID("https://evil.example/client.json") {
		t.Error("unknown client id allowed")
	}
	for _, uri := range []string{"https://claude.ai/api/mcp/auth_callback", "https://vscode.dev/redirect", "http://127.0.0.1:33418/",
		"https://chatgpt.com/connector_platform_oauth_redirect", "cursor://anysphere.cursor-mcp/oauth/callback", "http://localhost:8787/callback"} {
		if !cs.AllowsRedirect(uri) {
			t.Errorf("redirect %s refused", uri)
		}
	}
	if cs.AllowsRedirect("https://evil.example/cb") {
		t.Error("unknown redirect allowed")
	}
}

func TestValidateMCPClients(t *testing.T) {
	for _, cs := range []MCPClients{
		{{Name: "", RedirectURIs: []string{"https://a.example/cb"}}},
		{{Name: "Empty"}},
		{{Name: "Plain http", RedirectURIs: []string{"http://a.example/cb"}}},
		{{Name: "Script", RedirectURIs: []string{"javascript://x/alert(1)"}}},
		{{Name: "Wildcard host", RedirectURIs: []string{"https://*.example/cb"}}},
		{{Name: "http client id", ClientIDs: []string{"http://localhost/client.json"}}},
	} {
		if err := cs.Validate(); err == nil {
			t.Errorf("%s accepted", cs[0].Name)
		}
	}
	cs := MCPClients{{Name: " App ", RedirectURIs: []string{" https://a.example/cb ", ""}}}
	if err := cs.Validate(); err != nil || cs[0].Name != "App" || len(cs[0].RedirectURIs) != 1 || cs[0].RedirectURIs[0] != "https://a.example/cb" {
		t.Fatalf("clean: %v %+v", err, cs)
	}
}

func TestValidateMCPEntra(t *testing.T) {
	off := MCPEntra{ClientApps: []string{" "}}
	if err := off.Validate(); err != nil || len(off.ClientApps) != 0 {
		t.Fatalf("off: %v %+v", err, off)
	}
	for _, e := range []MCPEntra{
		{Enabled: true, APIClientID: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"},
		{Enabled: true, ProviderID: "entra", APIClientID: "api://prowiki"},
		{Enabled: true, ProviderID: "entra", APIClientID: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", ClientApps: []string{"copilot"}},
	} {
		if err := e.Validate(); err == nil {
			t.Errorf("accepted %+v", e)
		}
	}
	e := MCPEntra{Enabled: true, ProviderID: " entra ", APIClientID: " AAAAAAAA-bbbb-cccc-dddd-eeeeeeeeeeee ",
		ClientApps: []string{"CCCCCCCC-0000-0000-0000-000000000001", "", "cccccccc-0000-0000-0000-000000000001"}}
	if err := e.Validate(); err != nil || e.ProviderID != "entra" || e.APIClientID != "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee" || len(e.ClientApps) != 1 {
		t.Fatalf("clean: %v %+v", err, e)
	}
}

// The web page reads these lists without null checks, so the defaults (where
// some apps have no client ID URLs) and empty Entra settings must encode
// missing lists as [].
func TestAIListsEncodeAsEmptyArrays(t *testing.T) {
	raw, err := json.Marshal(AI{MCPWriteGroups: []string{}, AutoApply: []string{}, MCPClients: DefaultMCPClients, MCPEntra: MCPEntra{}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "null") {
		t.Errorf("AI settings contain null: %s", raw)
	}
	var back struct {
		MCPClients []map[string]any `json:"mcpClients"`
	}
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	for _, c := range back.MCPClients {
		if _, ok := c["clientIds"].([]any); !ok {
			t.Errorf("%v: clientIds is not a list", c["name"])
		}
	}
}
