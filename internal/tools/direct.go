package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/spaces"
)

// Tools for items, risks, controls, search and page reads call those
// modules directly, as the user in ctx: items.As, risks.Open, controls.As,
// search.Search and views apply the same rules as the REST API (ADR 0004),
// and the audit actor in ctx records a change as made through MCP or the
// assistant. Other tools still call the REST API through Env.Caller.

// principal is the user the tool acts for.
func principal(ctx context.Context) (auth.Principal, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return p, &Error{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "not signed in"}
	}
	return p, nil
}

// tx runs f in a transaction and reports errors the way the REST API
// would, so models see the same messages whichever path a tool takes.
func (e Env) tx(ctx context.Context, f func(pgx.Tx) error) error {
	if e.DB == nil {
		return errors.New("tools: Env.DB is not set")
	}
	return apiError(db.WithTx(ctx, e.DB, f))
}

// read runs f outside a transaction, with the same error reporting.
func (e Env) read(f func(identity.DB) error) error {
	if e.DB == nil {
		return errors.New("tools: Env.DB is not set")
	}
	return apiError(f(e.DB))
}

// visibleSpace is the id of the space with key, or authz.ErrForbidden
// (reported as not found) when p may not see it.
func visibleSpace(ctx context.Context, db identity.DB, p auth.Principal, key string) (string, error) {
	s, err := spaces.GetByKey(ctx, db, strings.TrimSpace(key))
	if err != nil {
		return "", err
	}
	role, err := authz.SpaceRole(ctx, db, p, s.ID)
	if err != nil {
		return "", err
	}
	if !role.Allows(authz.ViewSpace) {
		return "", authz.ErrForbidden
	}
	return s.ID, nil
}

// apiError turns a domain error into the *Error the REST API would have
// returned. Unexpected errors pass through and are logged by the caller.
func apiError(err error) error {
	trim := func(prefix error) string { return strings.TrimPrefix(err.Error(), prefix.Error()+": ") }
	switch {
	case err == nil:
		return nil
	case errors.Is(err, identity.ErrNotFound), errors.Is(err, authz.ErrForbidden):
		return &Error{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
	case errors.Is(err, authz.ErrDenied):
		return &Error{Status: http.StatusForbidden, Code: "forbidden", Message: trim(authz.ErrDenied)}
	case errors.Is(err, items.ErrVersionConflict), errors.Is(err, identity.ErrConflict):
		return &Error{Status: http.StatusConflict, Code: "conflict", Message: trim(identity.ErrConflict)}
	case items.IsQueryError(err):
		return &Error{Status: http.StatusBadRequest, Code: "invalid_query", Message: err.Error()}
	case errors.Is(err, identity.ErrInvalid):
		return &Error{Status: http.StatusBadRequest, Code: "invalid", Message: err.Error()}
	}
	return err
}

// asMap is v as the REST API would have encoded it. Tools shape their
// results from that map, so a view that cannot be encoded is an error, not
// an empty result.
func asMap(v any) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("tools: encode %T: %w", v, err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("tools: %T is not a JSON object: %w", v, err)
	}
	return m, nil
}

// raw encodes each value of m as JSON, for patch types keyed by name.
func raw(m map[string]any) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(m))
	for k, v := range m {
		b, _ := json.Marshal(v)
		out[k] = b
	}
	return out
}

func today() time.Time { return time.Now().UTC() }
