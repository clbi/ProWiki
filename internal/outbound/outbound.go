// Package outbound sends ProWiki events to subscribed URLs (spec 7.2,
// backlog P-19). Events are recorded in the transaction of the change and
// sent by a background job, signed with HMAC-SHA256 and retried with backoff.
//
// Each request carries:
//
//	X-ProWiki-Event:     item.created
//	X-ProWiki-Delivery:  <send id, stable across retries>
//	X-ProWiki-Signature: t=<unix seconds>,v1=<hex HMAC-SHA256 of "<t>.<body>">
package outbound

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/jobs"
)

// JobSend is the job kind that sends one event to one subscription.
const JobSend = "webhook.send"

// Events that can be subscribed to.
var Events = []string{
	"item.created",
	"item.updated",
	"item.transitioned",
	"item.commented",
	"item.deleted",
	"page.created",
	"page.updated",
}

// MaxAttempts is how often a send is tried before it is marked failed. With
// the job queue's backoff the last try is about 20 minutes after the first.
const MaxAttempts = 8

// Subscription is an outbound webhook of a space.
type Subscription struct {
	ID        string    `json:"id"`
	SpaceID   string    `json:"spaceId"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Events    []string  `json:"events"`
	Secret    string    `json:"secret"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

const columns = `id, space_id, name, url, events, secret, enabled, created_at, updated_at`

func scan(r pgx.CollectableRow) (Subscription, error) {
	var s Subscription
	err := r.Scan(&s.ID, &s.SpaceID, &s.Name, &s.URL, &s.Events, &s.Secret, &s.Enabled, &s.CreatedAt, &s.UpdatedAt)
	return s, err
}

// Input holds the editable fields of a subscription.
type Input struct {
	Name    string   `json:"name"`
	URL     string   `json:"url"`
	Events  []string `json:"events"`
	Enabled *bool    `json:"enabled"`
}

func (in *Input) validate() error {
	in.Name = strings.TrimSpace(in.Name)
	in.URL = strings.TrimSpace(in.URL)
	if in.Name == "" || len(in.Name) > 200 {
		return fmt.Errorf("%w: name must be 1 to 200 characters", identity.ErrInvalid)
	}
	u, err := url.Parse(in.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || len(in.URL) > 2000 {
		return fmt.Errorf("%w: URL must be an http or https URL without credentials", identity.ErrInvalid)
	}
	if len(in.Events) == 0 {
		return fmt.Errorf("%w: choose at least one event", identity.ErrInvalid)
	}
	seen := map[string]bool{}
	var evs []string
	for _, e := range in.Events {
		if !slices.Contains(Events, e) {
			return fmt.Errorf("%w: event must be one of %s", identity.ErrInvalid, strings.Join(Events, ", "))
		}
		if !seen[e] {
			seen[e] = true
			evs = append(evs, e)
		}
	}
	in.Events = evs
	return nil
}

// List returns a space's subscriptions.
func List(ctx context.Context, db identity.DB, spaceID string) ([]Subscription, error) {
	rows, err := db.Query(ctx, `SELECT `+columns+` FROM webhook_subscriptions WHERE space_id = $1 ORDER BY created_at`, spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scan)
}

// Get returns a subscription of a space.
func Get(ctx context.Context, db identity.DB, spaceID, id string) (Subscription, error) {
	rows, err := db.Query(ctx, `SELECT `+columns+` FROM webhook_subscriptions WHERE space_id = $1 AND id::text = $2`, spaceID, id)
	if err != nil {
		return Subscription{}, err
	}
	s, err := pgx.CollectExactlyOneRow(rows, scan)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, identity.ErrNotFound
	}
	return s, err
}

// redacted is what the audit log keeps of a subscription.
func redacted(s Subscription) map[string]any {
	return map[string]any{"name": s.Name, "url": s.URL, "events": s.Events, "enabled": s.Enabled}
}

// Create adds a subscription with a new signing secret.
func Create(ctx context.Context, db identity.DB, spaceID, creatorID string, in Input) (Subscription, error) {
	if err := in.validate(); err != nil {
		return Subscription{}, err
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return Subscription{}, err
	}
	enabled := in.Enabled == nil || *in.Enabled
	rows, err := db.Query(ctx, `INSERT INTO webhook_subscriptions (space_id, name, url, events, secret, enabled, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, '')::uuid) RETURNING `+columns,
		spaceID, in.Name, in.URL, in.Events, "pws_"+hex.EncodeToString(b), enabled, creatorID)
	if err != nil {
		return Subscription{}, err
	}
	s, err := pgx.CollectExactlyOneRow(rows, scan)
	if err != nil {
		return Subscription{}, err
	}
	return s, audit.Record(ctx, db, audit.Entry{Action: "webhook_subscription.create", ObjectType: "webhook_subscription", ObjectID: s.ID,
		SpaceID: &spaceID, After: redacted(s)})
}

// Update changes a subscription. The secret stays.
func Update(ctx context.Context, db identity.DB, spaceID, id string, in Input) (Subscription, error) {
	before, err := Get(ctx, db, spaceID, id)
	if err != nil {
		return Subscription{}, err
	}
	if err := in.validate(); err != nil {
		return Subscription{}, err
	}
	enabled := before.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	rows, err := db.Query(ctx, `UPDATE webhook_subscriptions SET name = $2, url = $3, events = $4, enabled = $5, updated_at = now()
		WHERE id = $1 RETURNING `+columns, before.ID, in.Name, in.URL, in.Events, enabled)
	if err != nil {
		return Subscription{}, err
	}
	s, err := pgx.CollectExactlyOneRow(rows, scan)
	if err != nil {
		return Subscription{}, err
	}
	return s, audit.Record(ctx, db, audit.Entry{Action: "webhook_subscription.update", ObjectType: "webhook_subscription", ObjectID: s.ID,
		SpaceID: &spaceID, Before: redacted(before), After: redacted(s)})
}

// Delete removes a subscription and its send log.
func Delete(ctx context.Context, db identity.DB, spaceID, id string) error {
	s, err := Get(ctx, db, spaceID, id)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `DELETE FROM webhook_subscriptions WHERE id = $1`, s.ID); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "webhook_subscription.delete", ObjectType: "webhook_subscription", ObjectID: s.ID,
		SpaceID: &spaceID, Before: redacted(s)})
}

// Envelope is the JSON body of every event.
type Envelope struct {
	ID         string    `json:"id"`
	Event      string    `json:"event"`
	OccurredAt time.Time `json:"occurredAt"`
	Space      string    `json:"space"`
	Actor      *string   `json:"actor"`
	Data       any       `json:"data"`
}

// Emit records an event for every enabled subscription of the space that
// wants it and queues the sends. Call it in the transaction of the change.
func Emit(ctx context.Context, db identity.DB, spaceID, event string, data any) error {
	rows, err := db.Query(ctx, `SELECT w.id, s.key FROM webhook_subscriptions w JOIN spaces s ON s.id = w.space_id
		WHERE w.space_id = $1 AND w.enabled AND $2 = ANY (w.events)`, spaceID, event)
	if err != nil {
		return err
	}
	type target struct{ id, spaceKey string }
	targets, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (target, error) {
		var t target
		return t, r.Scan(&t.id, &t.spaceKey)
	})
	if err != nil || len(targets) == 0 {
		return err
	}
	var actor *string
	if a, ok := audit.ActorFrom(ctx); ok && a.ID != nil {
		actor = a.ID
	}
	now := time.Now().UTC()
	for _, t := range targets {
		if err := queue(ctx, db, t.id, event, Envelope{Event: event, OccurredAt: now, Space: t.spaceKey, Actor: actor, Data: data}); err != nil {
			return err
		}
	}
	return nil
}

func queue(ctx context.Context, db identity.DB, subscriptionID, event string, env Envelope) error {
	var id string
	if err := db.QueryRow(ctx, `INSERT INTO webhook_sends (subscription_id, event, payload) VALUES ($1, $2, '{}') RETURNING id`,
		subscriptionID, event).Scan(&id); err != nil {
		return err
	}
	env.ID = id
	b, err := json.Marshal(env)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE webhook_sends SET payload = $2 WHERE id = $1`, id, b); err != nil {
		return err
	}
	return enqueue(ctx, db, id)
}

func enqueue(ctx context.Context, db identity.DB, sendID string) error {
	// The job queue retries with backoff; the send records the outcome.
	return jobs.EnqueueWith(ctx, db, JobSend, map[string]string{"sendId": sendID}, jobs.Options{MaxAttempts: MaxAttempts})
}

// Ping queues a test event to one subscription.
func Ping(ctx context.Context, db identity.DB, s Subscription) error {
	var key string
	if err := db.QueryRow(ctx, `SELECT key FROM spaces WHERE id = $1`, s.SpaceID).Scan(&key); err != nil {
		return err
	}
	return queue(ctx, db, s.ID, "ping", Envelope{Event: "ping", OccurredAt: time.Now().UTC(), Space: key,
		Data: map[string]any{"subscription": s.Name}})
}

// Send is a logged event for one subscription.
type Send struct {
	ID           string          `json:"id"`
	Event        string          `json:"event"`
	Status       string          `json:"status"`
	Attempts     int             `json:"attempts"`
	ResponseCode *int            `json:"responseCode"`
	LastError    string          `json:"lastError"`
	CreatedAt    time.Time       `json:"createdAt"`
	SentAt       *time.Time      `json:"sentAt"`
	Payload      json.RawMessage `json:"payload,omitempty"`
}

// Sends returns the latest sends of a subscription with their payloads.
func Sends(ctx context.Context, db identity.DB, subscriptionID string, limit int) ([]Send, error) {
	rows, err := db.Query(ctx, `SELECT id, event, status, attempts, response_code, last_error, created_at, sent_at, payload
		FROM webhook_sends WHERE subscription_id = $1 ORDER BY created_at DESC LIMIT $2`, subscriptionID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Send])
}

// Retry queues a failed send again.
func Retry(ctx context.Context, db identity.DB, subscriptionID, id string) error {
	tag, err := db.Exec(ctx, `UPDATE webhook_sends SET status = 'retrying' WHERE subscription_id = $1 AND id::text = $2 AND status = 'failed'`,
		subscriptionID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: only failed sends can be retried", identity.ErrInvalid)
	}
	return enqueue(ctx, db, id)
}

// Sign returns the X-ProWiki-Signature value for body at time t.
func Sign(secret string, t time.Time, body []byte) string {
	ts := strconv.FormatInt(t.Unix(), 10)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "."))
	m.Write(body)
	return "t=" + ts + ",v1=" + hex.EncodeToString(m.Sum(nil))
}

// Sender delivers sends over HTTP.
type Sender struct {
	Pool *pgxpool.Pool
	// Client defaults to one with a 10 second timeout that refuses private
	// and loopback addresses unless AllowPrivate is set.
	Client       *http.Client
	AllowPrivate bool
	UserAgent    string
}

// ErrPrivateAddress is returned for a URL that resolves to a private address.
var ErrPrivateAddress = errors.New("the URL resolves to a private or loopback address")

func (s *Sender) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if !s.AllowPrivate {
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
				return ErrPrivateAddress
			}
			return nil
		}
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = dialer.DialContext
	tr.Proxy = nil // the address check must see the real target
	s.Client = &http.Client{Timeout: 10 * time.Second, Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return s.Client
}

// Handle returns the job handler for JobSend.
func (s *Sender) Handle() jobs.Handler {
	return func(ctx context.Context, j jobs.Job) error {
		var p struct {
			SendID string `json:"sendId"`
		}
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		var url, secret, status string
		var enabled bool
		var body []byte
		err := s.Pool.QueryRow(ctx, `SELECT w.url, w.secret, w.enabled, d.status, d.payload::text FROM webhook_sends d
			JOIN webhook_subscriptions w ON w.id = d.subscription_id WHERE d.id = $1`, p.SendID).Scan(&url, &secret, &enabled, &status, &body)
		if errors.Is(err, pgx.ErrNoRows) || status == "sent" {
			return nil // subscription deleted, or already sent
		}
		if err != nil {
			return err
		}
		if !enabled {
			_, err := s.Pool.Exec(ctx, `UPDATE webhook_sends SET status = 'failed', last_error = 'subscription is disabled' WHERE id = $1`, p.SendID)
			return err
		}
		var event string
		_ = json.Unmarshal(gjsonField(body, "event"), &event)
		code, sendErr := s.post(ctx, url, secret, p.SendID, event, body)
		if sendErr == nil {
			_, err := s.Pool.Exec(ctx, `UPDATE webhook_sends SET status = 'sent', attempts = attempts + 1, response_code = $2, last_error = '',
				sent_at = now() WHERE id = $1`, p.SendID, code)
			return err
		}
		final := j.Attempts >= MaxAttempts
		next := "retrying"
		if final {
			next = "failed"
		}
		var codeArg *int
		if code != 0 {
			codeArg = &code
		}
		if _, err := s.Pool.Exec(ctx, `UPDATE webhook_sends SET status = $2, attempts = attempts + 1, response_code = $3, last_error = $4
			WHERE id = $1`, p.SendID, next, codeArg, truncate(sendErr.Error(), 500)); err != nil {
			return err
		}
		return sendErr
	}
}

func (s *Sender) post(ctx context.Context, target, secret, sendID, event string, body []byte) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	ua := s.UserAgent
	if ua == "" {
		ua = "ProWiki-Webhooks"
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", ua)
	req.Header.Set("X-ProWiki-Event", event)
	req.Header.Set("X-ProWiki-Delivery", sendID)
	req.Header.Set("X-ProWiki-Signature", Sign(secret, time.Now(), body))
	resp, err := s.client().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, fmt.Errorf("the endpoint answered %s", resp.Status)
	}
	return resp.StatusCode, nil
}

// gjsonField returns the raw value of a top-level field of a JSON object.
func gjsonField(body []byte, name string) json.RawMessage {
	var m map[string]json.RawMessage
	_ = json.Unmarshal(body, &m)
	return m[name]
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
