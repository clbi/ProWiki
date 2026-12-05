package items

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/clbi/prowiki/internal/identity"
)

// applyFields validates changes to custom field values against the type's
// definitions and merges them into current. A JSON null removes a value.
// Unknown keys are rejected so typos do not silently vanish.
func applyFields(ctx context.Context, db identity.DB, defs []FieldDef, current map[string]any, changes map[string]json.RawMessage) (map[string]any, error) {
	out := map[string]any{}
	for k, v := range current {
		out[k] = v
	}
	byKey := map[string]FieldDef{}
	for _, d := range defs {
		byKey[d.Key] = d
	}
	for k, raw := range changes {
		d, ok := byKey[k]
		if !ok {
			return nil, fmt.Errorf("%w: unknown field %q", identity.ErrInvalid, k)
		}
		if len(raw) == 0 || string(raw) == "null" {
			delete(out, k)
			continue
		}
		v, err := parseFieldValue(ctx, db, d, raw)
		if err != nil {
			return nil, err
		}
		if v == nil {
			delete(out, k)
		} else {
			out[k] = v
		}
	}
	return out, nil
}

// missingRequired returns the names of required fields without a value.
func missingRequired(defs []FieldDef, values map[string]any) []string {
	var missing []string
	for _, d := range defs {
		if d.Required && values[d.Key] == nil {
			missing = append(missing, d.Name)
		}
	}
	return missing
}

// clearedRequired returns the names of required fields that had a value
// before and have none after.
func clearedRequired(defs []FieldDef, before, after map[string]any) []string {
	var cleared []string
	for _, d := range defs {
		if d.Required && before[d.Key] != nil && after[d.Key] == nil {
			cleared = append(cleared, d.Name)
		}
	}
	return cleared
}

func parseFieldValue(ctx context.Context, db identity.DB, d FieldDef, raw json.RawMessage) (any, error) {
	bad := func(want string) error {
		return fmt.Errorf("%w: field %q needs %s", identity.ErrInvalid, d.Name, want)
	}
	switch d.Type {
	case "text":
		var s string
		if json.Unmarshal(raw, &s) != nil || len(s) > 10000 {
			return nil, bad("text up to 10000 characters")
		}
		if s = strings.TrimSpace(s); s == "" {
			return nil, nil
		}
		return s, nil
	case "number":
		var n float64
		if json.Unmarshal(raw, &n) != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, bad("a number")
		}
		return n, nil
	case "rating":
		var n int
		if json.Unmarshal(raw, &n) != nil || n < 1 || n > 5 {
			return nil, bad("a rating from 1 to 5")
		}
		return n, nil
	case "select":
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return nil, bad("one of its options")
		}
		if s == "" {
			return nil, nil
		}
		if !contains(d.Options, s) {
			return nil, bad("one of: " + strings.Join(d.Options, ", "))
		}
		return s, nil
	case "multi_select":
		var list []string
		if json.Unmarshal(raw, &list) != nil {
			return nil, bad("a list of options")
		}
		out := []string{}
		for _, s := range list {
			if !contains(d.Options, s) {
				return nil, bad("options from: " + strings.Join(d.Options, ", "))
			}
			if !contains(out, s) {
				out = append(out, s)
			}
		}
		if len(out) == 0 {
			return nil, nil
		}
		return out, nil
	case "date":
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return nil, bad("a date (YYYY-MM-DD)")
		}
		if s == "" {
			return nil, nil
		}
		if _, err := time.Parse(time.DateOnly, s); err != nil {
			return nil, bad("a date (YYYY-MM-DD)")
		}
		return s, nil
	case "url":
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return nil, bad("a URL")
		}
		if s = strings.TrimSpace(s); s == "" {
			return nil, nil
		}
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(s) > 2000 {
			return nil, bad("an http or https URL")
		}
		return s, nil
	case "yes_no":
		var b bool
		if json.Unmarshal(raw, &b) != nil {
			return nil, bad("true or false")
		}
		return b, nil
	case "user":
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return nil, bad("a user id")
		}
		if s == "" {
			return nil, nil
		}
		if err := checkUser(ctx, db, s); err != nil {
			return nil, err
		}
		return s, nil
	}
	return nil, bad("a supported type")
}

func checkUser(ctx context.Context, db identity.DB, id string) error {
	var ok bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id::text = $1)`, id).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: user not found", identity.ErrInvalid)
	}
	return nil
}

// FieldUsers returns the users that the item's user-type fields refer to, by id.
func FieldUsers(ctx context.Context, db identity.DB, t ItemType, it Item) (map[string]*UserRef, error) {
	out := map[string]*UserRef{}
	for _, d := range t.Fields {
		id, ok := it.Fields[d.Key].(string)
		if d.Type != "user" || !ok || out[id] != nil {
			continue
		}
		u, err := userRef(ctx, db, id)
		if err != nil {
			continue // the user was deleted; show the raw value
		}
		out[id] = u
	}
	return out, nil
}
