package server

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/ai"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/settings"
	"github.com/clbi/prowiki/internal/testdb"
)

// fakeModel answers each request with the result of next.
type fakeModel struct {
	mu   sync.Mutex
	next func(req ai.Request) ai.Message
	reqs []ai.Request
}

func (f *fakeModel) Name() string  { return "fake" }
func (f *fakeModel) Model() string { return "fake-model" }
func (f *fakeModel) Converse(_ context.Context, req ai.Request, onText func(string)) (ai.Response, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	f.mu.Unlock()
	m := f.next(req)
	for _, b := range m.Content {
		if b.Text != "" {
			onText(b.Text)
		}
	}
	return ai.Response{Message: m, Usage: ai.Usage{InputTokens: 100, OutputTokens: 20}}, nil
}

func lastToolResult(req ai.Request) *ai.ToolResult {
	last := req.Messages[len(req.Messages)-1]
	for _, b := range last.Content {
		if b.ToolResult != nil {
			return b.ToolResult
		}
	}
	return nil
}

type sseEvent struct {
	Event string
	Data  json.RawMessage
}

// chat posts to the assistant and returns the events, or the status code
// when the response is not a stream.
func chat(t *testing.T, c *apiClient, body any) ([]sseEvent, int) {
	t.Helper()
	b, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", "/api/v1/assistant/chat", strings.NewReader(string(b)))
	r.AddCookie(c.cookie)
	r.Header.Set(auth.CSRFHeader, "1")
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, r)
	if rec.Header().Get("Content-Type") != "text/event-stream" {
		return nil, rec.Code
	}
	var out []sseEvent
	var ev sseEvent
	sc := bufio.NewScanner(rec.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			ev.Event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			ev.Data = json.RawMessage(strings.TrimPrefix(line, "data: "))
		case line == "":
			out = append(out, ev)
			ev = sseEvent{}
		}
	}
	return out, rec.Code
}

type chatDone struct {
	Messages []ai.Message
	Pending  *ai.Pending
}

func doneOf(t *testing.T, events []sseEvent) chatDone {
	t.Helper()
	for _, e := range events {
		if e.Event == "done" {
			var d chatDone
			if err := json.Unmarshal(e.Data, &d); err != nil {
				t.Fatal(err)
			}
			return d
		}
	}
	t.Fatalf("no done event: %+v", events)
	return chatDone{}
}

func userMsg(text string) ai.Message {
	return ai.Message{Role: ai.RoleUser, Content: []ai.Block{{Text: text}}}
}

func TestAssistant(t *testing.T) {
	pool := testdb.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DevMode: true, DefaultRole: "member", BootstrapAdminEmail: "admin@example.com"}
	model := &fakeModel{}
	var gotSettings settings.AI
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: auth.NewService(cfg, pool, log), Frontend: http.NotFoundHandler(), Version: "test",
		MembersCanCreateSpaces: true, BaseURL: cfg.BaseURL, AIProvider: func(_ context.Context, s settings.AI) (ai.Provider, error) {
			gotSettings = s
			return model, nil
		}})

	admin := devLogin(t, h, "admin@example.com")
	alice := devLogin(t, h, "alice@example.com")
	var me struct{ User struct{ ID string } }
	alice.do("GET", "/api/v1/me", "", &me)
	for _, key := range []string{"PROD", "HR"} {
		admin.do("POST", "/api/v1/spaces", `{"key":"`+key+`","name":"`+key+`","type":"product"}`, nil)
		admin.do("PUT", "/api/v1/spaces/"+key+"/members", `{"principalType":"user","principalId":"`+me.User.ID+`","role":"editor"}`, nil)
	}
	admin.do("POST", "/api/v1/spaces/HR/items", `{"type":"task","title":"Salary review"}`, nil)

	// Off until an admin picks a model.
	var info struct{ Enabled bool }
	if alice.do("GET", "/api/v1/assistant", "", &info); info.Enabled {
		t.Fatal("assistant on by default")
	}
	if _, code := chat(t, alice, map[string]any{"messages": []ai.Message{userMsg("hi")}}); code != http.StatusForbidden {
		t.Fatalf("disabled chat: %d", code)
	}
	if code := admin.do("PUT", "/api/v1/admin/ai-settings", `{"mcpEnabled":true,"mcpWrite":true,"assistantEnabled":true}`, nil); code != http.StatusBadRequest {
		t.Fatalf("enable without model: %d", code)
	}
	if code := admin.do("PUT", "/api/v1/admin/ai-settings", `{"mcpEnabled":true,"mcpWrite":true,"assistantEnabled":true,"bedrockRegion":"eu-north-1","bedrockModel":"m","autoApply":["get_item"]}`, nil); code != http.StatusBadRequest {
		t.Fatalf("auto-apply a read tool: %d", code)
	}
	if code := admin.do("PUT", "/api/v1/admin/ai-settings", `{"mcpEnabled":true,"mcpWrite":true,"assistantEnabled":true,"bedrockRegion":"eu-north-1","bedrockModel":"eu.anthropic.claude"}`, nil); code != 200 {
		t.Fatalf("enable: %d", code)
	}
	if alice.do("GET", "/api/v1/assistant", "", &info); !info.Enabled {
		t.Fatal("assistant not enabled")
	}

	// HR opts out of AI.
	if code := admin.do("PATCH", "/api/v1/spaces/HR", `{"aiEnabled":false}`, nil); code != 200 {
		t.Fatalf("opt out: %d", code)
	}

	// A read tool runs at once; the answer streams.
	model.next = func(req ai.Request) ai.Message {
		if r := lastToolResult(req); r != nil {
			return ai.Message{Role: ai.RoleAssistant, Content: []ai.Block{{Text: "Spaces: " + r.Content}}}
		}
		return ai.Message{Role: ai.RoleAssistant, Content: []ai.Block{{ToolUse: &ai.ToolUse{ID: "t1", Name: "list_spaces", Input: json.RawMessage(`{}`)}}}}
	}
	events, code := chat(t, alice, map[string]any{"messages": []ai.Message{userMsg("Which spaces?")}, "context": map[string]string{"itemKey": "PROD-1"}})
	if code != 200 {
		t.Fatalf("chat: %d", code)
	}
	var text strings.Builder
	var toolEvents []string
	for _, e := range events {
		switch e.Event {
		case "text":
			var d struct{ Delta string }
			_ = json.Unmarshal(e.Data, &d)
			text.WriteString(d.Delta)
		case "tool":
			var d ai.ToolEvent
			_ = json.Unmarshal(e.Data, &d)
			toolEvents = append(toolEvents, d.Name+":"+d.Status)
		}
	}
	if !strings.Contains(text.String(), "PROD") || strings.Contains(text.String(), "HR") {
		t.Fatalf("answer: %s", text.String())
	}
	if strings.Join(toolEvents, ",") != "list_spaces:running,list_spaces:done" {
		t.Fatalf("tool events: %v", toolEvents)
	}
	if gotSettings.BedrockModel != "eu.anthropic.claude" || !strings.Contains(model.reqs[0].System, "item PROD-1") || !strings.Contains(model.reqs[0].System, "alice@example.com") {
		t.Fatalf("system prompt: %s", model.reqs[0].System)
	}
	if done := doneOf(t, events); len(done.Messages) != 4 || done.Pending != nil {
		t.Fatalf("done: %+v", done)
	}

	// Opted-out spaces are hidden from tools, even for admins.
	model.reqs = nil
	model.next = func(req ai.Request) ai.Message {
		if r := lastToolResult(req); r != nil {
			return ai.Message{Role: ai.RoleAssistant, Content: []ai.Block{{Text: r.Content}}}
		}
		return ai.Message{Role: ai.RoleAssistant, Content: []ai.Block{{ToolUse: &ai.ToolUse{ID: "t1", Name: "get_item", Input: json.RawMessage(`{"key":"HR-1"}`)}}}}
	}
	chat(t, admin, map[string]any{"messages": []ai.Message{userMsg("Show HR-1")}})
	if r := lastToolResult(model.reqs[1]); r == nil || !r.IsError || !strings.Contains(r.Content, "not found") {
		t.Fatalf("opted-out item: %+v", r)
	}

	// A write becomes a proposal; nothing changes until the user confirms.
	model.next = func(req ai.Request) ai.Message {
		if r := lastToolResult(req); r != nil {
			return ai.Message{Role: ai.RoleAssistant, Content: []ai.Block{{Text: "Result: " + r.Content}}}
		}
		return ai.Message{Role: ai.RoleAssistant, Content: []ai.Block{{Text: "I'll create it."},
			{ToolUse: &ai.ToolUse{ID: "w1", Name: "create_item", Input: json.RawMessage(`{"space":"PROD","type":"story","title":"Pay with Swish"}`)}}}}
	}
	events, _ = chat(t, alice, map[string]any{"messages": []ai.Message{userMsg("Create a story for Swish")}})
	done := doneOf(t, events)
	if done.Pending == nil || len(done.Pending.Proposals) != 1 || done.Pending.Proposals[0].Summary != `Create item: space "PROD", type "story", title "Pay with Swish"` {
		t.Fatalf("proposal: %+v", done.Pending)
	}
	if code := alice.do("GET", "/api/v1/items/PROD-1", "", nil); code != http.StatusNotFound {
		t.Fatalf("created before confirmation: %d", code)
	}
	events, _ = chat(t, alice, map[string]any{"messages": done.Messages, "pending": done.Pending, "decisions": map[string]bool{"w1": true}})
	done = doneOf(t, events)
	last := done.Messages[len(done.Messages)-1]
	if done.Pending != nil || !strings.Contains(last.Content[0].Text, "PROD-1") {
		t.Fatalf("after confirm: %+v", last)
	}
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE source = 'ai' AND actor_type = 'ai' AND actor_id = $1 AND action LIKE 'item.%'`, me.User.ID).Scan(&n); err != nil || n == 0 {
		t.Fatalf("audit: %d %v", n, err)
	}

	// Declining sends the model a refusal and changes nothing.
	events, _ = chat(t, alice, map[string]any{"messages": []ai.Message{userMsg("Create another")}})
	done = doneOf(t, events)
	events, _ = chat(t, alice, map[string]any{"messages": done.Messages, "pending": done.Pending, "decisions": map[string]bool{}})
	done = doneOf(t, events)
	if !strings.Contains(done.Messages[len(done.Messages)-1].Content[0].Text, "declined") {
		t.Fatalf("decline: %+v", done.Messages)
	}
	if code := alice.do("GET", "/api/v1/items/PROD-2", "", nil); code != http.StatusNotFound {
		t.Fatalf("created after decline: %d", code)
	}

	// Auto-apply runs the write without asking.
	admin.do("PUT", "/api/v1/admin/ai-settings", `{"mcpEnabled":true,"mcpWrite":true,"assistantEnabled":true,"bedrockRegion":"eu-north-1","bedrockModel":"eu.anthropic.claude","autoApply":["create_item"]}`, nil)
	events, _ = chat(t, alice, map[string]any{"messages": []ai.Message{userMsg("Create it")}})
	if done = doneOf(t, events); done.Pending != nil {
		t.Fatalf("auto-apply proposed: %+v", done.Pending)
	}
	if code := alice.do("GET", "/api/v1/items/PROD-2", "", nil); code != 200 {
		t.Fatalf("auto-applied item: %d", code)
	}

	// Malformed resumes are rejected.
	if _, code := chat(t, alice, map[string]any{"messages": []ai.Message{userMsg("x")}, "pending": map[string]any{}}); code != http.StatusBadRequest {
		t.Fatalf("pending without decisions: %d", code)
	}

	// Admins see the run log.
	var runs struct {
		Runs []struct {
			UserName, Status, Model, Prompt string
			ToolCalls                       []ai.ToolCall
			InputTokens                     int
		}
	}
	if code := alice.do("GET", "/api/v1/admin/ai-runs", "", nil); code != http.StatusForbidden {
		t.Fatalf("member reads runs: %d", code)
	}
	admin.do("GET", "/api/v1/admin/ai-runs", "", &runs)
	statuses := map[string]int{}
	for _, r := range runs.Runs {
		statuses[r.Status]++
	}
	if len(runs.Runs) != 7 || statuses["awaiting_confirmation"] != 2 || statuses["completed"] != 5 || runs.Runs[0].Model != "fake-model" || runs.Runs[0].InputTokens == 0 {
		t.Fatalf("runs: %+v", runs.Runs)
	}
}
