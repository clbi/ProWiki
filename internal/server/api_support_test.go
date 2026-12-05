package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/ai"
	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/jobs"
	"github.com/clbi/prowiki/internal/secretbox"
	"github.com/clbi/prowiki/internal/settings"
	"github.com/clbi/prowiki/internal/support"
	"github.com/clbi/prowiki/internal/testdb"
)

type memMailbox struct {
	inbox []support.Inbound
	sent  []support.Outgoing
}

func (m *memMailbox) Check(context.Context) error { return nil }
func (m *memMailbox) Fetch(_ context.Context, s json.RawMessage, fn func(support.Inbound) error) (json.RawMessage, error) {
	if fn == nil {
		return json.RawMessage(`{}`), nil
	}
	for _, in := range m.inbox {
		if err := fn(in); err != nil {
			return s, err
		}
	}
	m.inbox = nil
	return s, nil
}
func (m *memMailbox) Send(_ context.Context, o support.Outgoing) (string, error) {
	m.sent = append(m.sent, o)
	return o.MessageID, nil
}

func TestSupportSpace(t *testing.T) {
	pool := testdb.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DevMode: true, DefaultRole: "member", BootstrapAdminEmail: "admin@example.com"}
	box := &memMailbox{}
	svc := &support.Service{Pool: pool, Log: log, Box: secretbox.New("test-secret-key-0123456789"),
		Connect: func(support.Mailbox, support.Secrets) support.Conn { return box }}
	model := &fakeModel{next: func(req ai.Request) ai.Message {
		return ai.Message{Role: ai.RoleAssistant, Content: []ai.Block{{Text: "Hi Anna,\n\nuse Forgot password on the sign-in page."}}}
	}}
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: auth.NewService(cfg, pool, log), Frontend: http.NotFoundHandler(), Version: "test",
		MembersCanCreateSpaces: true, BaseURL: cfg.BaseURL, Support: svc,
		AIProvider: func(context.Context, settings.AI) (ai.Provider, error) { return model, nil }})
	admin := devLogin(t, h, "admin@example.com")
	viewer := devLogin(t, h, "viewer@example.com")
	var me struct{ User struct{ ID string } }
	viewer.do("GET", "/api/v1/me", "", &me)

	if code := admin.do("POST", "/api/v1/spaces", `{"key":"SUP","name":"Customer support","type":"support"}`, nil); code != http.StatusCreated {
		t.Fatalf("create space: %d", code)
	}
	admin.do("PUT", "/api/v1/spaces/SUP/members", `{"principalType":"user","principalId":"`+me.User.ID+`","role":"viewer"}`, nil)
	var types struct{ ItemTypes []struct{ Key string } }
	admin.do("GET", "/api/v1/spaces/SUP/item-types", "", &types)
	if len(types.ItemTypes) != 2 || types.ItemTypes[0].Key != "ticket" {
		t.Fatalf("types %+v", types)
	}
	var found struct{ Results []struct{ Title string } }
	admin.do("GET", "/api/v1/search?label=faq&space=SUP", "", &found)
	if len(found.Results) != 3 {
		t.Fatalf("faq pages %+v", found)
	}

	// Mailboxes are for space admins.
	mb := `{"kind":"imap","name":"Support","address":"support@acme.se","config":{"imapHost":"imap.acme.se","smtpHost":"smtp.acme.se"},"password":"pw"}`
	if code := viewer.do("POST", "/api/v1/spaces/SUP/mailboxes", mb, nil); code != http.StatusNotFound && code != http.StatusForbidden {
		t.Fatalf("viewer creates mailbox: %d", code)
	}
	var m support.Mailbox
	if code := admin.do("POST", "/api/v1/spaces/SUP/mailboxes", mb, &m); code != http.StatusCreated || m.Config.IMAPPort != 993 {
		t.Fatalf("create mailbox: %d %+v", code, m)
	}
	var list struct {
		Mailboxes    []map[string]any
		SecretKeySet bool
	}
	admin.do("GET", "/api/v1/spaces/SUP/mailboxes", "", &list)
	if len(list.Mailboxes) != 1 || !list.SecretKeySet {
		t.Fatalf("list %+v", list)
	}
	raw, _ := json.Marshal(list.Mailboxes[0])
	if strings.Contains(string(raw), "pw") || strings.Contains(string(raw), "secret") {
		t.Fatalf("secret leaked: %s", raw)
	}

	box.inbox = []support.Inbound{{MessageID: "q1@example.com", From: "anna@example.com", FromName: "Anna", Subject: "Password reset",
		Body: "How do I reset my password?"}}
	var polled struct{ Received int }
	if code := admin.do("POST", "/api/v1/spaces/SUP/mailboxes/"+m.ID+"/poll", "", &polled); code != 200 || polled.Received != 1 {
		t.Fatalf("poll: %d %+v", code, polled)
	}
	var view struct {
		Item    struct{ Key, Title string }
		Support bool
	}
	viewer.do("GET", "/api/v1/items/SUP-1", "", &view)
	if view.Item.Title != "Password reset" || !view.Support {
		t.Fatalf("item %+v", view)
	}
	var conv struct {
		Messages []support.Message
		Defaults support.Defaults
		CanReply bool
		AIDrafts bool
	}
	viewer.do("GET", "/api/v1/items/SUP-1/conversation", "", &conv)
	if len(conv.Messages) != 1 || conv.CanReply || conv.AIDrafts || conv.Defaults.To[0] != "anna@example.com" {
		t.Fatalf("conversation %+v", conv)
	}
	if code := viewer.do("POST", "/api/v1/items/SUP-1/replies", `{"to":["anna@example.com"],"body":"hi"}`, nil); code != http.StatusForbidden && code != http.StatusNotFound {
		t.Fatalf("viewer replies: %d", code)
	}

	var sugg support.Suggestions
	viewer.do("GET", "/api/v1/items/SUP-1/suggestions", "", &sugg)
	if len(sugg.Articles) == 0 || sugg.Articles[0].Title != "How do I reset my password?" {
		t.Fatalf("suggestions %+v", sugg)
	}

	// AI drafts need the assistant turned on.
	if code := admin.do("POST", "/api/v1/items/SUP-1/reply-draft", `{}`, nil); code != http.StatusForbidden {
		t.Fatalf("draft while off: %d", code)
	}
	admin.do("PUT", "/api/v1/admin/ai-settings", `{"mcpEnabled":false,"mcpWrite":false,"assistantEnabled":true,"bedrockRegion":"eu-north-1","bedrockModel":"m"}`, nil)
	var draft struct {
		Draft   string
		Sources support.Suggestions
	}
	if code := admin.do("POST", "/api/v1/items/SUP-1/reply-draft", `{"instructions":"short"}`, &draft); code != 200 || !strings.Contains(draft.Draft, "Forgot password") {
		t.Fatalf("draft: %d %+v", code, draft)
	}
	if len(model.reqs) != 1 || !strings.Contains(model.reqs[0].Messages[0].Content[0].Text, "How do I reset my password?") {
		t.Fatalf("prompt %+v", model.reqs)
	}

	var sent support.Message
	if code := admin.do("POST", "/api/v1/items/SUP-1/replies", `{"to":["anna@example.com"],"body":`+jsonString(draft.Draft)+`,"status":"Waiting on customer"}`, &sent); code != http.StatusCreated || sent.Status != "queued" {
		t.Fatalf("reply: %d %+v", code, sent)
	}
	ctx := audit.WithActor(context.Background(), audit.SystemActor)
	if err := svc.HandleSend()(ctx, jobFor(t, pool, support.JobSend)); err != nil {
		t.Fatal(err)
	}
	if len(box.sent) != 1 || box.sent[0].InReplyTo != "q1@example.com" {
		t.Fatalf("sent %+v", box.sent)
	}

	var faq support.FAQInput
	admin.do("GET", "/api/v1/items/SUP-1/faq", "", &faq)
	if faq.Answer == "" || faq.Title != "Password reset" {
		t.Fatalf("faq defaults %+v", faq)
	}
	var saved struct{ PageID string }
	if code := admin.do("POST", "/api/v1/items/SUP-1/faq", `{"title":"Reset","question":"q","answer":"a"}`, &saved); code != http.StatusCreated || saved.PageID == "" {
		t.Fatalf("save faq: %d %+v", code, saved)
	}

	if code := admin.do("DELETE", "/api/v1/spaces/SUP/mailboxes/"+m.ID, "", nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	viewer.do("GET", "/api/v1/items/SUP-1/conversation", "", &conv)
	if len(conv.Messages) != 2 {
		t.Fatalf("conversation after delete %+v", conv)
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func jobFor(t *testing.T, pool interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, kind string) jobs.Job {
	t.Helper()
	j := jobs.Job{Kind: kind, Attempts: 1}
	if err := pool.QueryRow(context.Background(), `SELECT id, payload FROM jobs WHERE kind = $1 ORDER BY id DESC LIMIT 1`, kind).Scan(&j.ID, &j.Payload); err != nil {
		t.Fatal(err)
	}
	return j
}
