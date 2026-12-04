package items

import (
	"context"

	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/jobs"
)

// JobItemEvent is the job kind for item events handled by automation.
const JobItemEvent = "item.event"

// Item event triggers.
const (
	TriggerCreated      = "item.created"
	TriggerTransitioned = "item.transitioned"
)

// MaxDepth stops automation rules from triggering each other forever.
const MaxDepth = 3

// Event is something that happened to an item.
type Event struct {
	ItemID  string         `json:"itemId"`
	SpaceID string         `json:"spaceId"`
	Trigger string         `json:"trigger"`
	Data    map[string]any `json:"data"`
	Depth   int            `json:"depth"`
}

type depthKey struct{}

// WithDepth marks ctx as running automation at the given depth; changes made
// with it emit events one level deeper.
func WithDepth(ctx context.Context, n int) context.Context {
	return context.WithValue(ctx, depthKey{}, n)
}

// Depth returns the automation depth of ctx (0 for people and API calls).
func Depth(ctx context.Context) int {
	n, _ := ctx.Value(depthKey{}).(int)
	return n
}

// emit queues an item event for automation when the space has an enabled
// rule for it. It is called in the transaction of the change.
func emit(ctx context.Context, db identity.DB, it Item, trigger string, data map[string]any) error {
	d := Depth(ctx)
	if d >= MaxDepth {
		return nil
	}
	var has bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM automation_rules WHERE space_id = $1 AND trigger = $2 AND enabled)`,
		it.SpaceID, trigger).Scan(&has); err != nil || !has {
		return err
	}
	return jobs.Enqueue(ctx, db, JobItemEvent, Event{ItemID: it.ID, SpaceID: it.SpaceID, Trigger: trigger, Data: data, Depth: d})
}

// TransitionHook runs in the transaction of every status change, after the
// item has its new status. Other packages register hooks at start-up.
type TransitionHook func(ctx context.Context, db identity.DB, it Item) error

var transitionHooks []TransitionHook

// OnTransition registers a hook. Call it from an init function.
func OnTransition(h TransitionHook) { transitionHooks = append(transitionHooks, h) }

// Change kinds passed to change hooks.
const (
	ChangeCreated      = "created"
	ChangeUpdated      = "updated"
	ChangeTransitioned = "transitioned"
)

// ChangeHook runs in the transaction of every item creation, update and
// status change, after the change. fields names what an update changed.
type ChangeHook func(ctx context.Context, db identity.DB, it Item, change string, fields []string) error

var changeHooks []ChangeHook

// OnChange registers a hook. Call it from an init function.
func OnChange(h ChangeHook) { changeHooks = append(changeHooks, h) }

func runChangeHooks(ctx context.Context, db identity.DB, it Item, change string, fields []string) error {
	for _, h := range changeHooks {
		if err := h(ctx, db, it, change, fields); err != nil {
			return err
		}
	}
	return nil
}
