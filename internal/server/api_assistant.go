package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/clbi/prowiki/internal/ai"
	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/settings"
	"github.com/clbi/prowiki/internal/tools"
)

// In-app assistant (spec 8.1, backlog G-16): a chat that uses the tool
// registry as the signed-in user, streams its answer as server-sent events,
// and turns tool calls that change data into proposals the user confirms.

// ProviderFactory builds the model provider from the AI settings.
type ProviderFactory func(ctx context.Context, s settings.AI) (ai.Provider, error)

func defaultProvider(ctx context.Context, s settings.AI, keys ai.Keys) (ai.Provider, error) {
	if !s.AssistantReady() {
		return nil, ai.ErrNotConfigured
	}
	switch s.Provider {
	case settings.ProviderAnthropic:
		return ai.NewAnthropic(keys.Anthropic, s.Model, s.BaseURL)
	case settings.ProviderOpenAI:
		return ai.NewOpenAI(keys.OpenAI, s.Model, s.BaseURL)
	case settings.ProviderAzureOpenAI:
		return ai.NewAzureOpenAI(keys.AzureOpenAI, s.Model, s.BaseURL)
	}
	return ai.NewBedrock(ctx, s.BedrockRegion, s.BedrockModel)
}

const (
	maxToolResultChars = 24000
	maxChatMessages    = 200
)

func (a *api) assistantRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/assistant", a.handleAssistantInfo)
	mux.HandleFunc("POST /api/v1/assistant/chat", a.handleAssistantChat)
	mux.HandleFunc("GET /api/v1/admin/ai-runs", a.handleListAIRuns)
}

func (a *api) handleAssistantInfo(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireUser(w, r); !ok {
		return
	}
	s, err := settings.GetAI(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"enabled": s.AssistantReady(), "model": s.ActiveModel()})
}

type chatContext struct {
	SpaceKey string `json:"spaceKey"`
	PageID   string `json:"pageId"`
	ItemKey  string `json:"itemKey"`
}

type chatRequest struct {
	Messages  []ai.Message    `json:"messages"`
	Context   *chatContext    `json:"context"`
	Pending   *ai.Pending     `json:"pending"`
	Decisions map[string]bool `json:"decisions"`
}

// sseSink writes loop progress as server-sent events.
type sseSink struct {
	mu sync.Mutex
	w  http.ResponseWriter
	rc *http.ResponseController
}

func (s *sseSink) send(event string, data any) {
	b, err := json.Marshal(data)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, b)
	_ = s.rc.Flush()
}

func (s *sseSink) Text(d string)       { s.send("text", map[string]string{"delta": d}) }
func (s *sseSink) Tool(e ai.ToolEvent) { s.send("tool", e) }

func (a *api) handleAssistantChat(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	cfg, err := settings.GetAI(ctx, a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !cfg.AssistantReady() {
		httpx.WriteError(w, http.StatusForbidden, "assistant_disabled", "the assistant is not turned on")
		return
	}
	var req chatRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if len(req.Messages) == 0 || len(req.Messages) > maxChatMessages {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", fmt.Sprintf("send 1 to %d messages", maxChatMessages))
		return
	}
	for _, m := range req.Messages {
		if (m.Role != ai.RoleUser && m.Role != ai.RoleAssistant) || len(m.Content) == 0 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "each message needs a role (user or assistant) and content")
			return
		}
	}
	if (req.Pending == nil) != (req.Decisions == nil) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", "pending and decisions go together")
		return
	}
	provider, err := a.aiProvider(ctx, cfg)
	if err != nil {
		a.log.ErrorContext(ctx, "assistant provider", "error", err)
		httpx.WriteError(w, http.StatusServiceUnavailable, "provider_unavailable", "the AI model is not reachable: "+err.Error())
		return
	}

	p.AI = true
	actor := audit.Actor{ID: &p.User.ID, Type: audit.ActorAI, Source: audit.SourceAI}
	asUser := auth.WithPrincipal(audit.WithActor(ctx, actor), p)
	env := tools.Env{Caller: apiCaller{handler: a.mux}, DB: a.pool, BaseURL: a.baseURL}
	autoApply := map[string]bool{}
	for _, n := range cfg.AutoApply {
		autoApply[n] = true
	}
	var loopTools []ai.Tool
	crmRole, err := authz.BestCRMRole(ctx, a.pool, p)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for _, t := range tools.Available(!p.ReadOnly, crmRole) {
		loopTools = append(loopTools, ai.Tool{Spec: ai.ToolSpec{Name: t.Name, Description: t.Description, Schema: t.Schema}, Title: t.Title, Write: t.Write})
	}
	loop := &ai.Loop{
		Provider:  provider,
		System:    a.assistantPrompt(p, req.Context),
		Tools:     loopTools,
		MaxSteps:  12,
		MaxTokens: 4096,
		Confirm:   func(name string) bool { return !autoApply[name] },
		Exec: func(ctx context.Context, name string, input json.RawMessage) (string, bool) {
			t, ok := tools.Get(name)
			if !ok {
				return "unknown tool", true
			}
			ctx = auth.WithPrincipal(audit.WithActor(ctx, actor), p)
			out, err := t.Run(ctx, env, input)
			if err != nil {
				return a.toolErrorText(ctx, name, err), true
			}
			b, err := json.Marshal(out)
			if err != nil {
				return "internal error", true
			}
			if len(b) > maxToolResultChars {
				return strings.ToValidUTF8(string(b[:maxToolResultChars]), "") + "\n[truncated: ask for something narrower]", false
			}
			return string(b), false
		},
	}

	runID, err := a.startAIRun(ctx, p.User.ID, provider, lastUserText(req.Messages))
	if err != nil {
		a.fail(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	sink := &sseSink{w: w, rc: http.NewResponseController(w)}
	sink.send("run", map[string]string{"id": runID})

	var res ai.Result
	if req.Pending != nil {
		res, err = loop.Resume(asUser, req.Messages, *req.Pending, req.Decisions, sink)
	} else {
		res, err = loop.Run(asUser, req.Messages, sink)
	}
	status := "completed"
	errText := ""
	switch {
	case err != nil:
		status, errText = "failed", err.Error()
		msg := "The AI model call failed."
		if errors.Is(err, ai.ErrBadResume) {
			msg = "This conversation cannot continue. Start a new one."
		}
		a.log.WarnContext(ctx, "assistant run failed", "error", err, "run", runID)
		sink.send("error", map[string]string{"message": msg})
	case res.Pending != nil:
		status = "awaiting_confirmation"
	}
	a.finishAIRun(context.WithoutCancel(ctx), runID, status, res, errText)
	if err == nil {
		sink.send("done", map[string]any{"messages": res.Messages, "pending": res.Pending, "usage": res.Usage})
	}
}

func (a *api) aiProvider(ctx context.Context, s settings.AI) (ai.Provider, error) {
	if a.newProvider != nil {
		return a.newProvider(ctx, s)
	}
	return defaultProvider(ctx, s, a.aiKeys())
}

func (a *api) assistantPrompt(p auth.Principal, c *chatContext) string {
	var b strings.Builder
	fmt.Fprintf(&b, `You are the assistant in ProWiki, a process wiki with issue tracking, workflows and GRC (risks, controls, ISMS/PIMS).
You help %s (%s). Today is %s.
- Use the tools to look things up instead of guessing. Refer to items by key and link pages and items with the url values from tool results, as Markdown links.
- You see and change only what this user may, and spaces that opted out of AI are hidden from you.
- Tools that change data are shown to the user as proposals to confirm. Propose a change only when the user asked for it or clearly wants it. If the user declines, do not try again.
- Answer in the language the user writes in. Be brief and use Markdown.
`, p.User.DisplayName, p.User.Email, time.Now().Format("Monday 2 January 2006"))
	if c != nil {
		switch {
		case c.ItemKey != "":
			fmt.Fprintf(&b, "The user is looking at item %s. \"This\" probably means that item.\n", c.ItemKey)
		case c.PageID != "":
			fmt.Fprintf(&b, "The user is looking at the page with id %s in space %s. \"This\" probably means that page.\n", c.PageID, c.SpaceKey)
		case c.SpaceKey != "":
			fmt.Fprintf(&b, "The user is in space %s.\n", c.SpaceKey)
		}
	}
	return b.String()
}

func lastUserText(msgs []ai.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != ai.RoleUser {
			continue
		}
		for _, b := range msgs[i].Content {
			if b.Text != "" {
				r := []rune(b.Text)
				if len(r) > 500 {
					return string(r[:500])
				}
				return b.Text
			}
		}
	}
	return ""
}

func (a *api) startAIRun(ctx context.Context, userID string, p ai.Provider, prompt string) (string, error) {
	var id string
	err := a.pool.QueryRow(ctx, `INSERT INTO ai_runs (user_id, provider, model, status, prompt) VALUES ($1, $2, $3, 'running', $4) RETURNING id`,
		userID, p.Name(), p.Model(), prompt).Scan(&id)
	return id, err
}

func (a *api) finishAIRun(ctx context.Context, id, status string, res ai.Result, errText string) {
	calls := res.Calls
	if calls == nil {
		calls = []ai.ToolCall{}
	}
	if _, err := a.pool.Exec(ctx, `UPDATE ai_runs SET status = $2, tool_calls = $3, input_tokens = $4, output_tokens = $5, error = $6, finished_at = now()
		WHERE id = $1`, id, status, calls, res.Usage.InputTokens, res.Usage.OutputTokens, errText); err != nil {
		a.log.ErrorContext(ctx, "finish ai run", "error", err, "run", id)
	}
}

type aiRun struct {
	ID           string        `json:"id"`
	UserName     string        `json:"userName"`
	Provider     string        `json:"provider"`
	Model        string        `json:"model"`
	Status       string        `json:"status"`
	Prompt       string        `json:"prompt"`
	ToolCalls    []ai.ToolCall `json:"toolCalls"`
	InputTokens  int           `json:"inputTokens"`
	OutputTokens int           `json:"outputTokens"`
	Error        string        `json:"error"`
	StartedAt    time.Time     `json:"startedAt"`
	FinishedAt   *time.Time    `json:"finishedAt"`
}

func (a *api) handleListAIRuns(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireSuperadmin(w, r); !ok {
		return
	}
	rows, err := a.pool.Query(r.Context(), `
		SELECT r.id, coalesce(u.display_name, ''), r.provider, r.model, r.status, r.prompt, r.tool_calls,
			r.input_tokens, r.output_tokens, r.error, r.started_at, r.finished_at
		FROM ai_runs r LEFT JOIN users u ON u.id = r.user_id
		ORDER BY r.started_at DESC LIMIT 100`)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer rows.Close()
	runs := []aiRun{}
	for rows.Next() {
		var x aiRun
		if err := rows.Scan(&x.ID, &x.UserName, &x.Provider, &x.Model, &x.Status, &x.Prompt, &x.ToolCalls,
			&x.InputTokens, &x.OutputTokens, &x.Error, &x.StartedAt, &x.FinishedAt); err != nil {
			a.fail(w, r, err)
			return
		}
		runs = append(runs, x)
	}
	if err := rows.Err(); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"runs": runs})
}
