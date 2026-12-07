package items

import (
	"context"
	"fmt"
	"strings"

	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
)

// Scope describes an SQL query over items for Caller.Visible.
type Scope struct {
	// Item and Space are the table aliases of items and spaces; "i" and
	// "s" when empty.
	Item, Space string
	// ArgOffset is how many placeholders the query already uses; Visible's
	// arguments are numbered after them.
	ArgOffset int
	// SpaceID or SpaceKey limit the query to one space. Without them,
	// archived spaces are left out unless IncludeArchived is set (for
	// items related to an item the caller has opened, such as its
	// children and links).
	SpaceID, SpaceKey string
	IncludeArchived   bool
}

// Visible returns an SQL condition, with its arguments, that holds for
// exactly the items the caller may see (ADR 0004): not deleted, in a
// space they may view, and not excluded by item or type restrictions.
// Every list, search, count and export of items uses it, so restricted
// items are never loaded or counted. Use Redact on loaded items, or
// HiddenByField in queries, for restricted fields.
func (c *Caller) Visible(s Scope) (string, []any) {
	if s.Item == "" {
		s.Item = "i"
	}
	if s.Space == "" {
		s.Space = "s"
	}
	cond, args := authz.ItemFilter(c.p, s.Item, s.Space, s.ArgOffset)
	where := []string{s.Item + ".deleted_at IS NULL", cond}
	switch {
	case s.SpaceID != "":
		args = append(args, s.SpaceID)
		where = append(where, fmt.Sprintf("%s.id = $%d", s.Space, s.ArgOffset+len(args)))
	case s.SpaceKey != "":
		args = append(args, strings.ToUpper(strings.TrimSpace(s.SpaceKey)))
		where = append(where, fmt.Sprintf("%s.key = $%d", s.Space, s.ArgOffset+len(args)))
	case !s.IncludeArchived:
		where = append(where, authz.ActiveSpace(s.Space))
	}
	return strings.Join(where, " AND "), args
}

// HiddenByField returns, per custom field key, the ids of the item types
// on which the field is hidden from the caller, for queries that filter,
// sort or aggregate on field values.
func (c *Caller) HiddenByField(ctx context.Context, db identity.DB) (map[string][]string, error) {
	hidden, err := c.Hidden(ctx, db)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for typeID, keys := range hidden {
		for k := range keys {
			out[k] = append(out[k], typeID)
		}
	}
	return out, nil
}
