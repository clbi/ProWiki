// Package tools is the registry of actions that AI clients can take in
// ProWiki (ADR 0007, backlog G-13). The MCP server and the in-app assistant
// both build on it, so they offer the same tools.
//
// Tools act as the calling user and go through exactly the same permission
// checks, validation and audit logging as the web UI. Item, risk and
// control tools call those modules directly (direct.go); the others call
// the REST API in-process through a Caller.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/spaces"
)

// Caller performs a REST API request as the user in ctx and returns the
// decoded JSON response. path is relative to /api/v1 and may carry a query
// string. A response with a non-2xx status is returned as an *Error.
type Caller interface {
	Call(ctx context.Context, method, path string, body any) (json.RawMessage, error)
}

// Error is a failed API call.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("request failed with status %d", e.Status)
}

// Env is what a tool runs with.
type Env struct {
	Caller Caller
	// DB is the database, for tools that call domain modules directly
	// (items, risks and controls; see direct.go).
	DB *pgxpool.Pool
	// BaseURL is the public URL of ProWiki, used for links in results. It may be empty.
	BaseURL string

	// crm is the CRM space a CRM tool works in (inCRMSpace opens it).
	crm spaces.Opened
}

func (e Env) call(ctx context.Context, method, path string, body any, out any) error {
	raw, err := e.Caller.Call(ctx, method, path, body)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (e Env) link(path string) string {
	if e.BaseURL == "" {
		return ""
	}
	return e.BaseURL + path
}

// Tool is one action.
type Tool struct {
	Name        string
	Title       string
	Description string
	// Write is true for tools that change data. An admin can turn them off,
	// and read-only tokens never see them.
	Write bool
	// CRM is the CRM action a CRM tool does (authz.CRMView or CRMEdit).
	// Users whose CRM role doesn't allow it never see the tool. Zero for
	// tools outside the CRM.
	CRM authz.CRMAction
	// Schema is the JSON Schema (2020-12) of the arguments object.
	Schema map[string]any
	// Run executes the tool. args is the raw arguments object.
	Run func(ctx context.Context, env Env, args json.RawMessage) (any, error)
}

// ArgumentError reports invalid tool arguments.
type ArgumentError struct{ Msg string }

func (e *ArgumentError) Error() string { return e.Msg }

func argErr(format string, a ...any) error { return &ArgumentError{Msg: fmt.Sprintf(format, a...)} }

// All returns every tool, read tools first.
func All() []Tool {
	return registry
}

// Get returns the tool with the given name.
func Get(name string) (Tool, bool) {
	for _, t := range registry {
		if t.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

// registry holds every tool, read tools first within each group.
var registry = slices.Concat(coreTools, grcTools, testTools, crmTools)

// Available returns the tools a caller may use: only the read tools when
// writes are off, and CRM tools only up to the caller's highest role in a
// CRM space (authz.BestCRMRole; none outside CRM spaces).
func Available(writes bool, crmRole authz.Role) []Tool {
	var out []Tool
	for _, t := range registry {
		if t.Write && !writes {
			continue
		}
		if t.CRM != 0 && !authz.CRMAllows(crmRole, t.CRM) {
			continue
		}
		out = append(out, t)
	}
	return out
}

// decode parses args into v, treating empty args as an empty object.
func decode(args json.RawMessage, v any) error {
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	if err := json.Unmarshal(args, v); err != nil {
		return argErr("invalid arguments: %v", err)
	}
	return nil
}

func required(name, value string) error {
	if strings.TrimSpace(value) == "" {
		return argErr("%s is required", name)
	}
	return nil
}

func esc(s string) string { return url.PathEscape(strings.TrimSpace(s)) }

// object builds a JSON Schema object with the given properties.
func object(props map[string]any, req ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(req) > 0 {
		s["required"] = req
	}
	return s
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func integer(desc string, minimum, maximum int) map[string]any {
	return map[string]any{"type": "integer", "description": desc, "minimum": minimum, "maximum": maximum}
}

func strList(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
}

func boolean(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

func number(desc string) map[string]any { return map[string]any{"type": "number", "description": desc} }

func enum(desc string, values ...string) map[string]any {
	return map[string]any{"type": "string", "enum": values, "description": desc}
}
