// Package webhooks receives generic inbound webhooks (spec 7.2, backlog
// P-19). Each endpoint belongs to a space and has a secret and a mapping
// that picks values out of the JSON payload: which item it is about (by key
// or by a custom field), an event name, and variables for automation rules.
// A matching item fires the webhook.received trigger; with a create spec,
// a payload that matches no item creates one.
//
// Deliveries share the webhook_deliveries log with GitLab, and are stored
// first and processed by a background job.
package webhooks

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/automation"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/jobs"
)

// JobDelivery is the job kind that processes a stored delivery.
const JobDelivery = "webhook.delivery"

// Mapping says how a payload maps to an item and to rule variables. Paths
// are dotted, with numbers for array elements: "issue.labels.0.name".
type Mapping struct {
	// Event is the path of the event name, e.g. "action". Optional.
	Event string `json:"event"`
	// ItemKey is the path of a value that contains an item key such as
	// PROD-12. The key must belong to this space.
	ItemKey string `json:"itemKey"`
	// MatchField and MatchPath find the item whose custom field MatchField
	// equals the value at MatchPath, e.g. an external ticket id.
	MatchField string `json:"matchField"`
	MatchPath  string `json:"matchPath"`
	// Fields are rule variables: {{name}} in rule actions takes the value at
	// the path.
	Fields map[string]string `json:"fields"`
	// Create makes an item when no item matches.
	Create *Create `json:"create"`
}

// Create says how to make an item from a payload.
type Create struct {
	// Type is the item type key, e.g. "task".
	Type string `json:"type"`
	// Title is a template, e.g. "Incident: {{title}}".
	Title string `json:"title"`
	// Events limits creation to these event names; empty means any.
	Events []string `json:"events"`
	// Field, when set, stores the MatchPath value in this custom field so
	// later deliveries find the item (usually the same as MatchField).
	Field string `json:"field"`
}

// Endpoint is an inbound webhook of a space.
type Endpoint struct {
	ID        string    `json:"id"`
	SpaceID   string    `json:"spaceId"`
	Name      string    `json:"name"`
	Mapping   Mapping   `json:"mapping"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"createdAt"`
}

var pathRe = regexp.MustCompile(`^[A-Za-z0-9_\-$@]+(\.[A-Za-z0-9_\-$@]+)*$`)

func validPath(what, p string, required bool) error {
	if p == "" && !required {
		return nil
	}
	if !pathRe.MatchString(p) || len(p) > 200 {
		return fmt.Errorf("%w: %s must be a dotted path such as issue.key", identity.ErrInvalid, what)
	}
	return nil
}

var varRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,49}$`)

// reservedVars are filled by ProWiki and cannot be mapped.
var reservedVars = []string{"event", "integrationId", "webhook", "created"}

func (m *Mapping) validate(ctx context.Context, db identity.DB, spaceID string) error {
	if err := validPath("the event path", m.Event, false); err != nil {
		return err
	}
	if err := validPath("the item key path", m.ItemKey, false); err != nil {
		return err
	}
	if (m.MatchField == "") != (m.MatchPath == "") {
		return fmt.Errorf("%w: matching by field needs both a field and a path", identity.ErrInvalid)
	}
	if err := validPath("the match path", m.MatchPath, false); err != nil {
		return err
	}
	if m.ItemKey == "" && m.MatchField == "" {
		return fmt.Errorf("%w: map the item key or a field to match, so ProWiki knows which item a call is about", identity.ErrInvalid)
	}
	if len(m.Fields) > 50 {
		return fmt.Errorf("%w: at most 50 variables", identity.ErrInvalid)
	}
	for name, p := range m.Fields {
		if !varRe.MatchString(name) {
			return fmt.Errorf("%w: variable %q must start with a letter and use letters, digits and _", identity.ErrInvalid, name)
		}
		for _, r := range reservedVars {
			if name == r {
				return fmt.Errorf("%w: variable %q is set by ProWiki", identity.ErrInvalid, name)
			}
		}
		if err := validPath("the path of "+name, p, true); err != nil {
			return err
		}
	}
	if c := m.Create; c != nil {
		c.Title = strings.TrimSpace(c.Title)
		if c.Title == "" || len(c.Title) > 500 {
			return fmt.Errorf("%w: creating items needs a title template", identity.ErrInvalid)
		}
		var ok bool
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM item_types WHERE space_id = $1 AND key = $2)`, spaceID, c.Type).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: item type %q does not exist in this space", identity.ErrInvalid, c.Type)
		}
		if c.Field != "" && m.MatchPath == "" {
			return fmt.Errorf("%w: storing a field on created items needs a match path", identity.ErrInvalid)
		}
	}
	return nil
}

func hashSecret(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

const columns = `id, space_id, name, config, enabled, created_at`

func scan(r pgx.CollectableRow) (Endpoint, error) {
	var e Endpoint
	err := r.Scan(&e.ID, &e.SpaceID, &e.Name, &e.Mapping, &e.Enabled, &e.CreatedAt)
	return e, err
}

// List returns a space's inbound webhooks.
func List(ctx context.Context, db identity.DB, spaceID string) ([]Endpoint, error) {
	rows, err := db.Query(ctx, `SELECT `+columns+` FROM integrations WHERE space_id = $1 AND kind = 'webhook' ORDER BY created_at`, spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scan)
}

// Get returns an inbound webhook by id.
func Get(ctx context.Context, db identity.DB, id string) (Endpoint, error) {
	rows, err := db.Query(ctx, `SELECT `+columns+` FROM integrations WHERE id::text = $1 AND kind = 'webhook'`, id)
	if err != nil {
		return Endpoint{}, err
	}
	e, err := pgx.CollectExactlyOneRow(rows, scan)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, identity.ErrNotFound
	}
	return e, err
}

// Input holds the editable fields of an endpoint.
type Input struct {
	Name    string  `json:"name"`
	Mapping Mapping `json:"mapping"`
	Enabled *bool   `json:"enabled"`
}

func (in *Input) validate(ctx context.Context, db identity.DB, spaceID string) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 200 {
		return fmt.Errorf("%w: name must be 1 to 200 characters", identity.ErrInvalid)
	}
	return in.Mapping.validate(ctx, db, spaceID)
}

// CreateEndpoint adds an inbound webhook and returns it with its secret,
// which is stored only as a hash and cannot be shown again.
func CreateEndpoint(ctx context.Context, db identity.DB, spaceID, creatorID string, in Input) (Endpoint, string, error) {
	if err := in.validate(ctx, db, spaceID); err != nil {
		return Endpoint{}, "", err
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return Endpoint{}, "", err
	}
	secret := "pwh_" + hex.EncodeToString(b)
	rows, err := db.Query(ctx, `INSERT INTO integrations (space_id, kind, name, secret_hash, config, enabled, created_by)
		VALUES ($1, 'webhook', $2, $3, $4, $5, NULLIF($6, '')::uuid) RETURNING `+columns,
		spaceID, in.Name, hashSecret(secret), in.Mapping, in.Enabled == nil || *in.Enabled, creatorID)
	if err != nil {
		return Endpoint{}, "", err
	}
	e, err := pgx.CollectExactlyOneRow(rows, scan)
	if err != nil {
		return Endpoint{}, "", err
	}
	return e, secret, audit.Record(ctx, db, audit.Entry{Action: "integration.create", ObjectType: "integration", ObjectID: e.ID, SpaceID: &spaceID, After: e})
}

// UpdateEndpoint changes the name, mapping or enabled flag. The secret stays.
func UpdateEndpoint(ctx context.Context, db identity.DB, before Endpoint, in Input) (Endpoint, error) {
	if err := in.validate(ctx, db, before.SpaceID); err != nil {
		return Endpoint{}, err
	}
	enabled := before.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	rows, err := db.Query(ctx, `UPDATE integrations SET name = $2, config = $3, enabled = $4 WHERE id = $1 RETURNING `+columns,
		before.ID, in.Name, in.Mapping, enabled)
	if err != nil {
		return Endpoint{}, err
	}
	e, err := pgx.CollectExactlyOneRow(rows, scan)
	if err != nil {
		return Endpoint{}, err
	}
	return e, audit.Record(ctx, db, audit.Entry{Action: "integration.update", ObjectType: "integration", ObjectID: e.ID, SpaceID: &e.SpaceID,
		Before: before, After: e})
}

// DeleteEndpoint removes an inbound webhook, its deliveries and its rules.
func DeleteEndpoint(ctx context.Context, db identity.DB, e Endpoint) error {
	if _, err := db.Exec(ctx, `DELETE FROM integrations WHERE id = $1`, e.ID); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "integration.delete", ObjectType: "integration", ObjectID: e.ID, SpaceID: &e.SpaceID, Before: e})
}

// ErrBadToken is returned when a call's secret does not match.
var ErrBadToken = errors.New("invalid webhook token")

// Verify returns the enabled endpoint if token is its secret.
func Verify(ctx context.Context, db identity.DB, id, token string) (Endpoint, error) {
	var hash []byte
	var enabled bool
	err := db.QueryRow(ctx, `SELECT i.secret_hash, i.enabled AND `+authz.ActiveSpace("s")+`
		FROM integrations i JOIN spaces s ON s.id = i.space_id WHERE i.id::text = $1 AND i.kind = 'webhook'`, id).Scan(&hash, &enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		hashSecret(token)
		return Endpoint{}, ErrBadToken
	}
	if err != nil {
		return Endpoint{}, err
	}
	if token == "" || subtle.ConstantTimeCompare(hash, hashSecret(token)) != 1 || !enabled {
		return Endpoint{}, ErrBadToken
	}
	return Get(ctx, db, id)
}

// Receive stores a delivery and queues it. A repeated delivery id is
// reported as a duplicate and not processed again.
func Receive(ctx context.Context, db identity.DB, e Endpoint, deliveryID string, payload []byte) (string, bool, error) {
	var v any
	if err := json.Unmarshal(payload, &v); err != nil {
		return "", false, fmt.Errorf("%w: payload is not JSON", identity.ErrInvalid)
	}
	var uuid *string
	if deliveryID != "" {
		uuid = &deliveryID
	}
	event := ""
	if e.Mapping.Event != "" {
		event = truncate(Text(Lookup(v, e.Mapping.Event)), 200)
	}
	var id string
	err := db.QueryRow(ctx, `INSERT INTO webhook_deliveries (integration_id, event_uuid, event, payload) VALUES ($1, $2, $3, $4)
		ON CONFLICT (integration_id, event_uuid) DO NOTHING RETURNING id`, e.ID, uuid, event, json.RawMessage(payload)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", true, nil
	}
	if err != nil {
		return "", false, err
	}
	return id, false, jobs.Enqueue(ctx, db, JobDelivery, map[string]string{"deliveryId": id})
}

// Replay queues a stored delivery to be processed again.
func Replay(ctx context.Context, db identity.DB, integrationID, id string) error {
	tag, err := db.Exec(ctx, `UPDATE webhook_deliveries SET status = 'pending', result = '' WHERE integration_id = $1 AND id::text = $2`, integrationID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return identity.ErrNotFound
	}
	return jobs.Enqueue(ctx, db, JobDelivery, map[string]string{"deliveryId": id})
}

// HandleDelivery returns the job handler for JobDelivery.
func HandleDelivery(pool *pgxpool.Pool) jobs.Handler {
	return func(ctx context.Context, j jobs.Job) error {
		var p struct {
			DeliveryID string `json:"deliveryId"`
		}
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		ctx = audit.WithActor(ctx, audit.Actor{Type: audit.ActorWebhook, Source: audit.SourceWebhook})
		ctx = items.WithDepth(ctx, 1)
		return db.WithTx(ctx, pool, func(tx pgx.Tx) error { return Process(ctx, tx, p.DeliveryID) })
	}
}

// Process handles a stored delivery and records the outcome on it.
// Deliveries of one endpoint are processed one at a time.
func Process(ctx context.Context, tx pgx.Tx, deliveryID string) error {
	var integrationID, status string
	err := tx.QueryRow(ctx, `SELECT integration_id, status FROM webhook_deliveries WHERE id = $1`, deliveryID).Scan(&integrationID, &status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "pending") {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM integrations WHERE id = $1 FOR UPDATE`, integrationID); err != nil {
		return err
	}
	var spaceKey string
	var payload json.RawMessage
	err = tx.QueryRow(ctx, `SELECT s.key, d.payload, d.status FROM webhook_deliveries d JOIN integrations n ON n.id = d.integration_id
		JOIN spaces s ON s.id = n.space_id WHERE d.id = $1 FOR UPDATE OF d`, deliveryID).Scan(&spaceKey, &payload, &status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "pending") {
		return nil
	}
	if err != nil {
		return err
	}
	e, err := Get(ctx, tx, integrationID)
	if err != nil {
		return err
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	result, handled, herr := handle(ctx, sp, e, spaceKey, payload)
	status = "processed"
	if herr != nil {
		_ = sp.Rollback(ctx)
		status, result = "failed", strings.TrimPrefix(herr.Error(), identity.ErrInvalid.Error()+": ")
	} else {
		if err := sp.Commit(ctx); err != nil {
			return err
		}
		if !handled {
			status = "ignored"
		}
	}
	_, err = tx.Exec(ctx, `UPDATE webhook_deliveries SET status = $2, result = $3, processed_at = now() WHERE id = $1`, deliveryID, status, truncate(result, 1000))
	return err
}

// handle maps the payload to items and fires rules. It reports what it did
// and whether anything matched.
func handle(ctx context.Context, tx pgx.Tx, e Endpoint, spaceKey string, raw json.RawMessage) (string, bool, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", false, fmt.Errorf("invalid payload: %w", err)
	}
	m := e.Mapping
	data := Variables(m, v)
	data["integrationId"] = e.ID
	data["webhook"] = e.Name
	event, _ := data["event"].(string)

	var targets []items.Item
	if m.ItemKey != "" {
		for _, n := range items.FindKeys(spaceKey, Text(Lookup(v, m.ItemKey))) {
			it, err := items.GetByKey(ctx, tx, spaceKey+"-"+strconv.FormatInt(n, 10))
			if errors.Is(err, identity.ErrNotFound) || (err == nil && it.SpaceID != e.SpaceID) {
				continue
			}
			if err != nil {
				return "", false, err
			}
			targets = append(targets, it)
		}
	}
	var matchValue string
	if len(targets) == 0 && m.MatchField != "" {
		matchValue = Text(Lookup(v, m.MatchPath))
		if matchValue != "" {
			rows, err := tx.Query(ctx, `SELECT id FROM items WHERE space_id = $1 AND deleted_at IS NULL AND fields ->> $2 = $3 ORDER BY number LIMIT 20`,
				e.SpaceID, m.MatchField, matchValue)
			if err != nil {
				return "", false, err
			}
			ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return "", false, err
			}
			for _, id := range ids {
				it, err := items.Get(ctx, tx, id)
				if err != nil {
					return "", false, err
				}
				targets = append(targets, it)
			}
		}
	}
	var log []string
	if len(targets) == 0 {
		c := m.Create
		if c == nil || (len(c.Events) > 0 && !containsFold(c.Events, event)) {
			return "no matching item", false, nil
		}
		n := items.New{Type: c.Type, Title: truncate(strings.TrimSpace(fill(c.Title, data)), 500)}
		if n.Title == "" {
			n.Title = "Webhook " + e.Name
		}
		if c.Field != "" && matchValue != "" {
			b, _ := json.Marshal(matchValue)
			n.Fields = map[string]json.RawMessage{c.Field: b}
		}
		it, err := items.Create(ctx, tx, e.SpaceID, "", n)
		if err != nil {
			return "", false, fmt.Errorf("create item: %w", err)
		}
		log = append(log, it.Key+": created")
		data["created"] = true
		targets = append(targets, it)
	}
	for _, it := range targets {
		if _, created := data["created"]; !created {
			log = append(log, it.Key+": matched")
		}
		if err := automation.Fire(ctx, tx, it, automation.TriggerWebhook, data); err != nil {
			return "", false, err
		}
	}
	return strings.Join(log, "; "), true, nil
}

// Variables returns the rule variables of a payload: the mapped fields and
// the event name.
func Variables(m Mapping, payload any) map[string]any {
	data := map[string]any{}
	for name, p := range m.Fields {
		if val := Lookup(payload, p); val != nil {
			data[name] = scalar(val)
		}
	}
	if m.Event != "" {
		data["event"] = Text(Lookup(payload, m.Event))
	}
	return data
}

// Lookup returns the value at a dotted path, or nil.
func Lookup(v any, path string) any {
	if path == "" {
		return nil
	}
	for _, part := range strings.Split(path, ".") {
		switch x := v.(type) {
		case map[string]any:
			v = x[part]
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
	}
	return v
}

// scalar keeps strings, numbers and booleans, and turns objects and arrays
// into JSON text.
func scalar(v any) any {
	switch v.(type) {
	case string, float64, bool:
		return v
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// Text renders a value as text: strings as is, numbers without exponent.
func Text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func fill(text string, data map[string]any) string {
	for k, v := range data {
		text = strings.ReplaceAll(text, "{{"+k+"}}", Text(v))
	}
	return text
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
