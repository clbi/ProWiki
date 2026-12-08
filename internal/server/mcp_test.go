package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type bearerTransport struct{ token string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

func mcpSession(t *testing.T, url, token string) *mcp.ClientSession {
	t.Helper()
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	s, err := c.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: url + "/mcp", HTTPClient: &http.Client{Transport: bearerTransport{token}}}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func newToken(t *testing.T, c *apiClient, readOnly bool) string {
	t.Helper()
	var created struct{ Secret string }
	body := `{"name":"mcp","readOnly":` + map[bool]string{true: "true", false: "false"}[readOnly] + `}`
	if code := c.do("POST", "/api/v1/me/tokens", body, &created); code != http.StatusCreated {
		t.Fatalf("create token: %d", code)
	}
	return created.Secret
}

func toolNames(t *testing.T, s *mcp.ClientSession) []string {
	t.Helper()
	res, err := s.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range res.Tools {
		names = append(names, tl.Name)
	}
	return names
}

// call runs a tool and decodes its JSON result. It returns the text and
// whether the tool reported an error.
func call(t *testing.T, s *mcp.ClientSession, name string, args map[string]any, out any) (string, bool) {
	t.Helper()
	res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if !res.IsError && out != nil {
		if err := json.Unmarshal([]byte(text), out); err != nil {
			t.Fatalf("%s: %v: %s", name, err, text)
		}
	}
	return text, res.IsError
}

func TestMCPServer(t *testing.T) {
	h, pool := newAPIWithPool(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	admin := devLogin(t, h, "admin@example.com")
	alice := devLogin(t, h, "alice@example.com")
	bob := devLogin(t, h, "bob@example.com")
	var me struct{ User struct{ ID string } }
	alice.do("GET", "/api/v1/me", "", &me)
	admin.do("POST", "/api/v1/spaces", `{"key":"PROD","name":"Product","type":"product"}`, nil)
	admin.do("PUT", "/api/v1/spaces/PROD/members", `{"principalType":"user","principalId":"`+me.User.ID+`","role":"editor"}`, nil)
	var pg struct{ ID string }
	admin.do("POST", "/api/v1/spaces/PROD/pages", `{"title":"Checkout spec","body":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Pay with Swish."}]}]}}`, &pg)

	// Without a token, and with a session cookie, /mcp answers 401.
	for _, c := range []*apiClient{{t: t, h: h}, alice} {
		if code := c.do("POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, nil); code != http.StatusUnauthorized {
			t.Fatalf("no token: %d", code)
		}
	}

	s := mcpSession(t, srv.URL, newToken(t, alice, false))
	if names := toolNames(t, s); !slices.Contains(names, "create_item") || !slices.Contains(names, "get_page") || len(names) != 32 {
		t.Fatalf("tools: %v", names)
	}

	var spaces struct{ Spaces []struct{ Key string } }
	if call(t, s, "list_spaces", nil, &spaces); len(spaces.Spaces) != 1 || spaces.Spaces[0].Key != "PROD" {
		t.Fatalf("spaces: %+v", spaces)
	}
	var created struct{ Key, StatusName, URL string }
	if text, isErr := call(t, s, "create_item", map[string]any{"space": "PROD", "type": "story", "title": "Pay with Swish",
		"description": "As a buyer I want to pay with Swish.\n\n- works on mobile", "assignee": "me", "labels": []string{"payments"}}, &created); isErr ||
		created.Key != "PROD-1" || created.URL != "http://prowiki.test/spaces/PROD/items/PROD-1" {
		t.Fatalf("create: %s", text)
	}
	if text, isErr := call(t, s, "create_item", map[string]any{"space": "PROD", "type": "nope", "title": "x"}, nil); !isErr || !strings.Contains(text, "unknown item type") {
		t.Fatalf("bad type: %s", text)
	}
	var item struct {
		Key, Description, StatusName string
		Assignee                     struct{ Email string }
		CanMoveTo                    []string
		Labels                       []string
	}
	if text, _ := call(t, s, "get_item", map[string]any{"key": "PROD-1"}, &item); !strings.Contains(item.Description, "works on mobile") ||
		item.Assignee.Email != "alice@example.com" || len(item.CanMoveTo) == 0 || item.Labels[0] != "payments" {
		t.Fatalf("get item: %s", text)
	}
	if text, isErr := call(t, s, "transition_item", map[string]any{"key": "PROD-1", "status": item.CanMoveTo[0]}, &created); isErr || created.StatusName != item.CanMoveTo[0] {
		t.Fatalf("transition: %s", text)
	}
	if text, isErr := call(t, s, "update_item", map[string]any{"key": "PROD-1", "priority": "high", "dueDate": "2027-01-31"}, nil); isErr {
		t.Fatalf("update: %s", text)
	}
	if text, isErr := call(t, s, "add_comment", map[string]any{"key": "PROD-1", "body": "Needs a DPIA."}, nil); isErr {
		t.Fatalf("comment: %s", text)
	}
	if text, isErr := call(t, s, "add_comment", map[string]any{"pageId": pg.ID, "body": "Looks good."}, nil); isErr {
		t.Fatalf("page comment: %s", text)
	}
	// Pages and links.
	var page struct{ Title, Text, URL string }
	var newPage struct {
		ID, URL string
		Created bool
	}
	if text, isErr := call(t, s, "create_page", map[string]any{"space": "PROD", "title": "Swish runbook", "body": "# Setup\n\nGet a merchant id.", "parentId": pg.ID}, &newPage); isErr ||
		!newPage.Created || !strings.HasSuffix(newPage.URL, "/spaces/PROD/pages/"+newPage.ID) {
		t.Fatalf("create page: %s", text)
	}
	var edited struct {
		Updated bool
		Version int
	}
	if text, isErr := call(t, s, "update_page", map[string]any{"id": newPage.ID, "body": "Rotate the certificate yearly.", "mode": "append"}, &edited); isErr || !edited.Updated || edited.Version != 2 {
		t.Fatalf("update page: %s", text)
	}
	if text, _ := call(t, s, "get_page", map[string]any{"id": newPage.ID}, &page); !strings.Contains(page.Text, "merchant id") || !strings.Contains(page.Text, "certificate yearly") {
		t.Fatalf("appended page: %s", text)
	}
	if text, isErr := call(t, s, "update_page", map[string]any{"id": newPage.ID, "title": "Swish operations", "body": "Replaced."}, &edited); isErr || edited.Version != 3 {
		t.Fatalf("replace page: %s", text)
	}
	if text, _ := call(t, s, "get_page", map[string]any{"id": newPage.ID}, &page); page.Title != "Swish operations" || page.Text != "Replaced." {
		t.Fatalf("replaced page: %s", text)
	}
	call(t, s, "create_item", map[string]any{"space": "PROD", "type": "story", "title": "Refunds"}, &created)
	if text, isErr := call(t, s, "link_items", map[string]any{"key": "PROD-1", "type": "blocks", "target": created.Key}, nil); isErr {
		t.Fatalf("link: %s", text)
	}
	if text, isErr := call(t, s, "link_items", map[string]any{"key": "PROD-1", "type": "blocks", "target": "PROD-99"}, nil); !isErr {
		t.Fatalf("link to missing item: %s", text)
	}
	// Tools that call the item module directly report errors like the API.
	if text, _ := call(t, s, "transition_item", map[string]any{"key": "PROD-99", "status": "Done"}, nil); text != "not found, or you do not have access" {
		t.Fatalf("missing item: %q", text)
	}
	if text, isErr := call(t, s, "update_item", map[string]any{"key": "PROD-1", "priority": "urgent-ish"}, nil); !isErr || !strings.Contains(text, "priority") {
		t.Fatalf("invalid priority: %q", text)
	}

	var found struct {
		Items []struct{ Key, Priority string }
	}
	if text, _ := call(t, s, "query_items", map[string]any{"query": "priority = high", "space": "PROD"}, &found); len(found.Items) != 1 || found.Items[0].Key != "PROD-1" {
		t.Fatalf("query: %s", text)
	}
	var counted struct {
		Total struct{ Count int }
		Rows  []struct {
			Key   string
			Count int
		}
	}
	if text, _ := call(t, s, "count_items", map[string]any{"space": "PROD", "query": "priority = high", "by": "priority"}, &counted); counted.Total.Count != 1 || len(counted.Rows) != 1 || counted.Rows[0].Key != "high" {
		t.Fatalf("count: %s", text)
	}
	if text, isErr := call(t, s, "query_items", map[string]any{"query": "priority = = high"}, nil); !isErr {
		t.Fatalf("bad query: %s", text)
	}
	var hits struct {
		Results []struct{ Kind, Title, URL string }
	}
	if text, _ := call(t, s, "search", map[string]any{"query": "swish"}, &hits); len(hits.Results) < 2 {
		t.Fatalf("search: %s", text)
	}
	page = struct{ Title, Text, URL string }{}
	if text, _ := call(t, s, "get_page", map[string]any{"id": pg.ID}, &page); page.Text != "Pay with Swish." || !strings.HasSuffix(page.URL, "/spaces/PROD/pages/"+pg.ID) {
		t.Fatalf("page: %s", text)
	}
	if text, isErr := call(t, s, "list_risks", nil, nil); isErr {
		t.Fatalf("risks: %s", text)
	}
	if text, isErr := call(t, s, "list_controls", map[string]any{"space": "PROD"}, nil); isErr {
		t.Fatalf("controls: %s", text)
	}

	// Resources.
	res, err := s.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "prowiki://items/PROD-1"})
	if err != nil || !strings.Contains(res.Contents[0].Text, "Pay with Swish") {
		t.Fatalf("resource: %v %+v", err, res)
	}
	if _, err := s.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "prowiki://items/PROD-99"}); err == nil {
		t.Fatal("missing resource read")
	}

	// Changes are audited as MCP and made by the user.
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE source = 'mcp' AND actor_type = 'mcp' AND actor_id = $1`, me.User.ID).Scan(&n); err != nil || n < 4 {
		t.Fatalf("audit: %d %v", n, err)
	}

	// Bob sees nothing in PROD.
	bs := mcpSession(t, srv.URL, newToken(t, bob, false))
	if text, isErr := call(t, bs, "get_item", map[string]any{"key": "PROD-1"}, nil); !isErr || !strings.Contains(text, "not found") {
		t.Fatalf("bob: %s", text)
	}
	if text, isErr := call(t, bs, "get_page", map[string]any{"id": pg.ID}, nil); !isErr || !strings.Contains(text, "not found") {
		t.Fatalf("bob page: %s", text)
	}
	for _, tool := range []string{"query_items", "count_items"} {
		if text, isErr := call(t, bs, tool, map[string]any{"space": "PROD"}, nil); !isErr || !strings.Contains(text, "not found") {
			t.Fatalf("bob %s: %s", tool, text)
		}
	}
	var none struct {
		Items []any `json:"items"`
	}
	if text, _ := call(t, bs, "query_items", map[string]any{}, &none); len(none.Items) != 0 {
		t.Fatalf("bob all items: %s", text)
	}
	var noHits struct {
		Results []any `json:"results"`
	}
	if text, _ := call(t, bs, "search", map[string]any{"query": "swish"}, &noHits); len(noHits.Results) != 0 {
		t.Fatalf("bob search: %s", text)
	}
	if text, isErr := call(t, bs, "create_item", map[string]any{"space": "PROD", "type": "story", "title": "x"}, nil); !isErr {
		t.Fatalf("bob create: %s", text)
	}
	if text, isErr := call(t, bs, "update_page", map[string]any{"id": pg.ID, "body": "x"}, nil); !isErr {
		t.Fatalf("bob edits page: %s", text)
	}
	if text, isErr := call(t, bs, "create_page", map[string]any{"space": "PROD", "title": "x"}, nil); !isErr {
		t.Fatalf("bob creates page: %s", text)
	}

	// Read-only tokens only get read tools.
	ro := mcpSession(t, srv.URL, newToken(t, alice, true))
	if names := toolNames(t, ro); slices.Contains(names, "create_item") || !slices.Contains(names, "get_item") {
		t.Fatalf("read-only tools: %v", names)
	}
	if res, err := ro.CallTool(t.Context(), &mcp.CallToolParams{Name: "create_item", Arguments: map[string]any{}}); err == nil && !res.IsError {
		t.Fatal("read-only token created an item")
	}

	// Only members of chosen groups may change data.
	var grp struct{ ID string }
	if code := admin.do("POST", "/api/v1/groups", `{"name":"MCP writers"}`, &grp); code != http.StatusCreated {
		t.Fatalf("group: %d", code)
	}
	if code := admin.do("PUT", "/api/v1/admin/ai-settings", `{"mcpEnabled":true,"mcpWrite":true,"mcpWriteAccess":"nobody"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bad access: %d", code)
	}
	if code := admin.do("PUT", "/api/v1/admin/ai-settings", `{"mcpEnabled":true,"mcpWrite":true,"mcpWriteAccess":"groups","mcpWriteGroups":["`+grp.ID+`"]}`, nil); code != 200 {
		t.Fatalf("groups setting: %d", code)
	}
	aliceTok := newToken(t, alice, false)
	if names := toolNames(t, mcpSession(t, srv.URL, aliceTok)); slices.Contains(names, "create_item") || len(names) != 17 {
		t.Fatalf("not granted: %v", names)
	}
	if res, err := mcpSession(t, srv.URL, aliceTok).CallTool(t.Context(), &mcp.CallToolParams{Name: "create_item", Arguments: map[string]any{"space": "PROD", "type": "story", "title": "x"}}); err == nil && !res.IsError {
		t.Fatal("ungranted user created an item")
	}
	var grantInfo struct{ Write bool }
	if alice.do("GET", "/api/v1/mcp", "", &grantInfo); grantInfo.Write {
		t.Fatal("info says alice may write")
	}
	if code := admin.do("POST", "/api/v1/groups/"+grp.ID+"/members", `{"userId":"`+me.User.ID+`"}`, nil); code >= 300 {
		t.Fatalf("add member: %d", code)
	}
	if names := toolNames(t, mcpSession(t, srv.URL, aliceTok)); !slices.Contains(names, "update_page") || len(names) != 32 {
		t.Fatalf("granted: %v", names)
	}
	if alice.do("GET", "/api/v1/mcp", "", &grantInfo); !grantInfo.Write {
		t.Fatal("info says alice may not write")
	}

	// Admin switches.
	if code := alice.do("PUT", "/api/v1/admin/ai-settings", `{"mcpEnabled":true,"mcpWrite":false}`, nil); code != http.StatusForbidden {
		t.Fatalf("member changes settings: %d", code)
	}
	if code := admin.do("PUT", "/api/v1/admin/ai-settings", `{"mcpEnabled":true,"mcpWrite":false}`, nil); code != 200 {
		t.Fatalf("settings: %d", code)
	}
	if names := toolNames(t, mcpSession(t, srv.URL, newToken(t, alice, false))); slices.Contains(names, "update_item") || len(names) != 17 {
		t.Fatalf("write off: %v", names)
	}
	var info struct {
		Enabled, Write bool
		URL            string
		Tools          []struct{ Name string }
	}
	if alice.do("GET", "/api/v1/mcp", "", &info); !info.Enabled || info.Write || info.URL != "http://prowiki.test/mcp" || len(info.Tools) != 17 {
		t.Fatalf("info: %+v", info)
	}
	admin.do("PUT", "/api/v1/admin/ai-settings", `{"mcpEnabled":false}`, nil)
	tok := newToken(t, alice, false)
	if code := (&apiClient{t: t, h: h, bearer: tok}).do("POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, nil); code != http.StatusForbidden {
		t.Fatalf("mcp off: %d", code)
	}
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'settings.update'`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("settings audit: %d %v", n, err)
	}
}

// TestMCPDeniedIsLogged: tool calls skip the HTTP middleware, so a refused
// call is written to the security log by the MCP server itself.
func TestMCPDeniedIsLogged(t *testing.T) {
	h, pool := newAPIWithPool(t)
	srv := httptest.NewServer(h)
	defer srv.Close()
	admin := devLogin(t, h, "admin@example.com")
	bob := devLogin(t, h, "bob@example.com")
	var me struct{ User struct{ ID string } }
	bob.do("GET", "/api/v1/me", "", &me)
	admin.do("POST", "/api/v1/spaces", `{"key":"PROD","name":"Product","type":"product"}`, nil)
	admin.do("PUT", "/api/v1/spaces/PROD/members", `{"principalType":"user","principalId":"`+me.User.ID+`","role":"viewer"}`, nil)
	admin.do("POST", "/api/v1/spaces/PROD/items", `{"type":"story","title":"Pay with Swish"}`, nil)

	s := mcpSession(t, srv.URL, newToken(t, bob, false))
	if text, isErr := call(t, s, "update_item", map[string]any{"key": "PROD-1", "priority": "high"}, nil); !isErr {
		t.Fatalf("viewer updated an item: %s", text)
	}
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM security_events WHERE event = 'access.denied'
		AND actor_id = $1 AND actor_type = 'mcp' AND details->>'tool' = 'update_item'`, me.User.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("access.denied events: %d %v", n, err)
	}
}
