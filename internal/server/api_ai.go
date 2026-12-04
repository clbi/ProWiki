package server

import (
	"net/http"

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
	if _, ok := requireUser(w, r); !ok {
		return
	}
	s, err := settings.GetAI(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"enabled": s.MCPEnabled,
		"write":   s.MCPWrite,
		"url":     a.baseURL + "/mcp",
		"tools":   toolInfos(tools.Available(s.MCPWrite)),
	})
}

func (a *api) handleGetAISettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	s, err := settings.GetAI(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, s)
}

func (a *api) handleSetAISettings(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	s, err := settings.GetAI(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !httpx.DecodeJSON(w, r, &s) {
		return
	}
	if err := settings.Set(r.Context(), a.pool, settings.AIKey, s, p.User.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, s)
}
