package support_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/jobs"
	"github.com/clbi/prowiki/internal/secretbox"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/spacetypes"
	"github.com/clbi/prowiki/internal/support"
	"github.com/clbi/prowiki/internal/testdb"
)

var ctx = audit.WithActor(context.Background(), audit.SystemActor)

// fakeConn is a mailbox in memory.
type fakeConn struct {
	inbox  []support.Inbound
	sent   []support.Outgoing
	failIn error
}

func (f *fakeConn) Check(context.Context) error { return nil }

func (f *fakeConn) Fetch(_ context.Context, state json.RawMessage, fn func(support.Inbound) error) (json.RawMessage, error) {
	if fn == nil {
		return json.RawMessage(`{"n":0}`), nil
	}
	for len(f.inbox) > 0 {
		if err := fn(f.inbox[0]); err != nil {
			return state, err
		}
		f.inbox = f.inbox[1:]
	}
	return state, f.failIn
}

func (f *fakeConn) Send(_ context.Context, m support.Outgoing) (string, error) {
	f.sent = append(f.sent, m)
	return m.MessageID, nil
}

type env struct {
	pool  *pgxpool.Pool
	svc   *support.Service
	conn  *fakeConn
	space spaces.Space
	user  identity.User
	box   support.Mailbox
}

func setup(t *testing.T) *env {
	pool := testdb.New(t)
	u, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: "a", Email: "agent@acme.se", Name: "Agent"}, identity.LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := spaces.Create(ctx, pool, u.ID, spaces.New{Key: "SUP", Name: "Support", Type: "support"})
	if err != nil {
		t.Fatal(err)
	}
	if err := spacetypes.SeedItems(ctx, pool, s); err != nil {
		t.Fatal(err)
	}
	if err := support.SeedSpace(ctx, pool, s.ID, s.Key, u.ID); err != nil {
		t.Fatal(err)
	}
	conn := &fakeConn{}
	svc := &support.Service{Pool: pool, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Box: secretbox.New("test-secret-key-0123456789"),
		Connect: func(support.Mailbox, support.Secrets) support.Conn { return conn }}
	m, err := svc.Create(ctx, s.ID, u.ID, support.Input{Kind: support.KindIMAP, Name: "Acme Support", Address: "Support@Acme.se",
		Config: support.Config{IMAPHost: "imap.acme.se", SMTPHost: "smtp.acme.se"}, Password: "pw", Signature: "-- \nAcme Support"})
	if err != nil {
		t.Fatal(err)
	}
	if m.Address != "support@acme.se" || m.Config.IMAPPort != 993 || m.Config.SMTPPort != 587 || m.Config.Username != "support@acme.se" || m.Config.Folder != "INBOX" {
		t.Fatalf("defaults: %+v", m)
	}
	return &env{pool: pool, svc: svc, conn: conn, space: s, user: u, box: m}
}

func TestMailboxValidation(t *testing.T) {
	e := setup(t)
	for _, in := range []support.Input{
		{Kind: "pop3", Address: "a@b.se"},
		{Kind: support.KindIMAP, Address: "not an address", Password: "x", Config: support.Config{IMAPHost: "h", SMTPHost: "h"}},
		{Kind: support.KindIMAP, Address: "a@b.se", Password: "x"},
		{Kind: support.KindIMAP, Address: "a@b.se", Password: "x", Config: support.Config{IMAPHost: "h", SMTPHost: "h", IMAPTLS: "none"}},
		{Kind: support.KindGraph, Address: "a@b.se", ClientSecret: "s", Config: support.Config{TenantID: "t"}},
		{Kind: support.KindGraph, Address: "a@b.se", Config: support.Config{TenantID: "t", ClientID: "c"}},
		{Kind: support.KindIMAP, Address: "a@b.se", Password: "x", ItemType: "nope", Config: support.Config{IMAPHost: "h", SMTPHost: "h"}},
	} {
		if _, err := e.svc.Create(ctx, e.space.ID, e.user.ID, in); !errors.Is(err, identity.ErrInvalid) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	// Updating keeps the password unless a new one is given.
	m, err := e.svc.Update(ctx, e.space.ID, e.box.ID, support.Input{Name: "Renamed", Address: e.box.Address, Config: e.box.Config})
	if err != nil || m.Name != "Renamed" || m.Kind != support.KindIMAP {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestMailToTicketAndReply(t *testing.T) {
	e := setup(t)
	e.conn.inbox = []support.Inbound{{
		MessageID: "q1@example.com", From: "anna@example.com", FromName: "Anna", To: []string{"support@acme.se"}, Cc: []string{"boss@example.com", "support@acme.se"},
		Subject: "Cannot reset my password", Body: "Hi, the reset email never arrives.", Date: time.Now().Add(-time.Minute),
		Attachments: []support.File{{Name: "shot.png", ContentType: "image/png", Data: []byte("png")}},
	}, {
		MessageID: "copy@acme.se", From: "support@acme.se", Subject: "our own copy",
	}}
	n, err := e.svc.PollMailbox(ctx, e.box.ID)
	if err != nil || n != 1 {
		t.Fatalf("poll: %d %v", n, err)
	}
	it, err := items.GetByKey(ctx, e.pool, "SUP-1")
	if err != nil {
		t.Fatal(err)
	}
	if it.Title != "Cannot reset my password" || it.TypeKey != "ticket" || it.StatusName != "New" || it.Fields["requester_email"] != "anna@example.com" ||
		it.Fields["requester_name"] != "Anna" || it.Fields["channel"] != "Email" {
		t.Fatalf("ticket %+v", it)
	}
	var files int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM attachments WHERE item_id = $1`, it.ID).Scan(&files)
	if files != 1 {
		t.Fatalf("attachments: %d", files)
	}
	if ok, _ := support.IsSupportItem(ctx, e.pool, it); !ok {
		t.Fatal("not a support item")
	}
	// The same message again is not added twice.
	e.conn.inbox = []support.Inbound{{MessageID: "q1@example.com", From: "anna@example.com", Subject: "Cannot reset my password"}}
	if n, err := e.svc.PollMailbox(ctx, e.box.ID); err != nil || n != 0 {
		t.Fatalf("duplicate: %d %v", n, err)
	}

	d, err := support.ReplyDefaults(ctx, e.pool, it)
	if err != nil || strings.Join(d.To, ",") != "anna@example.com" || strings.Join(d.Cc, ",") != "boss@example.com" || d.MailboxID != e.box.ID {
		t.Fatalf("defaults %+v %v", d, err)
	}
	if _, err := support.Reply(ctx, e.pool, it, e.user.ID, authz.RoleEditor, support.ReplyInput{To: []string{"bad"}, Body: "x"}); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("bad address: %v", err)
	}
	msg, err := support.Reply(ctx, e.pool, it, e.user.ID, authz.RoleEditor, support.ReplyInput{To: d.To, Cc: d.Cc, Body: "Hi Anna,\nwe resent it.",
		Status: support.StatusWaiting})
	if err != nil || msg.Status != "queued" || msg.Subject != "Re: Cannot reset my password [SUP-1]" || !strings.HasSuffix(msg.Body, "Acme Support") {
		t.Fatalf("reply %+v %v", msg, err)
	}
	if it, _ = items.Get(ctx, e.pool, it.ID); it.StatusName != support.StatusWaiting {
		t.Fatalf("status %s", it.StatusName)
	}
	// The job sends it, threaded under Anna's email.
	w := jobs.NewWorker(e.pool, e.svc.Log)
	w.Handle(support.JobSend, e.svc.HandleSend())
	if err := w.Work(ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.conn.sent) != 1 {
		t.Fatalf("sent %d", len(e.conn.sent))
	}
	out := e.conn.sent[0]
	if out.InReplyTo != "q1@example.com" || out.From != "support@acme.se" || out.MessageID == "" || !strings.HasSuffix(out.MessageID, "@acme.se") {
		t.Fatalf("outgoing %+v", out)
	}
	conv, err := support.Conversation(ctx, e.pool, it.ID)
	if err != nil || len(conv) != 2 || conv[1].Status != "sent" || conv[1].Author == nil || conv[1].Author.DisplayName != "Agent" {
		t.Fatalf("conversation %+v %v", conv, err)
	}

	// Anna answers our reply: it joins the ticket by In-Reply-To and opens it again.
	e.conn.inbox = []support.Inbound{{MessageID: "q2@example.com", InReplyTo: out.MessageID, From: "anna@example.com", Subject: "Re: something else",
		Body: "Got it, thanks!"}}
	if n, err := e.svc.PollMailbox(ctx, e.box.ID); err != nil || n != 1 {
		t.Fatalf("answer: %d %v", n, err)
	}
	if it, _ = items.Get(ctx, e.pool, it.ID); it.StatusName != support.StatusOpen {
		t.Fatalf("not reopened: %s", it.StatusName)
	}
	// A mail with the key in the subject finds the ticket too; an
	// out-of-office reply does not reopen it.
	if _, err := items.Move(ctx, e.pool, it.ID, "Resolved", authz.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	e.conn.inbox = []support.Inbound{{MessageID: "q3@example.com", From: "anna@example.com", Subject: "Out of office: Re: x [SUP-1]", Auto: true}}
	if _, err := e.svc.PollMailbox(ctx, e.box.ID); err != nil {
		t.Fatal(err)
	}
	if it, _ = items.Get(ctx, e.pool, it.ID); it.StatusName != "Resolved" {
		t.Fatalf("auto reply moved the ticket: %s", it.StatusName)
	}
	if conv, _ = support.Conversation(ctx, e.pool, it.ID); len(conv) != 4 {
		t.Fatalf("conversation has %d messages", len(conv))
	}
	var count int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM items`).Scan(&count)
	if count != 1 {
		t.Fatalf("%d items", count)
	}

	// A mail server error is kept on the mailbox.
	e.conn.failIn = errors.New("connection refused")
	if _, err := e.svc.PollMailbox(ctx, e.box.ID); err == nil {
		t.Fatal("expected an error")
	}
	m, _ := support.Get(ctx, e.pool, e.space.ID, e.box.ID)
	if m.LastError != "connection refused" || m.Tickets != 1 {
		t.Fatalf("mailbox %+v", m)
	}
}

func TestKnowledge(t *testing.T) {
	e := setup(t)
	p := auth.Principal{User: e.user}
	e.conn.inbox = []support.Inbound{{MessageID: "a@x", From: "c@example.com", Subject: "Password reset link missing", Body: "I want to reset my password but nothing arrives."}}
	if _, err := e.svc.PollMailbox(ctx, e.box.ID); err != nil {
		t.Fatal(err)
	}
	it, _ := items.GetByKey(ctx, e.pool, "SUP-1")
	s, err := support.Suggest(ctx, e.pool, p, it, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Articles) == 0 || s.Articles[0].Title != "How do I reset my password?" || !strings.Contains(s.Articles[0].Text, "Forgot password") {
		t.Fatalf("articles %+v", s.Articles)
	}
	// Save the answer as an FAQ article; a later ticket finds it and the
	// answered ticket.
	if _, err := support.Reply(ctx, e.pool, it, e.user.ID, authz.RoleEditor, support.ReplyInput{To: []string{"c@example.com"}, Body: "Use the Forgot password link."}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE support_messages SET status = 'sent' WHERE direction = 'out'`); err != nil {
		t.Fatal(err)
	}
	def, err := support.FAQDefaults(ctx, e.pool, it)
	if err != nil || def.Answer == "" || !strings.Contains(def.Question, "reset my password") {
		t.Fatalf("faq defaults %+v %v", def, err)
	}
	def.Title = "Reset link does not arrive"
	pg, err := support.SaveFAQ(ctx, e.pool, it, e.user.ID, def)
	if err != nil || pg.ParentID == nil || len(pg.Labels) != 1 || pg.Labels[0] != support.LabelFAQ || !strings.Contains(pg.BodyText, "SUP-1") {
		t.Fatalf("faq %+v %v", pg, err)
	}
	e.conn.inbox = []support.Inbound{{MessageID: "b@x", From: "d@example.com", Subject: "No password reset email", Body: "Reset password email missing."}}
	if _, err := e.svc.PollMailbox(ctx, e.box.ID); err != nil {
		t.Fatal(err)
	}
	it2, _ := items.GetByKey(ctx, e.pool, "SUP-2")
	s, err = support.Suggest(ctx, e.pool, p, it2, 5)
	if err != nil || len(s.Articles) < 2 || len(s.Tickets) != 1 || s.Tickets[0].Key != "SUP-1" {
		t.Fatalf("suggestions %+v %v", s, err)
	}
	system, prompt, _, err := support.DraftPrompt(ctx, e.pool, p, it2, "Support", "be brief")
	if err != nil || !strings.Contains(system, "Never promise refunds") || !strings.Contains(prompt, "Reset password email missing.") ||
		!strings.Contains(prompt, "Forgot password") || !strings.Contains(prompt, "be brief") {
		t.Fatalf("prompt:\n%s\n%s\n%v", system, prompt, err)
	}
}
