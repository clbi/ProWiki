// Package automation runs rules of the form "when X happens to an item, if
// it matches a query, do Y" (spec 4.5, backlog P-17). Triggers come from item
// events and from integrations such as GitLab (ADR 0006).
package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/jobs"
	"github.com/clbi/prowiki/internal/query"
)

// Triggers that rules can listen to.
var Triggers = []string{
	items.TriggerCreated,
	items.TriggerTransitioned,
	"gitlab.branch.created",
	"gitlab.mr.opened",
	"gitlab.mr.merged",
	"gitlab.mr.closed",
	"gitlab.pipeline.failed",
	"gitlab.pipeline.succeeded",
	TriggerWebhook,
}

// TriggerWebhook fires when a generic inbound webhook matches an item.
const TriggerWebhook = "webhook.received"

// Action types.
var ActionTypes = []string{"transition", "assign", "add_label", "comment", "update"}

// Action is one step of a rule.
type Action struct {
	Type string `json:"type"`
	// transition: target status name.
	Status string `json:"status,omitempty"`
	// assign: a user id, "reporter" or "none".
	User string `json:"user,omitempty"`
	// add_label: the label.
	Label string `json:"label,omitempty"`
	// comment: text; {{key}} placeholders are filled from the event, e.g. {{url}}.
	Text string `json:"text,omitempty"`
	// update: an item patch, as for PATCH /items/{key}.
	Patch map[string]json.RawMessage `json:"patch,omitempty"`
}

// Rule is an automation rule in a space.
type Rule struct {
	ID        string `json:"id"`
	SpaceID   string `json:"spaceId"`
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	Trigger   string `json:"trigger"`
	Condition string `json:"condition"`
	ToStatus  string `json:"toStatus"`
	// IntegrationID and Event limit webhook.received rules to one inbound
	// webhook and one event name.
	IntegrationID *string   `json:"integrationId"`
	Event         string    `json:"event"`
	Actions       []Action  `json:"actions"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

func (r *Rule) validate() error {
	r.Name = strings.TrimSpace(r.Name)
	r.Condition = strings.TrimSpace(r.Condition)
	r.ToStatus = strings.TrimSpace(r.ToStatus)
	if r.Name == "" || len(r.Name) > 200 {
		return fmt.Errorf("%w: rule name must be 1 to 200 characters", identity.ErrInvalid)
	}
	if !slices.Contains(Triggers, r.Trigger) {
		return fmt.Errorf("%w: trigger must be one of %s", identity.ErrInvalid, strings.Join(Triggers, ", "))
	}
	if r.ToStatus != "" && r.Trigger != items.TriggerTransitioned {
		return fmt.Errorf("%w: a target status filter only applies to %s", identity.ErrInvalid, items.TriggerTransitioned)
	}
	r.Event = strings.TrimSpace(r.Event)
	if r.IntegrationID != nil && *r.IntegrationID == "" {
		r.IntegrationID = nil
	}
	if (r.Event != "" || r.IntegrationID != nil) && r.Trigger != TriggerWebhook {
		return fmt.Errorf("%w: a webhook or event filter only applies to %s", identity.ErrInvalid, TriggerWebhook)
	}
	if len(r.Event) > 200 {
		return fmt.Errorf("%w: event is too long", identity.ErrInvalid)
	}
	if r.Condition != "" {
		q, err := query.Compile(r.Condition, query.Env{UserID: noUser})
		if err != nil {
			return fmt.Errorf("%w: condition: %v", identity.ErrInvalid, err)
		}
		if q.OrderBy != "" {
			return fmt.Errorf("%w: a condition cannot have ORDER BY", identity.ErrInvalid)
		}
	}
	if len(r.Actions) == 0 || len(r.Actions) > 20 {
		return fmt.Errorf("%w: a rule needs 1 to 20 actions", identity.ErrInvalid)
	}
	for i := range r.Actions {
		a := &r.Actions[i]
		switch a.Type {
		case "transition":
			if a.Status = strings.TrimSpace(a.Status); a.Status == "" {
				return fmt.Errorf("%w: a transition action needs a status", identity.ErrInvalid)
			}
		case "assign":
			if a.User == "" {
				return fmt.Errorf("%w: an assign action needs a user, reporter or none", identity.ErrInvalid)
			}
		case "add_label":
			if a.Label = strings.ToLower(strings.TrimSpace(a.Label)); a.Label == "" || strings.ContainsAny(a.Label, " ,") {
				return fmt.Errorf("%w: an add_label action needs a single-word label", identity.ErrInvalid)
			}
		case "comment":
			if a.Text = strings.TrimSpace(a.Text); a.Text == "" || len(a.Text) > 5000 {
				return fmt.Errorf("%w: a comment action needs text up to 5000 characters", identity.ErrInvalid)
			}
		case "update":
			if len(a.Patch) == 0 {
				return fmt.Errorf("%w: an update action needs a patch", identity.ErrInvalid)
			}
		default:
			return fmt.Errorf("%w: action type must be one of %s", identity.ErrInvalid, strings.Join(ActionTypes, ", "))
		}
	}
	return nil
}

// noUser stands in for me() in conditions; rules run without a user.
const noUser = "00000000-0000-0000-0000-000000000000"

const columns = `id, space_id, name, enabled, trigger, condition, to_status, integration_id, event, actions, created_at, updated_at`

func scanRule(r pgx.CollectableRow) (Rule, error) {
	var x Rule
	err := r.Scan(&x.ID, &x.SpaceID, &x.Name, &x.Enabled, &x.Trigger, &x.Condition, &x.ToStatus, &x.IntegrationID, &x.Event, &x.Actions, &x.CreatedAt, &x.UpdatedAt)
	return x, err
}

// List returns a space's rules in order.
func List(ctx context.Context, db identity.DB, spaceID string) ([]Rule, error) {
	rows, err := db.Query(ctx, `SELECT `+columns+` FROM automation_rules WHERE space_id = $1 ORDER BY position, created_at`, spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanRule)
}

// Get returns a rule in a space.
func Get(ctx context.Context, db identity.DB, spaceID, id string) (Rule, error) {
	rows, err := db.Query(ctx, `SELECT `+columns+` FROM automation_rules WHERE space_id = $1 AND id::text = $2`, spaceID, id)
	if err != nil {
		return Rule{}, err
	}
	r, err := pgx.CollectExactlyOneRow(rows, scanRule)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, identity.ErrNotFound
	}
	return r, err
}

// Create adds a rule last in the space's order.
func Create(ctx context.Context, db identity.DB, spaceID, creatorID string, r Rule) (Rule, error) {
	if err := r.validate(); err != nil {
		return Rule{}, err
	}
	if err := checkIntegration(ctx, db, spaceID, r.IntegrationID); err != nil {
		return Rule{}, err
	}
	rows, err := db.Query(ctx, `INSERT INTO automation_rules (space_id, name, enabled, trigger, condition, to_status, actions, created_by, position,
			integration_id, event)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, '')::uuid, (SELECT coalesce(max(position) + 1, 0) FROM automation_rules WHERE space_id = $1),
			$9, $10)
		RETURNING `+columns, spaceID, r.Name, r.Enabled, r.Trigger, r.Condition, r.ToStatus, r.Actions, creatorID, r.IntegrationID, r.Event)
	if err != nil {
		return Rule{}, err
	}
	out, err := pgx.CollectExactlyOneRow(rows, scanRule)
	if err != nil {
		return Rule{}, err
	}
	return out, audit.Record(ctx, db, audit.Entry{Action: "automation_rule.create", ObjectType: "automation_rule", ObjectID: out.ID, SpaceID: &spaceID, After: out})
}

// Update replaces a rule.
func Update(ctx context.Context, db identity.DB, spaceID, id string, r Rule) (Rule, error) {
	before, err := Get(ctx, db, spaceID, id)
	if err != nil {
		return Rule{}, err
	}
	if err := r.validate(); err != nil {
		return Rule{}, err
	}
	if err := checkIntegration(ctx, db, spaceID, r.IntegrationID); err != nil {
		return Rule{}, err
	}
	rows, err := db.Query(ctx, `UPDATE automation_rules SET name = $2, enabled = $3, trigger = $4, condition = $5, to_status = $6,
		actions = $7, integration_id = $8, event = $9, updated_at = now() WHERE id = $1 RETURNING `+columns,
		before.ID, r.Name, r.Enabled, r.Trigger, r.Condition, r.ToStatus, r.Actions, r.IntegrationID, r.Event)
	if err != nil {
		return Rule{}, err
	}
	out, err := pgx.CollectExactlyOneRow(rows, scanRule)
	if err != nil {
		return Rule{}, err
	}
	return out, audit.Record(ctx, db, audit.Entry{Action: "automation_rule.update", ObjectType: "automation_rule", ObjectID: id, SpaceID: &spaceID,
		Before: before, After: out})
}

// checkIntegration makes sure a rule's webhook filter names an inbound
// webhook of the same space.
func checkIntegration(ctx context.Context, db identity.DB, spaceID string, id *string) error {
	if id == nil {
		return nil
	}
	var ok bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM integrations WHERE id::text = $1 AND space_id = $2 AND kind = 'webhook')`,
		*id, spaceID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: the webhook filter must be an inbound webhook of this space", identity.ErrInvalid)
	}
	return nil
}

// Delete removes a rule.
func Delete(ctx context.Context, db identity.DB, spaceID, id string) error {
	r, err := Get(ctx, db, spaceID, id)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `DELETE FROM automation_rules WHERE id = $1`, r.ID); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "automation_rule.delete", ObjectType: "automation_rule", ObjectID: r.ID, SpaceID: &spaceID, Before: r})
}

// Run is a record of a rule firing.
type Run struct {
	ID        int64     `json:"id"`
	RuleID    string    `json:"ruleId"`
	RuleName  string    `json:"ruleName"`
	ItemKey   *string   `json:"itemKey"`
	Trigger   string    `json:"trigger"`
	Outcome   string    `json:"outcome"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"createdAt"`
}

// Runs returns the latest rule runs in a space.
func Runs(ctx context.Context, db identity.DB, spaceID string, limit int) ([]Run, error) {
	rows, err := db.Query(ctx, `SELECT r.id, r.rule_id, ar.name, s.key || '-' || i.number, r.trigger, r.outcome, r.message, r.created_at
		FROM automation_runs r JOIN automation_rules ar ON ar.id = r.rule_id
		LEFT JOIN items i ON i.id = r.item_id LEFT JOIN spaces s ON s.id = i.space_id
		WHERE ar.space_id = $1 ORDER BY r.id DESC LIMIT $2`, spaceID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Run])
}

// Fire runs the space's enabled rules for a trigger on an item. Each rule
// runs in a savepoint: a failing rule is rolled back and logged, and the
// others still run. data carries event details for conditions and comments.
func Fire(ctx context.Context, tx pgx.Tx, it items.Item, trigger string, data map[string]any) error {
	integrationID, _ := data["integrationId"].(string)
	rows, err := tx.Query(ctx, `SELECT `+columns+` FROM automation_rules WHERE space_id = $1 AND trigger = $2 AND enabled
		AND (integration_id IS NULL OR integration_id::text = $3)
		ORDER BY position, created_at`, it.SpaceID, trigger, integrationID)
	if err != nil {
		return err
	}
	rules, err := pgx.CollectRows(rows, scanRule)
	if err != nil {
		return err
	}
	if _, ok := audit.ActorFrom(ctx); !ok {
		ctx = audit.WithActor(ctx, audit.SystemActor)
	}
	for _, r := range rules {
		outcome, msg := "done", ""
		sp, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		ok, why, err := matches(ctx, sp, r, it, data)
		if err == nil && ok {
			err = apply(ctx, sp, r, it.ID, data)
		}
		switch {
		case err != nil:
			_ = sp.Rollback(ctx)
			outcome, msg = "failed", strings.TrimPrefix(err.Error(), identity.ErrInvalid.Error()+": ")
		case !ok:
			_ = sp.Rollback(ctx)
			outcome, msg = "skipped", why
		default:
			if err := sp.Commit(ctx); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO automation_runs (rule_id, item_id, trigger, outcome, message) VALUES ($1, $2, $3, $4, $5)`,
			r.ID, it.ID, trigger, outcome, msg); err != nil {
			return err
		}
	}
	return nil
}

func matches(ctx context.Context, db identity.DB, r Rule, it items.Item, data map[string]any) (bool, string, error) {
	if r.Event != "" {
		ev := fmt.Sprint(data["event"])
		if !strings.EqualFold(ev, r.Event) {
			return false, "event " + ev + ", not " + r.Event, nil
		}
	}
	if r.ToStatus != "" {
		to, _ := data["to"].(string)
		if !strings.EqualFold(to, r.ToStatus) {
			return false, "moved to " + to + ", not " + r.ToStatus, nil
		}
	}
	if r.Condition == "" {
		return true, "", nil
	}
	q, err := query.Compile(r.Condition, query.Env{UserID: noUser, ArgOffset: 1})
	if err != nil {
		return false, "", err
	}
	var ok bool
	err = db.QueryRow(ctx, `SELECT EXISTS (`+items.SelectSQL(false)+` WHERE i.id = $1 AND i.deleted_at IS NULL AND (`+q.Where+`))`,
		append([]any{it.ID}, q.Args...)...).Scan(&ok)
	if err != nil {
		return false, "", err
	}
	if !ok {
		return false, "item does not match: " + r.Condition, nil
	}
	return true, "", nil
}

func apply(ctx context.Context, db identity.DB, r Rule, itemID string, data map[string]any) error {
	for _, a := range r.Actions {
		it, err := items.Get(ctx, db, itemID)
		if err != nil {
			return err
		}
		switch a.Type {
		case "transition":
			// Rules act with space admin rights; required fields still apply.
			status := strings.TrimSpace(fill(a.Status, data))
			if strings.EqualFold(status, it.StatusName) {
				continue
			}
			if _, err := items.Move(ctx, db, itemID, status, authz.RoleAdmin); err != nil {
				return err
			}
		case "assign":
			var v any
			switch a.User {
			case "none":
				v = nil
			case "reporter":
				if it.Reporter == nil {
					continue
				}
				v = it.Reporter.ID
			default:
				v = a.User
			}
			b, _ := json.Marshal(v)
			if _, err := items.Update(ctx, db, itemID, items.Patch{"assigneeId": b}); err != nil {
				return err
			}
		case "add_label":
			if slices.Contains(it.Labels, a.Label) {
				continue
			}
			b, _ := json.Marshal(append(it.Labels, a.Label))
			if _, err := items.Update(ctx, db, itemID, items.Patch{"labels": b}); err != nil {
				return err
			}
		case "comment":
			if _, err := items.AddComment(ctx, db, it, "", textDoc(fill(a.Text, data))); err != nil {
				return err
			}
		case "update":
			if _, err := items.Update(ctx, db, itemID, fillPatch(a.Patch, data)); err != nil {
				return err
			}
		}
	}
	return nil
}

// fill replaces {{key}} with values from data.
func fill(text string, data map[string]any) string {
	for k, v := range data {
		text = strings.ReplaceAll(text, "{{"+k+"}}", fmt.Sprint(v))
	}
	return text
}

// fillPatch fills {{key}} placeholders in the string values of a patch. A
// value that is exactly one placeholder takes the event value with its JSON
// type, so {"estimate": "{{points}}"} can set a number.
func fillPatch(p map[string]json.RawMessage, data map[string]any) items.Patch {
	out := items.Patch{}
	for k, raw := range p {
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			out[k] = raw
			continue
		}
		b, err := json.Marshal(fillValue(v, data))
		if err != nil {
			out[k] = raw
			continue
		}
		out[k] = b
	}
	return out
}

func fillValue(v any, data map[string]any) any {
	switch x := v.(type) {
	case string:
		if strings.HasPrefix(x, "{{") && strings.HasSuffix(x, "}}") && strings.Count(x, "{{") == 1 {
			if dv, ok := data[x[2:len(x)-2]]; ok {
				return dv
			}
		}
		return fill(x, data)
	case []any:
		for i := range x {
			x[i] = fillValue(x[i], data)
		}
		return x
	case map[string]any:
		for k := range x {
			x[k] = fillValue(x[k], data)
		}
		return x
	}
	return v
}

// textDoc turns plain text into a rich text document, one paragraph per line.
func textDoc(text string) json.RawMessage {
	var paras []any
	for _, line := range strings.Split(text, "\n") {
		p := map[string]any{"type": "paragraph"}
		if line != "" {
			p["content"] = []any{map[string]any{"type": "text", "text": line}}
		}
		paras = append(paras, p)
	}
	b, _ := json.Marshal(map[string]any{"type": "doc", "content": paras})
	return b
}

// HandleItemEvent returns the job handler for item events.
func HandleItemEvent(pool *pgxpool.Pool) jobs.Handler {
	return func(ctx context.Context, j jobs.Job) error {
		var ev items.Event
		if err := json.Unmarshal(j.Payload, &ev); err != nil {
			return fmt.Errorf("bad item event: %w", err)
		}
		ctx = items.WithDepth(ctx, ev.Depth+1)
		ctx = audit.WithActor(ctx, audit.SystemActor)
		return db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			it, err := items.Get(ctx, tx, ev.ItemID)
			if errors.Is(err, identity.ErrNotFound) {
				return nil // deleted meanwhile
			}
			if err != nil {
				return err
			}
			return Fire(ctx, tx, it, ev.Trigger, ev.Data)
		})
	}
}
