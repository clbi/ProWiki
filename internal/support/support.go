// Package support turns email into support tickets and sends the replies
// (spaces of type support). A space connects one or more mailboxes: an IMAP
// mailbox, whose replies go out over SMTP, or an Exchange Online mailbox
// read and sent through Microsoft Graph. Mail that comes in starts a ticket
// or, when it answers one, joins the ticket's conversation; agents answer
// from the ticket. Passwords and client secrets are sealed with
// PROWIKI_SECRET_KEY.
package support

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/secretbox"
)

// Kinds of mailboxes.
const (
	KindIMAP  = "imap"
	KindGraph = "graph"
)

// Config holds a mailbox's connection settings, without secrets.
type Config struct {
	// IMAP and SMTP (kind imap). TLS is "tls" (implicit), "starttls" or
	// "none" (only with PROWIKI_WEBHOOK_ALLOW_PRIVATE, for test servers).
	IMAPHost     string `json:"imapHost"`
	IMAPPort     int    `json:"imapPort"`
	IMAPTLS      string `json:"imapTls"`
	Username     string `json:"username"`
	Folder       string `json:"folder"`
	SMTPHost     string `json:"smtpHost"`
	SMTPPort     int    `json:"smtpPort"`
	SMTPTLS      string `json:"smtpTls"`
	SMTPUsername string `json:"smtpUsername"`
	// Microsoft Graph (kind graph): an Entra app registration with the
	// application permissions Mail.ReadWrite and Mail.Send.
	TenantID string `json:"tenantId"`
	ClientID string `json:"clientId"`
}

// Secrets are a mailbox's sealed credentials.
type Secrets struct {
	Password     string `json:"password,omitempty"`
	SMTPPassword string `json:"smtpPassword,omitempty"`
	ClientSecret string `json:"clientSecret,omitempty"`
}

// Mailbox is a connected mailbox of a space.
type Mailbox struct {
	ID           string     `json:"id"`
	SpaceID      string     `json:"spaceId"`
	Kind         string     `json:"kind"`
	Name         string     `json:"name"`
	Address      string     `json:"address"`
	Config       Config     `json:"config"`
	ItemType     string     `json:"itemType"`
	Signature    string     `json:"signature"`
	Enabled      bool       `json:"enabled"`
	LastPolledAt *time.Time `json:"lastPolledAt"`
	LastError    string     `json:"lastError"`
	CreatedAt    time.Time  `json:"createdAt"`
	Tickets      int        `json:"tickets"`
	secret       []byte
	state        json.RawMessage
}

// Input creates or changes a mailbox. On change, empty secrets keep the
// current ones and the kind stays.
type Input struct {
	Kind         string `json:"kind"`
	Name         string `json:"name"`
	Address      string `json:"address"`
	Config       Config `json:"config"`
	Password     string `json:"password"`
	SMTPPassword string `json:"smtpPassword"`
	ClientSecret string `json:"clientSecret"`
	ItemType     string `json:"itemType"`
	Signature    string `json:"signature"`
	Enabled      *bool  `json:"enabled"`
}

// Conn talks to a mailbox.
type Conn interface {
	// Check signs in, to test the settings.
	Check(ctx context.Context) error
	// Fetch reads new mail and calls fn for each message. A message is
	// marked as handled only when fn returns nil. It returns the new
	// read state, which the next call gets back.
	Fetch(ctx context.Context, state json.RawMessage, fn func(Inbound) error) (json.RawMessage, error)
	// Send delivers a reply and returns its Message-ID.
	Send(ctx context.Context, m Outgoing) (string, error)
}

// Service reads and sends support mail.
type Service struct {
	Pool *pgxpool.Pool
	Log  *slog.Logger
	Box  secretbox.Box
	// AllowPrivate lets mailboxes use private addresses and unencrypted
	// connections (PROWIKI_WEBHOOK_ALLOW_PRIVATE).
	AllowPrivate bool
	// Files stores attachments of incoming mail; nil stores them in Postgres.
	Files func() attachments.Service
	// Connect overrides how mailboxes are reached (tests).
	Connect func(m Mailbox, s Secrets) Conn
	// HTTP, LoginURL and GraphURL override Microsoft Graph access (tests).
	HTTP     *http.Client
	LoginURL string
	GraphURL string
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{identity.ErrInvalid}, a...)...)
}

const selectMailbox = `SELECT m.id, m.space_id, m.kind, m.name, m.address, m.config, m.item_type, m.signature, m.enabled,
	m.last_polled_at, m.last_error, m.created_at,
	(SELECT count(DISTINCT item_id) FROM support_messages s WHERE s.mailbox_id = m.id)::int, m.secret_enc, m.state
	FROM support_mailboxes m`

func scanMailbox(row pgx.CollectableRow) (Mailbox, error) {
	var m Mailbox
	err := row.Scan(&m.ID, &m.SpaceID, &m.Kind, &m.Name, &m.Address, &m.Config, &m.ItemType, &m.Signature, &m.Enabled,
		&m.LastPolledAt, &m.LastError, &m.CreatedAt, &m.Tickets, &m.secret, &m.state)
	return m, err
}

// List returns a space's mailboxes.
func List(ctx context.Context, db identity.DB, spaceID string) ([]Mailbox, error) {
	rows, err := db.Query(ctx, selectMailbox+` WHERE m.space_id = $1 ORDER BY m.created_at`, spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanMailbox)
}

// Get returns a mailbox of a space.
func Get(ctx context.Context, db identity.DB, spaceID, id string) (Mailbox, error) {
	rows, err := db.Query(ctx, selectMailbox+` WHERE m.space_id = $1 AND m.id::text = $2`, spaceID, id)
	if err != nil {
		return Mailbox{}, err
	}
	m, err := pgx.CollectExactlyOneRow(rows, scanMailbox)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, identity.ErrNotFound
	}
	return m, err
}

func getByID(ctx context.Context, db identity.DB, id string) (Mailbox, error) {
	rows, err := db.Query(ctx, selectMailbox+` WHERE m.id = $1`, id)
	if err != nil {
		return Mailbox{}, err
	}
	m, err := pgx.CollectExactlyOneRow(rows, scanMailbox)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, identity.ErrNotFound
	}
	return m, err
}

func validTLS(v string, allowPlain bool) bool {
	return v == "tls" || v == "starttls" || (v == "none" && allowPlain)
}

func (s *Service) normalize(ctx context.Context, db identity.DB, spaceID string, in *Input) error {
	in.Name, in.Address, in.ItemType = strings.TrimSpace(in.Name), strings.ToLower(strings.TrimSpace(in.Address)), strings.TrimSpace(in.ItemType)
	in.Signature = strings.TrimSpace(strings.ReplaceAll(in.Signature, "\r\n", "\n"))
	if in.Kind != KindIMAP && in.Kind != KindGraph {
		return invalid("kind must be imap or graph")
	}
	if a, err := mail.ParseAddress(in.Address); err != nil || a.Address != in.Address {
		return invalid("enter the mailbox's email address, such as support@example.com")
	}
	if in.Name == "" {
		in.Name = in.Address
	}
	if len(in.Name) > 200 {
		in.Name = in.Name[:200]
	}
	if len(in.Signature) > 2000 {
		return invalid("the signature can be at most 2000 characters")
	}
	if in.ItemType == "" {
		in.ItemType = "ticket"
	}
	if _, err := items.GetType(ctx, db, spaceID, in.ItemType); err != nil {
		if errors.Is(err, identity.ErrNotFound) {
			return invalid("this space has no item type %q for new tickets", in.ItemType)
		}
		return err
	}
	c := &in.Config
	trim := func(p *string) { *p = strings.TrimSpace(*p) }
	for _, p := range []*string{&c.IMAPHost, &c.IMAPTLS, &c.Username, &c.Folder, &c.SMTPHost, &c.SMTPTLS, &c.SMTPUsername, &c.TenantID, &c.ClientID} {
		trim(p)
	}
	if in.Kind == KindGraph {
		*c = Config{TenantID: c.TenantID, ClientID: c.ClientID}
		if c.TenantID == "" || c.ClientID == "" {
			return invalid("enter the directory (tenant) id and the application (client) id")
		}
		return nil
	}
	c.TenantID, c.ClientID = "", ""
	if c.IMAPHost == "" || c.SMTPHost == "" {
		return invalid("enter the IMAP and SMTP servers")
	}
	if c.IMAPTLS == "" {
		c.IMAPTLS = "tls"
	}
	if c.SMTPTLS == "" {
		c.SMTPTLS = "starttls"
	}
	if !validTLS(c.IMAPTLS, s.AllowPrivate) || !validTLS(c.SMTPTLS, s.AllowPrivate) {
		return invalid("encryption must be tls or starttls")
	}
	if c.IMAPPort == 0 {
		c.IMAPPort = map[string]int{"tls": 993, "starttls": 143, "none": 143}[c.IMAPTLS]
	}
	if c.SMTPPort == 0 {
		c.SMTPPort = map[string]int{"tls": 465, "starttls": 587, "none": 25}[c.SMTPTLS]
	}
	if c.IMAPPort < 1 || c.IMAPPort > 65535 || c.SMTPPort < 1 || c.SMTPPort > 65535 {
		return invalid("ports must be 1 to 65535")
	}
	if c.Username == "" {
		c.Username = in.Address
	}
	if c.Folder == "" {
		c.Folder = "INBOX"
	}
	if c.SMTPUsername == "" {
		c.SMTPUsername = c.Username
	}
	return nil
}

func (s *Service) conn(m Mailbox, sec Secrets) Conn {
	if s.Connect != nil {
		return s.Connect(m, sec)
	}
	if m.Kind == KindGraph {
		return &graphConn{svc: s, m: m, secret: sec.ClientSecret}
	}
	return &imapConn{svc: s, m: m, sec: sec}
}

func (s *Service) secrets(m Mailbox) (Secrets, error) {
	var sec Secrets
	b, err := s.Box.Open(m.secret, []byte("support_mailbox:"+m.ID))
	if err != nil {
		return sec, err
	}
	return sec, json.Unmarshal(b, &sec)
}

func (s *Service) seal(id string, sec Secrets) ([]byte, error) {
	b, err := json.Marshal(sec)
	if err != nil {
		return nil, err
	}
	return s.Box.Seal(b, []byte("support_mailbox:"+id))
}

func checkErr(err error) error {
	if err == nil {
		return nil
	}
	return invalid("could not sign in to the mailbox: %v", err)
}

// Create checks the settings by signing in and saves the mailbox. Only
// mail that arrives from now on becomes tickets.
func (s *Service) Create(ctx context.Context, spaceID, userID string, in Input) (Mailbox, error) {
	if !s.Box.Enabled() {
		return Mailbox{}, invalid("%s", "set PROWIKI_SECRET_KEY to store mailbox passwords")
	}
	if err := s.normalize(ctx, s.Pool, spaceID, &in); err != nil {
		return Mailbox{}, err
	}
	sec := Secrets{Password: in.Password, SMTPPassword: in.SMTPPassword, ClientSecret: strings.TrimSpace(in.ClientSecret)}
	if in.Kind == KindGraph && sec.ClientSecret == "" {
		return Mailbox{}, invalid("enter the client secret")
	}
	if in.Kind == KindIMAP && sec.Password == "" {
		return Mailbox{}, invalid("enter the password")
	}
	var id string
	if err := s.Pool.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
		return Mailbox{}, err
	}
	m := Mailbox{ID: id, SpaceID: spaceID, Kind: in.Kind, Name: in.Name, Address: in.Address, Config: in.Config}
	conn := s.conn(m, sec)
	if err := checkErr(conn.Check(ctx)); err != nil {
		return Mailbox{}, err
	}
	// Start reading after the mail that is there now.
	state, err := conn.Fetch(ctx, nil, nil)
	if err != nil {
		return Mailbox{}, checkErr(err)
	}
	sealed, err := s.seal(id, sec)
	if err != nil {
		return Mailbox{}, err
	}
	enabled := in.Enabled == nil || *in.Enabled
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO support_mailboxes (id, space_id, kind, name, address, config, secret_enc, item_type, signature,
			enabled, state, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
			id, spaceID, in.Kind, in.Name, in.Address, in.Config, sealed, in.ItemType, in.Signature, enabled, stateOrEmpty(state), userID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "support_mailbox.create", ObjectType: "support_mailbox", ObjectID: id, SpaceID: &spaceID,
			After: map[string]any{"kind": in.Kind, "address": in.Address, "config": in.Config, "itemType": in.ItemType}})
	})
	if err != nil {
		return Mailbox{}, err
	}
	return Get(ctx, s.Pool, spaceID, id)
}

func stateOrEmpty(s json.RawMessage) json.RawMessage {
	if len(s) == 0 {
		return json.RawMessage(`{}`)
	}
	return s
}

// Update changes a mailbox. New secrets replace the old ones; when the
// connection settings or secrets change, it signs in again to check them.
func (s *Service) Update(ctx context.Context, spaceID, id string, in Input) (Mailbox, error) {
	m, err := Get(ctx, s.Pool, spaceID, id)
	if err != nil {
		return Mailbox{}, err
	}
	in.Kind = m.Kind
	if err := s.normalize(ctx, s.Pool, spaceID, &in); err != nil {
		return Mailbox{}, err
	}
	sec, err := s.secrets(m)
	if err != nil {
		return Mailbox{}, invalid("the stored password cannot be read (was PROWIKI_SECRET_KEY changed?); enter it again")
	}
	changed := in.Config != m.Config || in.Address != m.Address
	if in.Password != "" {
		sec.Password, changed = in.Password, true
	}
	if in.SMTPPassword != "" {
		sec.SMTPPassword, changed = in.SMTPPassword, true
	}
	if t := strings.TrimSpace(in.ClientSecret); t != "" {
		sec.ClientSecret, changed = t, true
	}
	if changed {
		next := m
		next.Config, next.Address = in.Config, in.Address
		if err := checkErr(s.conn(next, sec).Check(ctx)); err != nil {
			return Mailbox{}, err
		}
	}
	sealed, err := s.seal(id, sec)
	if err != nil {
		return Mailbox{}, err
	}
	enabled := m.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE support_mailboxes SET name = $2, address = $3, config = $4, secret_enc = $5, item_type = $6,
			signature = $7, enabled = $8, last_error = CASE WHEN $9 THEN '' ELSE last_error END,
			state = CASE WHEN $10 THEN '{}' ELSE state END WHERE id = $1`,
			id, in.Name, in.Address, in.Config, sealed, in.ItemType, in.Signature, enabled, changed,
			in.Config.IMAPHost != m.Config.IMAPHost || in.Config.Folder != m.Config.Folder || in.Config.Username != m.Config.Username); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "support_mailbox.update", ObjectType: "support_mailbox", ObjectID: id, SpaceID: &spaceID,
			After: map[string]any{"name": in.Name, "address": in.Address, "config": in.Config, "itemType": in.ItemType, "enabled": enabled,
				"secretsChanged": in.Password != "" || in.SMTPPassword != "" || in.ClientSecret != ""}})
	})
	if err != nil {
		return Mailbox{}, err
	}
	return Get(ctx, s.Pool, spaceID, id)
}

// Delete removes a mailbox. Its tickets and their conversations stay.
func Delete(ctx context.Context, db identity.DB, spaceID, id string) error {
	tag, err := db.Exec(ctx, `DELETE FROM support_mailboxes WHERE space_id = $1 AND id::text = $2`, spaceID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return identity.ErrNotFound
	}
	return audit.Record(ctx, db, audit.Entry{Action: "support_mailbox.delete", ObjectType: "support_mailbox", ObjectID: id, SpaceID: &spaceID})
}

// IsSupportItem reports whether an item has a conversation, or is of a type
// that mail creates, so the ticket view should show it.
func IsSupportItem(ctx context.Context, db identity.DB, it items.Item) (bool, error) {
	var ok bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM support_messages WHERE item_id = $1)
		OR EXISTS (SELECT 1 FROM support_mailboxes WHERE space_id = $2 AND item_type = $3)
		OR ($3 = 'ticket' AND EXISTS (SELECT 1 FROM spaces WHERE id = $2 AND type = 'support'))`, it.ID, it.SpaceID, it.TypeKey).Scan(&ok)
	return ok, err
}

func containsFold(list []string, s string) bool {
	return slices.ContainsFunc(list, func(v string) bool { return strings.EqualFold(v, s) })
}
