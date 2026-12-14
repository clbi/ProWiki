package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/security"
	"github.com/clbi/prowiki/internal/settings"
	"github.com/clbi/prowiki/internal/tools"
)

// MCP server (spec 8.2, ADR 0007, backlog G-14): Streamable HTTP at /mcp,
// authenticated with personal API tokens. Tools and resources come from the
// tool registry and act as the token's user through the REST API.

const mcpInstructions = `ProWiki is a process wiki with issue tracking, workflows and GRC (risks, controls, ISMS/PIMS).
Content lives in spaces (list_spaces). Spaces hold wiki pages (get_page, by id) and items such as stories, tasks, bugs,
ideas, risks and control tests (get_item, by key such as PROD-12). Use search for free text and query_items for
structured filters (count_items for counts and breakdowns). Risk work: list_risks, get_risk_matrix, assess_risk and
decide_risk_acceptance; controls and compliance: list_controls, get_control, create_control, update_control, link_control,
list_frameworks, get_soa, set_applicability and compliance_overview; get_annual_wheel shows recurring work. Members of
CRM spaces (space type crm) also get crm_* tools for organizations, contacts, deals and activities in those spaces. Everything you see and do is limited by the permissions of the user whose token you use, and
every change is recorded in the audit log as made through MCP.`

type mcpCtxKey struct{}

type mcpRequest struct {
	principal auth.Principal
	writes    bool
	crmRole   authz.Role
}

// mcpHandler returns the /mcp endpoint. api is the handler for /api/v1
// routes that tools call.
func (a *api) mcpHandler(apiHandler http.Handler) http.Handler {
	h := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		req, _ := r.Context().Value(mcpCtxKey{}).(mcpRequest)
		return a.newMCPServer(req, apiHandler)
	}, &mcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
		// Every request needs a bearer token, which a browser tricked by DNS
		// rebinding cannot send, and the protection would reject clients that
		// reach ProWiki through a reverse proxy on localhost.
		DisableLocalhostProtection: true,
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := auth.PrincipalFrom(r.Context())
		if !ok || (p.TokenID == "" && !p.Entra) {
			w.Header().Set("WWW-Authenticate", auth.MCPChallenge(a.baseURL, ""))
			httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated", "sign in with OAuth or use a personal API token as bearer token")
			return
		}
		s, err := settings.GetAI(r.Context(), a.pool)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if !s.MCPEnabled {
			httpx.WriteError(w, http.StatusForbidden, "mcp_disabled", "an administrator has turned the MCP server off")
			return
		}
		p.AI = true // spaces that opted out of AI stay hidden
		crmRole, err := authz.BestCRMRole(r.Context(), a.pool, p)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		req := mcpRequest{principal: p, writes: s.MCPWriteAllowed(p.GroupIDs) && !p.ReadOnly, crmRole: crmRole}
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), mcpCtxKey{}, req)))
	})
}

func (a *api) newMCPServer(req mcpRequest, apiHandler http.Handler) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "prowiki", Title: "ProWiki", Version: a.version}, &mcp.ServerOptions{
		Instructions: mcpInstructions,
	})
	env := tools.Env{Caller: apiCaller{handler: apiHandler}, DB: a.pool, BaseURL: a.baseURL}
	actor := audit.Actor{ID: &req.principal.User.ID, Type: audit.ActorMCP, Source: audit.SourceMCP}
	asUser := func(ctx context.Context) context.Context {
		return auth.WithPrincipal(audit.WithActor(ctx, actor), req.principal)
	}

	for _, t := range tools.Available(req.writes, req.crmRole) {
		destructive := t.Write
		s.AddTool(&mcp.Tool{
			Name:        t.Name,
			Title:       t.Title,
			Description: t.Description,
			InputSchema: t.Schema,
			Annotations: &mcp.ToolAnnotations{Title: t.Title, ReadOnlyHint: !t.Write, DestructiveHint: &destructive, OpenWorldHint: new(false)},
		}, func(ctx context.Context, r *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			ctx = asUser(ctx)
			out, err := t.Run(ctx, env, r.Params.Arguments)
			if err != nil {
				return a.toolError(ctx, t.Name, err), nil
			}
			text, err := json.MarshalIndent(out, "", " ")
			if err != nil {
				return nil, err
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(text)}}}, nil
		})
	}

	readJSON := func(ctx context.Context, uri, tool string, args map[string]string) (*mcp.ReadResourceResult, error) {
		t, _ := tools.Get(tool)
		raw, _ := json.Marshal(args)
		ctx = asUser(ctx)
		out, err := t.Run(ctx, env, raw)
		if err != nil {
			var te *tools.Error
			if errors.As(err, &te) && te.Status == http.StatusNotFound {
				return nil, mcp.ResourceNotFoundError(uri)
			}
			return nil, fmt.Errorf("%s", a.toolError(ctx, tool, err).Content[0].(*mcp.TextContent).Text)
		}
		text, err := json.MarshalIndent(out, "", " ")
		if err != nil {
			return nil, err
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "application/json", Text: string(text)}}}, nil
	}
	s.AddResource(&mcp.Resource{URI: "prowiki://spaces", Name: "spaces", Title: "Spaces", Description: "The spaces you can see.", MIMEType: "application/json"},
		func(ctx context.Context, r *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return readJSON(ctx, r.Params.URI, "list_spaces", nil)
		})
	s.AddResourceTemplate(&mcp.ResourceTemplate{URITemplate: "prowiki://pages/{id}", Name: "page", Title: "Wiki page", MIMEType: "application/json",
		Description: "A wiki page by id, with its text."},
		func(ctx context.Context, r *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			id, _ := strings.CutPrefix(r.Params.URI, "prowiki://pages/")
			return readJSON(ctx, r.Params.URI, "get_page", map[string]string{"id": id})
		})
	s.AddResourceTemplate(&mcp.ResourceTemplate{URITemplate: "prowiki://items/{key}", Name: "item", Title: "Item", MIMEType: "application/json",
		Description: "An item by key, such as PROD-12."},
		func(ctx context.Context, r *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			key, _ := strings.CutPrefix(r.Params.URI, "prowiki://items/")
			return readJSON(ctx, r.Params.URI, "get_item", map[string]string{"key": key})
		})
	return s
}

// toolError turns a failed tool call into a result the model can read.
func (a *api) toolError(ctx context.Context, tool string, err error) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: a.toolErrorText(ctx, tool, err)}}}
}

// toolErrorText explains a failed tool call to a model without revealing
// internals; unexpected errors are logged. Tool calls do not pass the HTTP
// middleware that writes the security log, so a refusal (403) is logged
// here as access.denied, as it is for a REST request.
func (a *api) toolErrorText(ctx context.Context, tool string, err error) string {
	var te *tools.Error
	var ae *tools.ArgumentError
	switch {
	case errors.As(err, &te):
		if te.Status == http.StatusNotFound {
			return "not found, or you do not have access"
		}
		if te.Status == http.StatusForbidden {
			a.logToolDenied(ctx, tool)
		}
		return te.Error()
	case errors.As(err, &ae):
		return ae.Error()
	}
	a.log.ErrorContext(ctx, "tool failed", "tool", tool, "error", err)
	return "internal error"
}

// logToolDenied records a refused tool call in the security log, with the
// actor in ctx (MCP or the assistant) and the tool's name.
func (a *api) logToolDenied(ctx context.Context, tool string) {
	ctx = context.WithoutCancel(ctx)
	actor, _ := audit.ActorFrom(ctx)
	ev := security.Event{Category: security.CategoryAccess, Event: "access.denied", Severity: security.SeverityLow,
		Message: security.Describe("access.denied"), ActorID: actor.ID, ActorType: string(actor.Type), Details: map[string]any{"tool": tool}}
	if err := security.Log(ctx, a.pool, ev); err != nil {
		a.log.ErrorContext(ctx, "write security log", "error", err)
	}
}

// apiCaller runs REST API requests in-process, as the principal in the
// request context, without going through authentication again.
type apiCaller struct {
	handler http.Handler
}

func (c apiCaller) Call(ctx context.Context, method, path string, body any) (out json.RawMessage, err error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "/api/v1"+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	rec := &bufferWriter{header: http.Header{}, status: http.StatusOK}
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panic in %s %s: %v", method, path, v)
		}
	}()
	c.handler.ServeHTTP(rec, req)
	if rec.status >= 300 {
		var e struct {
			Error httpx.Error `json:"error"`
		}
		_ = json.Unmarshal(rec.body.Bytes(), &e)
		return nil, &tools.Error{Status: rec.status, Code: e.Error.Code, Message: e.Error.Message}
	}
	return rec.body.Bytes(), nil
}

type bufferWriter struct {
	header      http.Header
	status      int
	wroteHeader bool
	body        bytes.Buffer
}

func (b *bufferWriter) Header() http.Header { return b.header }

func (b *bufferWriter) WriteHeader(code int) {
	if !b.wroteHeader {
		b.status, b.wroteHeader = code, true
	}
}

func (b *bufferWriter) Write(p []byte) (int, error) {
	b.wroteHeader = true
	return b.body.Write(p)
}
