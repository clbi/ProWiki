package support

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/jobs"
)

// JobSend sends a queued reply.
const JobSend = "support.send"

// Outgoing is a reply to send.
type Outgoing struct {
	MessageID  string // without angle brackets
	FromName   string
	From       string
	To         []string
	Cc         []string
	Subject    string
	Body       string
	InReplyTo  string
	References []string
	// ReplyToExternal is the provider id of the message answered (Graph),
	// so the reply joins its conversation there.
	ReplyToExternal string
}

// Message is an email on a ticket.
type Message struct {
	ID        string     `json:"id"`
	Direction string     `json:"direction"`
	From      string     `json:"from"`
	FromName  string     `json:"fromName"`
	To        []string   `json:"to"`
	Cc        []string   `json:"cc"`
	Subject   string     `json:"subject"`
	Body      string     `json:"body"`
	Quoted    string     `json:"quoted"`
	Auto      bool       `json:"auto"`
	Author    *Person    `json:"author"`
	Status    string     `json:"status"`
	Error     string     `json:"error"`
	Mailbox   string     `json:"mailbox"`
	CreatedAt time.Time  `json:"createdAt"`
	SentAt    *time.Time `json:"sentAt"`
}

// Person is the agent who wrote a reply.
type Person struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

// Conversation returns a ticket's emails, oldest first.
func Conversation(ctx context.Context, db identity.DB, itemID string) ([]Message, error) {
	rows, err := db.Query(ctx, `SELECT m.id, m.direction, m.from_addr, m.from_name, m.to_addrs, m.cc_addrs, m.subject, m.body, m.quoted, m.auto,
		u.id, u.display_name, m.status, m.error, coalesce(b.address, ''), m.created_at, m.sent_at
		FROM support_messages m LEFT JOIN users u ON u.id = m.author_id LEFT JOIN support_mailboxes b ON b.id = m.mailbox_id
		WHERE m.item_id = $1 ORDER BY m.created_at, m.id`, itemID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Message, error) {
		var m Message
		var uid, uname *string
		err := r.Scan(&m.ID, &m.Direction, &m.From, &m.FromName, &m.To, &m.Cc, &m.Subject, &m.Body, &m.Quoted, &m.Auto,
			&uid, &uname, &m.Status, &m.Error, &m.Mailbox, &m.CreatedAt, &m.SentAt)
		if uid != nil {
			m.Author = &Person{ID: *uid, DisplayName: *uname}
		}
		return m, err
	})
}

// ReplyInput is an agent's reply.
type ReplyInput struct {
	To   []string `json:"to"`
	Cc   []string `json:"cc"`
	Body string   `json:"body"`
	// MailboxID picks the mailbox to send from; empty means the one the
	// ticket's mail came to, or the space's first.
	MailboxID string `json:"mailboxId"`
	// Status moves the ticket after the reply, such as to "Waiting on customer".
	Status string `json:"status"`
}

// Defaults are the suggested recipients and mailbox for a reply.
type Defaults struct {
	To        []string `json:"to"`
	Cc        []string `json:"cc"`
	MailboxID string   `json:"mailboxId"`
}

// ReplyDefaults suggests whom a reply goes to: the requester, and those
// copied on the customer's last email.
func ReplyDefaults(ctx context.Context, db identity.DB, it items.Item) (Defaults, error) {
	d := Defaults{To: []string{}, Cc: []string{}}
	var mailbox *string
	var from string
	var cc []string
	err := db.QueryRow(ctx, `SELECT m.mailbox_id, m.from_addr, m.cc_addrs FROM support_messages m
		WHERE m.item_id = $1 AND m.direction = 'in' AND NOT m.auto ORDER BY m.created_at DESC LIMIT 1`, it.ID).Scan(&mailbox, &from, &cc)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return d, err
	}
	if req, _ := it.Fields["requester_email"].(string); req != "" {
		d.To = append(d.To, strings.ToLower(req))
	} else if from != "" {
		d.To = append(d.To, from)
	}
	var mbAddr string
	if mailbox != nil {
		d.MailboxID = *mailbox
		_ = db.QueryRow(ctx, `SELECT address FROM support_mailboxes WHERE id = $1`, *mailbox).Scan(&mbAddr)
	}
	for _, c := range cc {
		if !strings.EqualFold(c, mbAddr) && !containsFold(d.To, c) {
			d.Cc = append(d.Cc, c)
		}
	}
	if d.MailboxID == "" {
		_ = db.QueryRow(ctx, `SELECT id FROM support_mailboxes WHERE space_id = $1 AND enabled ORDER BY created_at LIMIT 1`, it.SpaceID).Scan(&d.MailboxID)
	}
	return d, nil
}

func cleanAddresses(in []string, what string) ([]string, error) {
	out := []string{}
	for _, a := range in {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		p, err := mail.ParseAddress(a)
		if err != nil {
			return nil, invalid("%q in %s is not an email address", a, what)
		}
		addr := strings.ToLower(p.Address)
		if !containsFold(out, addr) {
			out = append(out, addr)
		}
	}
	if len(out) > 50 {
		return nil, invalid("send to at most 50 addresses")
	}
	return out, nil
}

// Reply queues an agent's reply to the ticket's requester. It is sent in
// the background; its status shows on the conversation.
func Reply(ctx context.Context, db identity.DB, it items.Item, authorID string, role authz.Role, in ReplyInput) (Message, error) {
	to, err := cleanAddresses(in.To, "To")
	if err != nil {
		return Message{}, err
	}
	cc, err := cleanAddresses(in.Cc, "Cc")
	if err != nil {
		return Message{}, err
	}
	if len(to) == 0 {
		return Message{}, invalid("add the address to send the reply to")
	}
	body := strings.TrimSpace(strings.ReplaceAll(in.Body, "\r\n", "\n"))
	if body == "" {
		return Message{}, invalid("write the reply")
	}
	if len(body) > maxBodyChars {
		return Message{}, invalid("the reply is too long")
	}
	mailboxID := in.MailboxID
	if mailboxID == "" {
		d, err := ReplyDefaults(ctx, db, it)
		if err != nil {
			return Message{}, err
		}
		mailboxID = d.MailboxID
	}
	if mailboxID == "" {
		return Message{}, invalid("connect a mailbox in the space settings to send replies")
	}
	m, err := Get(ctx, db, it.SpaceID, mailboxID)
	if errors.Is(err, identity.ErrNotFound) {
		return Message{}, invalid("unknown mailbox")
	}
	if err != nil {
		return Message{}, err
	}
	if !m.Enabled {
		return Message{}, invalid("the mailbox %s is turned off", m.Address)
	}
	if m.Signature != "" {
		body += "\n\n" + m.Signature
	}
	subject := replySubject(ctx, db, it)
	var id string
	err = db.QueryRow(ctx, `INSERT INTO support_messages (item_id, mailbox_id, direction, from_addr, from_name, to_addrs, cc_addrs, subject, body,
		author_id, status) VALUES ($1, $2, 'out', $3, $4, $5, $6, $7, $8, $9, 'queued') RETURNING id`,
		it.ID, m.ID, m.Address, m.Name, to, cc, subject, body, authorID).Scan(&id)
	if err != nil {
		return Message{}, err
	}
	if err := jobs.EnqueueWith(ctx, db, JobSend, map[string]string{"id": id}, jobs.Options{MaxAttempts: 4}); err != nil {
		return Message{}, err
	}
	if err := audit.Record(ctx, db, audit.Entry{Action: "support.reply", ObjectType: "item", ObjectID: it.ID, SpaceID: &it.SpaceID,
		Metadata: map[string]any{"key": it.Key, "to": to, "cc": cc, "mailbox": m.Address}}); err != nil {
		return Message{}, err
	}
	if st := strings.TrimSpace(in.Status); st != "" && !strings.EqualFold(st, it.StatusName) {
		if _, err := items.Move(ctx, db, it.ID, st, role); err != nil {
			return Message{}, err
		}
	}
	list, err := Conversation(ctx, db, it.ID)
	if err != nil {
		return Message{}, err
	}
	for _, msg := range list {
		if msg.ID == id {
			return msg, nil
		}
	}
	return Message{}, identity.ErrNotFound
}

// replySubject is "Re: <the customer's subject> [KEY-12]". The key lets a
// reply find its ticket even when the mail client drops the headers.
func replySubject(ctx context.Context, db identity.DB, it items.Item) string {
	var subject string
	_ = db.QueryRow(ctx, `SELECT subject FROM support_messages WHERE item_id = $1 AND direction = 'in' ORDER BY created_at LIMIT 1`, it.ID).Scan(&subject)
	base := CleanSubject(subject)
	if base == "" {
		base = it.Title
	}
	return "Re: " + base + " [" + it.Key + "]"
}

// HandleSend is the JobSend handler.
func (s *Service) HandleSend() jobs.Handler {
	return func(ctx context.Context, job jobs.Job) error {
		var p struct{ ID string }
		if err := json.Unmarshal(job.Payload, &p); err != nil {
			return err
		}
		return s.send(ctx, p.ID, job.Attempts)
	}
}

func (s *Service) send(ctx context.Context, id string, attempt int) error {
	var out Outgoing
	var itemID, status string
	var mailboxID *string
	err := s.Pool.QueryRow(ctx, `SELECT item_id, mailbox_id, status, from_addr, from_name, to_addrs, cc_addrs, subject, body
		FROM support_messages WHERE id = $1 AND direction = 'out'`, id).
		Scan(&itemID, &mailboxID, &status, &out.From, &out.FromName, &out.To, &out.Cc, &out.Subject, &out.Body)
	if errors.Is(err, pgx.ErrNoRows) || status == "sent" {
		return nil
	}
	if err != nil {
		return err
	}
	fail := func(err error) error {
		final := attempt >= 4
		st := "queued"
		if final {
			st = "failed"
		}
		msg := err.Error()
		if !final {
			msg += " (trying again)"
		}
		_, _ = s.Pool.Exec(context.WithoutCancel(ctx), `UPDATE support_messages SET status = $2, error = $3 WHERE id = $1`, id, st, msg)
		return err
	}
	if mailboxID == nil {
		_, _ = s.Pool.Exec(ctx, `UPDATE support_messages SET status = 'failed', error = 'the mailbox was removed' WHERE id = $1`, id)
		return nil
	}
	m, err := getByID(ctx, s.Pool, *mailboxID)
	if err != nil {
		return fail(err)
	}
	sec, err := s.secrets(m)
	if err != nil {
		return fail(fmt.Errorf("the stored password cannot be read: %w", err))
	}
	// Thread the reply under the customer's last email.
	var last struct {
		messageID, externalID string
		refs                  []string
	}
	err = s.Pool.QueryRow(ctx, `SELECT message_id, CASE WHEN mailbox_id = $2 THEN external_id ELSE '' END, refs FROM support_messages
		WHERE item_id = $1 AND direction = 'in' AND message_id <> '' ORDER BY created_at DESC LIMIT 1`, itemID, m.ID).
		Scan(&last.messageID, &last.externalID, &last.refs)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fail(err)
	}
	if last.messageID != "" {
		out.InReplyTo = last.messageID
		out.References = append(append([]string{}, last.refs...), last.messageID)
		if len(out.References) > 20 {
			out.References = append(out.References[:1], out.References[len(out.References)-19:]...)
		}
		out.ReplyToExternal = last.externalID
	}
	out.MessageID = newMessageID(id, m.Address)
	sentID, err := s.conn(m, sec).Send(ctx, out)
	if err != nil {
		return fail(err)
	}
	if sentID == "" {
		sentID = out.MessageID
	}
	_, err = s.Pool.Exec(ctx, `UPDATE support_messages SET status = 'sent', error = '', sent_at = now(), message_id = $2,
		in_reply_to = $3, refs = $4 WHERE id = $1`, id, sentID, out.InReplyTo, nonNil(out.References))
	return err
}

func newMessageID(id, address string) string {
	domain := "prowiki.local"
	if at := strings.LastIndex(address, "@"); at >= 0 {
		domain = address[at+1:]
	}
	return "prowiki-" + id + "@" + domain
}

func hashOf(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:12])
}
