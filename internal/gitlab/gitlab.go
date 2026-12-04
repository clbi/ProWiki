// Package gitlab connects a space to a GitLab project or group through
// inbound webhooks (spec 7.1, ADR 0006, backlog P-18).
//
// Deliveries are stored first and processed by a background job. Item keys
// such as PROD-12 are found in branch names, merge request titles and
// descriptions, and commit messages. Events become automation triggers
// (gitlab.mr.merged, ...) handled by package automation.
package gitlab

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/automation"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/jobs"
)

// JobDelivery is the job kind that processes a stored delivery.
const JobDelivery = "gitlab.delivery"

// Integration is a GitLab connection of a space.
type Integration struct {
	ID        string    `json:"id"`
	SpaceID   string    `json:"spaceId"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"createdAt"`
}

type config struct {
	URL string `json:"url"`
}

func hashSecret(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

func scanIntegration(r pgx.CollectableRow) (Integration, error) {
	var in Integration
	var c config
	err := r.Scan(&in.ID, &in.SpaceID, &in.Name, &c, &in.Enabled, &in.CreatedAt)
	in.URL = c.URL
	return in, err
}

const columns = `id, space_id, name, config, enabled, created_at`

// List returns a space's GitLab integrations.
func List(ctx context.Context, db identity.DB, spaceID string) ([]Integration, error) {
	rows, err := db.Query(ctx, `SELECT `+columns+` FROM integrations WHERE space_id = $1 AND kind = 'gitlab' ORDER BY created_at`, spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanIntegration)
}

// Get returns an integration by id.
func Get(ctx context.Context, db identity.DB, id string) (Integration, error) {
	rows, err := db.Query(ctx, `SELECT `+columns+` FROM integrations WHERE id::text = $1 AND kind = 'gitlab'`, id)
	if err != nil {
		return Integration{}, err
	}
	in, err := pgx.CollectExactlyOneRow(rows, scanIntegration)
	if errors.Is(err, pgx.ErrNoRows) {
		return in, identity.ErrNotFound
	}
	return in, err
}

// New holds the fields for Create.
type New struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	// DefaultRules adds the standard automation rules (default true).
	DefaultRules *bool `json:"defaultRules"`
}

// Create adds an integration and returns it with its webhook secret, which
// is not stored in readable form and cannot be shown again.
func Create(ctx context.Context, db identity.DB, spaceID, creatorID string, n New) (Integration, string, error) {
	n.Name = strings.TrimSpace(n.Name)
	if n.Name == "" {
		n.Name = "GitLab"
	}
	if len(n.Name) > 200 {
		return Integration{}, "", fmt.Errorf("%w: name is too long", identity.ErrInvalid)
	}
	if n.URL != "" {
		u, err := url.Parse(n.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return Integration{}, "", fmt.Errorf("%w: GitLab URL must be an http or https URL", identity.ErrInvalid)
		}
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return Integration{}, "", err
	}
	secret := "pwg_" + hex.EncodeToString(b)
	rows, err := db.Query(ctx, `INSERT INTO integrations (space_id, kind, name, secret_hash, config, created_by)
		VALUES ($1, 'gitlab', $2, $3, $4, NULLIF($5, '')::uuid) RETURNING `+columns,
		spaceID, n.Name, hashSecret(secret), config{URL: n.URL}, creatorID)
	if err != nil {
		return Integration{}, "", err
	}
	in, err := pgx.CollectExactlyOneRow(rows, scanIntegration)
	if err != nil {
		return Integration{}, "", err
	}
	if n.DefaultRules == nil || *n.DefaultRules {
		if err := createDefaultRules(ctx, db, spaceID, creatorID); err != nil {
			return Integration{}, "", err
		}
	}
	return in, secret, audit.Record(ctx, db, audit.Entry{Action: "integration.create", ObjectType: "integration", ObjectID: in.ID, SpaceID: &spaceID, After: in})
}

// createDefaultRules adds the rules from spec 7.1, using the space's own
// status names for "in progress" and "done".
func createDefaultRules(ctx context.Context, db identity.DB, spaceID, creatorID string) error {
	wfs, err := items.ListWorkflows(ctx, db, spaceID)
	if err != nil {
		return err
	}
	pick := func(cat string) string {
		for _, w := range wfs {
			for _, s := range w.Statuses {
				if s.Category == cat {
					return s.Name
				}
			}
		}
		return ""
	}
	start, done := pick(items.CategoryInProgress), pick(items.CategoryDone)
	var rules []automation.Rule
	if start != "" {
		for _, t := range []struct{ trigger, what string }{{"gitlab.branch.created", "a branch is created"}, {"gitlab.mr.opened", "a merge request is opened"}} {
			rules = append(rules, automation.Rule{Name: "GitLab: start work when " + t.what, Enabled: true, Trigger: t.trigger,
				Condition: "category = todo", Actions: []automation.Action{{Type: "transition", Status: start}}})
		}
	}
	if done != "" {
		rules = append(rules, automation.Rule{Name: "GitLab: finish when the merge request is merged", Enabled: true, Trigger: "gitlab.mr.merged",
			Condition: "category != done", Actions: []automation.Action{{Type: "transition", Status: done}}})
	}
	rules = append(rules, automation.Rule{Name: "GitLab: comment when a pipeline fails", Enabled: true, Trigger: "gitlab.pipeline.failed",
		Actions: []automation.Action{{Type: "comment", Text: "Pipeline failed on {{ref}}: {{url}}"}}})
	for _, r := range rules {
		if _, err := automation.Create(ctx, db, spaceID, creatorID, r); err != nil {
			return err
		}
	}
	return nil
}

// Delete removes an integration and its deliveries. Links to GitLab objects
// stay on the items.
func Delete(ctx context.Context, db identity.DB, in Integration) error {
	if _, err := db.Exec(ctx, `DELETE FROM integrations WHERE id = $1`, in.ID); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "integration.delete", ObjectType: "integration", ObjectID: in.ID, SpaceID: &in.SpaceID, Before: in})
}

// ErrBadToken is returned when a webhook's token does not match.
var ErrBadToken = errors.New("invalid webhook token")

// Verify returns the enabled integration if token is its secret.
func Verify(ctx context.Context, db identity.DB, id, token string) (Integration, error) {
	var hash []byte
	var enabled bool
	err := db.QueryRow(ctx, `SELECT secret_hash, enabled FROM integrations WHERE id::text = $1 AND kind = 'gitlab'`, id).Scan(&hash, &enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		hashSecret(token) // same work either way
		return Integration{}, ErrBadToken
	}
	if err != nil {
		return Integration{}, err
	}
	if subtle.ConstantTimeCompare(hash, hashSecret(token)) != 1 || !enabled {
		return Integration{}, ErrBadToken
	}
	return Get(ctx, db, id)
}

// Receive stores a delivery and queues it for processing. A delivery with a
// UUID seen before is ignored and reported as a duplicate.
func Receive(ctx context.Context, db identity.DB, in Integration, eventUUID, event string, payload []byte) (string, bool, error) {
	if !json.Valid(payload) {
		return "", false, fmt.Errorf("%w: payload is not JSON", identity.ErrInvalid)
	}
	var uuid *string
	if eventUUID != "" {
		uuid = &eventUUID
	}
	var id string
	err := db.QueryRow(ctx, `INSERT INTO webhook_deliveries (integration_id, event_uuid, event, payload) VALUES ($1, $2, $3, $4)
		ON CONFLICT (integration_id, event_uuid) DO NOTHING RETURNING id`, in.ID, uuid, event, json.RawMessage(payload)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", true, nil
	}
	if err != nil {
		return "", false, err
	}
	return id, false, jobs.Enqueue(ctx, db, JobDelivery, map[string]string{"deliveryId": id})
}

// Delivery is a stored webhook call.
type Delivery struct {
	ID          string          `json:"id"`
	Event       string          `json:"event"`
	Status      string          `json:"status"`
	Result      string          `json:"result"`
	ReceivedAt  time.Time       `json:"receivedAt"`
	ProcessedAt *time.Time      `json:"processedAt"`
	Payload     json.RawMessage `json:"payload,omitempty"`
}

// Deliveries returns the latest deliveries of an integration, without payloads.
func Deliveries(ctx context.Context, db identity.DB, integrationID string, limit int) ([]Delivery, error) {
	rows, err := db.Query(ctx, `SELECT id, event, status, result, received_at, processed_at, NULL::jsonb FROM webhook_deliveries
		WHERE integration_id = $1 ORDER BY received_at DESC LIMIT $2`, integrationID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Delivery])
}

// GetDelivery returns one delivery with its payload.
func GetDelivery(ctx context.Context, db identity.DB, integrationID, id string) (Delivery, error) {
	rows, err := db.Query(ctx, `SELECT id, event, status, result, received_at, processed_at, payload FROM webhook_deliveries
		WHERE integration_id = $1 AND id::text = $2`, integrationID, id)
	if err != nil {
		return Delivery{}, err
	}
	d, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Delivery])
	if errors.Is(err, pgx.ErrNoRows) {
		return d, identity.ErrNotFound
	}
	return d, err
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

// HandleDelivery returns the job handler that processes deliveries.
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
		return db.WithTx(ctx, pool, func(tx pgx.Tx) error { return processInOrder(ctx, tx, p.DeliveryID) })
	}
}

// processInOrder handles the delivery after any earlier pending deliveries of
// the same integration. Locking the integration serialises processing, so a
// pipeline event never overtakes the merge request event it depends on.
func processInOrder(ctx context.Context, tx pgx.Tx, deliveryID string) error {
	var integrationID string
	var received time.Time
	err := tx.QueryRow(ctx, `SELECT integration_id, received_at FROM webhook_deliveries WHERE id = $1`, deliveryID).Scan(&integrationID, &received)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM integrations WHERE id = $1 FOR UPDATE`, integrationID); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT id FROM webhook_deliveries WHERE integration_id = $1 AND status = 'pending'
		AND (received_at < $2 OR id = $3) ORDER BY received_at, id`, integrationID, received, deliveryID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := Process(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// Process handles a stored delivery and records the outcome on it.
func Process(ctx context.Context, tx pgx.Tx, deliveryID string) error {
	var integrationID, spaceID, spaceKey string
	var payload json.RawMessage
	var current string
	err := tx.QueryRow(ctx, `SELECT d.integration_id, s.id, s.key, d.payload, d.status FROM webhook_deliveries d
		JOIN integrations n ON n.id = d.integration_id JOIN spaces s ON s.id = n.space_id
		WHERE d.id = $1 FOR UPDATE OF d`, deliveryID).Scan(&integrationID, &spaceID, &spaceKey, &payload, &current)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // integration deleted
	}
	if err != nil {
		return err
	}
	if current != "pending" {
		return nil // already handled with an earlier job
	}
	p := &processor{tx: tx, integrationID: integrationID, spaceID: spaceID, spaceKey: spaceKey}
	status, result := "processed", ""
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	p.tx = sp
	if err := p.handle(ctx, payload); err != nil {
		_ = sp.Rollback(ctx)
		status, result = "failed", err.Error()
	} else {
		if err := sp.Commit(ctx); err != nil {
			return err
		}
		result = strings.Join(p.log, "; ")
		if len(p.log) == 0 {
			status, result = "ignored", p.ignored
		}
	}
	_, err = tx.Exec(ctx, `UPDATE webhook_deliveries SET status = $2, result = $3, processed_at = now() WHERE id = $1`, deliveryID, status, result)
	return err
}

func keyPattern(spaceKey string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9])` + regexp.QuoteMeta(spaceKey) + `-([0-9]{1,18})(?:[^A-Za-z0-9]|$)`)
}

// FindKeys returns the distinct item numbers of the space referenced in texts.
func FindKeys(spaceKey string, texts ...string) []int64 {
	re := keyPattern(spaceKey)
	seen := map[int64]bool{}
	var out []int64
	for _, t := range texts {
		for _, m := range re.FindAllStringSubmatch(t, -1) {
			n, err := strconv.ParseInt(m[1], 10, 64)
			if err == nil && !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	return out
}

type processor struct {
	tx            pgx.Tx
	integrationID string
	spaceID       string
	spaceKey      string
	log           []string
	ignored       string
}

type project struct {
	Path   string `json:"path_with_namespace"`
	WebURL string `json:"web_url"`
}

type user struct {
	Name     string `json:"name"`
	Username string `json:"username"`
}

type payloadT struct {
	ObjectKind string  `json:"object_kind"`
	Project    project `json:"project"`
	User       user    `json:"user"`
	UserName   string  `json:"user_name"`
	// push
	Before  string `json:"before"`
	After   string `json:"after"`
	Ref     string `json:"ref"`
	Commits []struct {
		ID      string `json:"id"`
		Message string `json:"message"`
		Title   string `json:"title"`
		URL     string `json:"url"`
	} `json:"commits"`
	// merge_request and pipeline
	Attrs struct {
		ID           int64  `json:"id"`
		IID          int64  `json:"iid"`
		Title        string `json:"title"`
		Description  string `json:"description"`
		SourceBranch string `json:"source_branch"`
		State        string `json:"state"`
		Action       string `json:"action"`
		URL          string `json:"url"`
		Ref          string `json:"ref"`
		Status       string `json:"status"`
	} `json:"object_attributes"`
	MergeRequest *struct {
		IID   int64  `json:"iid"`
		Title string `json:"title"`
		URL   string `json:"url"`
	} `json:"merge_request"`
}

const zeroSHA = "0000000000000000000000000000000000000000"

func (p *processor) handle(ctx context.Context, raw json.RawMessage) error {
	var pl payloadT
	if err := json.Unmarshal(raw, &pl); err != nil {
		return fmt.Errorf("invalid payload: %w", err)
	}
	switch pl.ObjectKind {
	case "push":
		return p.push(ctx, pl)
	case "merge_request":
		return p.mergeRequest(ctx, pl)
	case "pipeline":
		return p.pipeline(ctx, pl)
	}
	p.ignored = "event " + pl.ObjectKind + " is not used"
	return nil
}

func (p *processor) item(ctx context.Context, n int64) (items.Item, bool, error) {
	it, err := items.GetByKey(ctx, p.tx, p.spaceKey+"-"+strconv.FormatInt(n, 10))
	if errors.Is(err, identity.ErrNotFound) || (err == nil && it.SpaceID != p.spaceID) {
		return it, false, nil
	}
	return it, err == nil, err
}

func (p *processor) link(ctx context.Context, it items.Item, l items.ExternalLink) error {
	_, err := items.UpsertExternalLink(ctx, p.tx, it.ID, &p.integrationID, l)
	return err
}

func (p *processor) fire(ctx context.Context, it items.Item, trigger string, data map[string]any) error {
	p.log = append(p.log, it.Key+": "+strings.TrimPrefix(trigger, "gitlab."))
	// Reload: an earlier rule may have changed the item.
	it, err := items.Get(ctx, p.tx, it.ID)
	if err != nil {
		return err
	}
	return automation.Fire(ctx, p.tx, it, trigger, data)
}

func (p *processor) push(ctx context.Context, pl payloadT) error {
	if !strings.HasPrefix(pl.Ref, "refs/heads/") {
		p.ignored = "tag pushes are not used yet"
		return nil
	}
	branch := strings.TrimPrefix(pl.Ref, "refs/heads/")
	created, deleted := pl.Before == zeroSHA, pl.After == zeroSHA
	state := "active"
	if deleted {
		state = "deleted"
	}
	branchLink := items.ExternalLink{Kind: "gitlab_branch", ExternalID: pl.Project.Path + ":" + branch,
		URL: pl.Project.WebURL + "/-/tree/" + branch, Title: branch, State: state}
	data := map[string]any{"branch": branch, "ref": branch, "url": branchLink.URL, "project": pl.Project.Path, "user": firstNonEmpty(pl.UserName, pl.User.Name)}
	for _, n := range FindKeys(p.spaceKey, branch) {
		it, ok, err := p.item(ctx, n)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if err := p.link(ctx, it, branchLink); err != nil {
			return err
		}
		if created {
			if err := p.fire(ctx, it, "gitlab.branch.created", data); err != nil {
				return err
			}
		} else {
			p.log = append(p.log, it.Key+": branch "+state)
		}
	}
	for _, c := range pl.Commits {
		for _, n := range FindKeys(p.spaceKey, c.Message) {
			it, ok, err := p.item(ctx, n)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			title := firstNonEmpty(c.Title, strings.SplitN(c.Message, "\n", 2)[0])
			if err := p.link(ctx, it, items.ExternalLink{Kind: "gitlab_commit", ExternalID: c.ID, URL: c.URL, Title: title, State: branch}); err != nil {
				return err
			}
			p.log = append(p.log, it.Key+": commit "+shortSHA(c.ID))
		}
	}
	if len(p.log) == 0 {
		p.ignored = "no " + p.spaceKey + " keys in branch " + branch + " or its commits"
	}
	return nil
}

func (p *processor) mergeRequest(ctx context.Context, pl payloadT) error {
	a := pl.Attrs
	mrID := pl.Project.Path + "!" + strconv.FormatInt(a.IID, 10)
	targets := map[string]items.Item{}
	for _, n := range FindKeys(p.spaceKey, a.Title, a.Description, a.SourceBranch) {
		it, ok, err := p.item(ctx, n)
		if err != nil {
			return err
		}
		if ok {
			targets[it.ID] = it
		}
	}
	linked, err := items.ItemsLinkedTo(ctx, p.tx, p.integrationID, "gitlab_mr", mrID)
	if err != nil {
		return err
	}
	for _, id := range linked {
		if _, ok := targets[id]; !ok {
			it, err := items.Get(ctx, p.tx, id)
			if err != nil {
				return err
			}
			targets[id] = it
		}
	}
	if len(targets) == 0 {
		p.ignored = "no " + p.spaceKey + " keys in merge request !" + strconv.FormatInt(a.IID, 10)
		return nil
	}
	trigger := map[string]string{"open": "gitlab.mr.opened", "reopen": "gitlab.mr.opened", "merge": "gitlab.mr.merged", "close": "gitlab.mr.closed"}[a.Action]
	data := map[string]any{"url": a.URL, "title": a.Title, "iid": a.IID, "branch": a.SourceBranch, "ref": a.SourceBranch,
		"project": pl.Project.Path, "user": firstNonEmpty(pl.User.Name, pl.UserName), "state": a.State}
	for _, it := range sortedItems(targets) {
		if err := p.link(ctx, it, items.ExternalLink{Kind: "gitlab_mr", ExternalID: mrID, URL: a.URL,
			Title: "!" + strconv.FormatInt(a.IID, 10) + " " + a.Title, State: a.State}); err != nil {
			return err
		}
		if trigger == "" {
			p.log = append(p.log, it.Key+": merge request "+a.State)
			continue
		}
		if err := p.fire(ctx, it, trigger, data); err != nil {
			return err
		}
	}
	return nil
}

func (p *processor) pipeline(ctx context.Context, pl payloadT) error {
	a := pl.Attrs
	var ids []string
	var err error
	if pl.MergeRequest != nil {
		ids, err = items.ItemsLinkedTo(ctx, p.tx, p.integrationID, "gitlab_mr", pl.Project.Path+"!"+strconv.FormatInt(pl.MergeRequest.IID, 10))
		if err != nil {
			return err
		}
	}
	if len(ids) == 0 {
		ids, err = items.ItemsLinkedTo(ctx, p.tx, p.integrationID, "gitlab_branch", pl.Project.Path+":"+a.Ref)
		if err != nil {
			return err
		}
	}
	if len(ids) == 0 {
		p.ignored = "no items linked to " + a.Ref
		return nil
	}
	pipeURL := firstNonEmpty(a.URL, pl.Project.WebURL+"/-/pipelines/"+strconv.FormatInt(a.ID, 10))
	trigger := map[string]string{"failed": "gitlab.pipeline.failed", "success": "gitlab.pipeline.succeeded"}[a.Status]
	data := map[string]any{"url": pipeURL, "ref": a.Ref, "branch": a.Ref, "status": a.Status, "project": pl.Project.Path, "user": pl.User.Name}
	for _, id := range ids {
		it, err := items.Get(ctx, p.tx, id)
		if err != nil {
			return err
		}
		if err := p.link(ctx, it, items.ExternalLink{Kind: "gitlab_pipeline", ExternalID: pl.Project.Path + ":" + a.Ref, URL: pipeURL,
			Title: "Pipeline #" + strconv.FormatInt(a.ID, 10) + " on " + a.Ref, State: a.Status}); err != nil {
			return err
		}
		if trigger == "" {
			p.log = append(p.log, it.Key+": pipeline "+a.Status)
			continue
		}
		if err := p.fire(ctx, it, trigger, data); err != nil {
			return err
		}
	}
	return nil
}

func sortedItems(m map[string]items.Item) []items.Item {
	out := make([]items.Item, 0, len(m))
	for _, it := range m {
		out = append(out, it)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Number < out[j-1].Number; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

func shortSHA(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	return s
}
