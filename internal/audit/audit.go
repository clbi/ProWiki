// Package audit writes entries to the append-only audit log.
//
// Every write in the service layer records an entry in the same transaction
// as the change itself (ADR 0008).
package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/clbi/prowiki/internal/security"
)

// ActorType says what kind of principal made a change.
type ActorType string

const (
	ActorUser    ActorType = "user"
	ActorSystem  ActorType = "system"
	ActorAPI     ActorType = "api"
	ActorWebhook ActorType = "webhook"
	ActorMCP     ActorType = "mcp"
	ActorAI      ActorType = "ai"
	ActorSCIM    ActorType = "scim"
)

// Source says which entry point a change came through.
type Source string

const (
	SourceUI      Source = "ui"
	SourceAPI     Source = "api"
	SourceWebhook Source = "webhook"
	SourceMCP     Source = "mcp"
	SourceAI      Source = "ai"
	SourceSCIM    Source = "scim"
	SourceImport  Source = "import"
	SourceSystem  Source = "system"
)

// Actor identifies who made a change and through which entry point.
type Actor struct {
	ID     *string // user id (uuid) when known
	Type   ActorType
	Source Source
}

// SystemActor is used for changes made by ProWiki itself, such as scheduled jobs.
var SystemActor = Actor{Type: ActorSystem, Source: SourceSystem}

type actorKey struct{}

// WithActor returns a context carrying the actor.
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

// ActorFrom returns the actor in ctx, or false if none is set.
func ActorFrom(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(actorKey{}).(Actor)
	return a, ok
}

// Entry is one audit record.
type Entry struct {
	Action     string // e.g. "space.create", "item.transition"
	ObjectType string // e.g. "space", "item", "page"
	ObjectID   string
	SpaceID    *string
	Before     any // marshaled to JSON; nil means no value
	After      any
	Metadata   map[string]any
}

// Execer is satisfied by pgx.Tx, *pgxpool.Pool and *pgx.Conn.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// ErrNoActor is returned when Record is called without an actor in the context.
var ErrNoActor = errors.New("audit: no actor in context")

// Record writes e using the actor from ctx. Call it with the same
// transaction that makes the change.
func Record(ctx context.Context, db Execer, e Entry) error {
	actor, ok := ActorFrom(ctx)
	if !ok {
		return ErrNoActor
	}
	if e.Action == "" || e.ObjectType == "" || e.ObjectID == "" {
		return errors.New("audit: action, object type and object id are required")
	}
	before, err := marshal(e.Before)
	if err != nil {
		return fmt.Errorf("audit: before: %w", err)
	}
	after, err := marshal(e.After)
	if err != nil {
		return fmt.Errorf("audit: after: %w", err)
	}
	meta := e.Metadata
	if meta == nil {
		meta = map[string]any{}
	}
	metaJSON, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("audit: metadata: %w", err)
	}
	_, err = db.Exec(ctx, `
		INSERT INTO audit_log (actor_id, actor_type, source, action, object_type, object_id, space_id, before, after, metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		actor.ID, string(actor.Type), string(actor.Source), e.Action, e.ObjectType, e.ObjectID, e.SpaceID, before, after, metaJSON)
	if err != nil {
		return fmt.Errorf("audit: insert: %w", err)
	}
	// Changes to users, roles, permissions, tokens and settings also go to
	// the security log.
	if security.IsAdminAction(e.Action) {
		return security.LogAdmin(ctx, db, security.AdminChange{Action: e.Action, ObjectType: e.ObjectType, ObjectID: e.ObjectID,
			SpaceID: e.SpaceID, ActorID: actor.ID, ActorType: string(actor.Type), Source: string(actor.Source), Before: before, After: after})
	}
	return nil
}

// EnsurePartitions creates monthly audit partitions for the coming months.
func EnsurePartitions(ctx context.Context, db Execer, monthsAhead int) error {
	_, err := db.Exec(ctx, "SELECT audit_log_ensure_partitions($1)", monthsAhead)
	return err
}

func marshal(v any) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	return json.Marshal(v)
}
