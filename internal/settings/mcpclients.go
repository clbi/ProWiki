package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// MCPClient is an MCP client app that may ask users for access to ProWiki
// over OAuth. Apps that are not on the list are refused, so nobody can
// register a look-alike app that sends a user's access to their own server.
type MCPClient struct {
	// Name is shown to superadmins only.
	Name string `json:"name"`
	// ClientIDs are the app's client ID metadata document URLs, which it
	// sends as its client_id instead of registering.
	ClientIDs []string `json:"clientIds"`
	// RedirectURIs are the addresses the app may receive the authorization
	// code at, both when it registers dynamically and when it signs in.
	RedirectURIs []string `json:"redirectUris"`
}

// MarshalJSON writes missing lists as [] rather than null, so clients can
// always treat them as lists.
func (c MCPClient) MarshalJSON() ([]byte, error) {
	type plain MCPClient
	c.ClientIDs = orEmpty(c.ClientIDs)
	c.RedirectURIs = orEmpty(c.RedirectURIs)
	return json.Marshal(plain(c))
}

// orEmpty returns list, or an empty list when it is nil.
func orEmpty(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

// MCPClients is the list of allowed MCP client apps. Entries are URI
// patterns: a port of * matches any port, or none, and a path segment of *
// matches any one segment. The host must match exactly.
type MCPClients []MCPClient

// DefaultMCPClients are the apps allowed until a superadmin changes the list.
var DefaultMCPClients = MCPClients{
	{
		Name:         "Claude",
		ClientIDs:    []string{"https://claude.ai/oauth/mcp-oauth-client-metadata", "https://claude.ai/oauth/claude-code-client-metadata"},
		RedirectURIs: []string{"https://claude.ai/api/mcp/auth_callback"},
	},
	{
		Name:         "GitHub Copilot and VS Code",
		ClientIDs:    []string{"https://vscode.dev/oauth/client-metadata.json"},
		RedirectURIs: []string{"https://vscode.dev/redirect"},
	},
	{
		Name:         "ChatGPT",
		ClientIDs:    []string{"https://chatgpt.com/oauth/client.json", "https://chatgpt.com/oauth/*/client.json"},
		RedirectURIs: []string{"https://chatgpt.com/connector_platform_oauth_redirect", "https://chatgpt.com/connector/oauth/*"},
	},
	{
		Name:         "Cursor",
		RedirectURIs: []string{"cursor://anysphere.cursor-mcp/oauth/callback", "https://www.cursor.com/agents/mcp/oauth/callback"},
	},
	{
		// Desktop apps such as Claude Code, VS Code and Cursor receive the
		// code on the user's own computer, where no one else can read it.
		Name:         "Apps on the user's own computer",
		RedirectURIs: []string{"http://127.0.0.1:*/*", "http://localhost:*/*", "http://[::1]:*/*"},
	},
}

// Clone returns a deep copy of the list.
func (cs MCPClients) Clone() MCPClients {
	out := make(MCPClients, len(cs))
	for i, c := range cs {
		out[i] = MCPClient{Name: c.Name, ClientIDs: slices.Clone(c.ClientIDs), RedirectURIs: slices.Clone(c.RedirectURIs)}
	}
	return out
}

// AllowsClientID reports whether id is the client ID metadata document URL
// of an allowed app.
func (cs MCPClients) AllowsClientID(id string) bool {
	for _, c := range cs {
		for _, p := range c.ClientIDs {
			if MatchURIPattern(p, id) {
				return true
			}
		}
	}
	return false
}

// AllowsRedirect reports whether uri is a redirect URI of an allowed app.
func (cs MCPClients) AllowsRedirect(uri string) bool {
	for _, c := range cs {
		for _, p := range c.RedirectURIs {
			if MatchURIPattern(p, uri) {
				return true
			}
		}
	}
	return false
}

// Validate trims the list and checks every pattern.
func (cs MCPClients) Validate() error {
	for i := range cs {
		c := &cs[i]
		c.Name = strings.TrimSpace(c.Name)
		if c.Name == "" {
			return errors.New("every MCP client needs a name")
		}
		var err error
		if c.ClientIDs, err = cleanPatterns(c.ClientIDs, true); err != nil {
			return fmt.Errorf("%s: %w", c.Name, err)
		}
		if c.RedirectURIs, err = cleanPatterns(c.RedirectURIs, false); err != nil {
			return fmt.Errorf("%s: %w", c.Name, err)
		}
		if len(c.ClientIDs) == 0 && len(c.RedirectURIs) == 0 {
			return fmt.Errorf("%s: add a client ID URL or a redirect URI", c.Name)
		}
	}
	return nil
}

func cleanPatterns(list []string, httpsOnly bool) ([]string, error) {
	out := []string{}
	for _, p := range list {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		u, _, err := parsePattern(p)
		if err != nil {
			return nil, fmt.Errorf("%q is not a valid address", p)
		}
		if httpsOnly && u.Scheme != "https" {
			return nil, fmt.Errorf("client ID URL %q must use https", p)
		}
		switch u.Scheme {
		case "http", "https":
		case "javascript", "data", "file", "vbscript", "blob", "about":
			return nil, fmt.Errorf("%q uses a scheme that is never allowed", p)
		}
		if u.Scheme == "http" && !loopbackHost(u.Hostname()) {
			return nil, fmt.Errorf("%q: http is only allowed on the user's own computer (localhost)", p)
		}
		out = append(out, p)
	}
	return out, nil
}

func loopbackHost(h string) bool { return h == "localhost" || h == "127.0.0.1" || h == "::1" }

// parsePattern parses a URI pattern, whose port may be *.
func parsePattern(p string) (*url.URL, bool, error) {
	anyPort := false
	if scheme, rest, ok := strings.Cut(p, "://"); ok {
		authority, path, _ := strings.Cut(rest, "/")
		if a, found := strings.CutSuffix(authority, ":*"); found {
			anyPort = true
			p = scheme + "://" + a
			if strings.Contains(rest, "/") {
				p += "/" + path
			}
		}
	}
	u, err := url.Parse(p)
	if err != nil {
		return nil, false, err
	}
	if u.Scheme == "" || u.Host == "" || u.User != nil || u.Fragment != "" || strings.Contains(u.Host, "*") {
		return nil, false, errors.New("bad pattern")
	}
	return u, anyPort, nil
}

// MatchURIPattern reports whether raw matches pattern. Scheme and host must
// be equal, the port must be equal unless the pattern's port is *, and each
// path segment must be equal unless the pattern's segment is *. The query
// must be equal. URIs with user info or a fragment never match.
func MatchURIPattern(pattern, raw string) bool {
	p, anyPort, err := parsePattern(pattern)
	if err != nil {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	if !strings.EqualFold(p.Scheme, u.Scheme) || !strings.EqualFold(p.Hostname(), u.Hostname()) {
		return false
	}
	if !anyPort && p.Port() != u.Port() {
		return false
	}
	if p.RawQuery != u.RawQuery {
		return false
	}
	ps, us := strings.Split(p.EscapedPath(), "/"), strings.Split(u.EscapedPath(), "/")
	if len(ps) != len(us) {
		return false
	}
	for i := range ps {
		if ps[i] == "*" && us[i] != "." && us[i] != ".." {
			continue
		}
		if ps[i] != us[i] {
			return false
		}
	}
	return true
}
