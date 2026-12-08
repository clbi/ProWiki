package scim

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

type user struct {
	ID          string
	Email       string
	DisplayName string
	Active      bool
	ExternalID  string
	Created     time.Time
	Modified    time.Time
}

const userCols = `id, email, display_name, status = 'active', COALESCE(scim_external_id, ''), created_at, updated_at`

func scanUser(row pgx.Row) (user, error) {
	var u user
	err := row.Scan(&u.ID, &u.Email, &u.DisplayName, &u.Active, &u.ExternalID, &u.Created, &u.Modified)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, errNotFound
	}
	return u, err
}

func (h *Handler) userResource(u user) map[string]any {
	res := map[string]any{
		"schemas":     []string{SchemaUser},
		"id":          u.ID,
		"userName":    u.Email,
		"displayName": u.DisplayName,
		"name":        map[string]any{"formatted": u.DisplayName},
		"emails":      []map[string]any{{"value": u.Email, "type": "work", "primary": true}},
		"active":      u.Active,
		"meta":        meta("User", u.Created, u.Modified, h.location("Users", u.ID)),
	}
	if u.ExternalID != "" {
		res["externalId"] = u.ExternalID
	}
	return res
}

type nameInput struct {
	Formatted  string `json:"formatted"`
	GivenName  string `json:"givenName"`
	FamilyName string `json:"familyName"`
}

func (n nameInput) display() string {
	if s := strings.TrimSpace(n.Formatted); s != "" {
		return s
	}
	return strings.TrimSpace(strings.TrimSpace(n.GivenName) + " " + strings.TrimSpace(n.FamilyName))
}

type emailInput struct {
	Value   string `json:"value"`
	Type    string `json:"type"`
	Primary any    `json:"primary"`
}

func primaryEmail(list []emailInput) string {
	for _, e := range list {
		if p, _ := boolValue(e.Primary); p && strings.Contains(e.Value, "@") {
			return strings.TrimSpace(e.Value)
		}
	}
	for _, e := range list {
		if strings.Contains(e.Value, "@") {
			return strings.TrimSpace(e.Value)
		}
	}
	return ""
}

type userInput struct {
	ExternalID  string       `json:"externalId"`
	UserName    string       `json:"userName"`
	DisplayName string       `json:"displayName"`
	Name        nameInput    `json:"name"`
	Emails      []emailInput `json:"emails"`
	Active      any          `json:"active"`
}

// toUser turns a full user resource into the stored fields.
func (in userInput) toUser() (user, error) {
	u := user{ExternalID: strings.TrimSpace(in.ExternalID), Active: true}
	u.Email = primaryEmail(in.Emails)
	if u.Email == "" && strings.Contains(in.UserName, "@") {
		u.Email = strings.TrimSpace(in.UserName)
	}
	if u.Email == "" {
		return u, errf(http.StatusBadRequest, "invalidValue", "userName or emails must hold an email address")
	}
	u.DisplayName = strings.TrimSpace(in.DisplayName)
	if u.DisplayName == "" {
		u.DisplayName = in.Name.display()
	}
	if u.DisplayName == "" {
		u.DisplayName = u.Email
	}
	if in.Active != nil {
		if a, ok := boolValue(in.Active); ok {
			u.Active = a
		}
	}
	return u, nil
}

func (h *Handler) users(w http.ResponseWriter, r *http.Request, id string) {
	var res any
	status := http.StatusOK
	var err error
	switch {
	case id == "" && r.Method == http.MethodGet:
		res, err = h.listUsers(r)
	case id == "" && r.Method == http.MethodPost:
		var u user
		u, err = h.createUser(r)
		if err == nil {
			status, res = http.StatusCreated, h.userResource(u)
			w.Header().Set("Location", h.location("Users", u.ID))
		}
	case id != "" && r.Method == http.MethodGet:
		var u user
		u, err = scanUser(h.Pool.QueryRow(r.Context(), `SELECT `+userCols+` FROM users WHERE id::text = $1`, id))
		res = h.userResource(u)
	case id != "" && (r.Method == http.MethodPut || r.Method == http.MethodPatch):
		var u user
		u, err = h.updateUser(r, id)
		res = h.userResource(u)
	case id != "" && r.Method == http.MethodDelete:
		err = h.deleteUser(r.Context(), id)
		if err == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	default:
		err = errf(http.StatusMethodNotAllowed, "", "method not allowed")
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, status, res)
}

func (h *Handler) listUsers(r *http.Request) (any, error) {
	attr, value, err := parseFilter(r.URL.Query().Get("filter"))
	if err != nil {
		return nil, err
	}
	where, args := "TRUE", []any{}
	switch {
	case attr == "":
	case attr == "username" || strings.HasPrefix(attr, "emails"):
		where, args = "lower(email) = lower($1)", []any{value}
	case attr == "externalid":
		where, args = "scim_external_id = $1", []any{value}
	case attr == "id":
		where, args = "id::text = $1", []any{value}
	default:
		return nil, errf(http.StatusBadRequest, "invalidFilter", "filtering on %s is not supported", attr)
	}
	start, count := paging(r)
	var total int
	if err := h.Pool.QueryRow(r.Context(), `SELECT count(*) FROM users WHERE `+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	rows, err := h.Pool.Query(r.Context(), `SELECT `+userCols+` FROM users WHERE `+where+
		` ORDER BY created_at, id OFFSET `+itoa(start-1)+` LIMIT `+itoa(count), args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (user, error) { return scanUser(row) })
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(list))
	for _, u := range list {
		out = append(out, h.userResource(u))
	}
	return listResponse(out, total, start), nil
}

func (h *Handler) createUser(r *http.Request) (user, error) {
	var in userInput
	if err := decode(r, &in); err != nil {
		return user{}, err
	}
	u, err := in.toUser()
	if err != nil {
		return u, err
	}
	role := h.DefaultRole
	if h.Role != nil {
		role = h.Role()
	}
	if !identity.ValidRole(role) {
		role = identity.RoleMember
	}
	ctx := r.Context()
	err = h.tx(ctx, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE lower(email) = lower($1))`, u.Email).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return errf(http.StatusConflict, "uniqueness", "a user with this email exists; find it with a userName filter")
		}
		status := "active"
		if !u.Active {
			status = "disabled"
		}
		u, err = scanUser(tx.QueryRow(ctx, `INSERT INTO users (email, display_name, global_role, status, scim_external_id)
			VALUES ($1, $2, $3, $4, NULLIF($5, '')) RETURNING `+userCols, u.Email, u.DisplayName, role, status, u.ExternalID))
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "user.create", ObjectType: "user", ObjectID: u.ID, After: u,
			Metadata: map[string]any{"provisioning": tokenName(ctx)}})
	})
	return u, err
}

func tokenName(ctx context.Context) string {
	s, _ := ctx.Value(tokenKey{}).(string)
	return s
}

// patchUser applies PATCH operations to u. Attributes ProWiki does not keep,
// such as title or the enterprise extension, are ignored.
func patchUser(u user, req patchRequest) (user, error) {
	var given, family string
	var nameParts, displaySet bool
	apply := func(path string, raw json.RawMessage) error {
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return errf(http.StatusBadRequest, "invalidValue", "bad value for %s", path)
		}
		switch p := strings.ToLower(strings.ReplaceAll(path, " ", "")); {
		case p == "active":
			if a, ok := boolValue(v); ok {
				u.Active = a
			} else {
				return errf(http.StatusBadRequest, "invalidValue", "active must be a boolean")
			}
		case p == "username":
			if s, ok := stringValue(v); ok && strings.Contains(s, "@") {
				u.Email = s
			}
		case p == "displayname", p == "name.formatted":
			if s, ok := stringValue(v); ok && s != "" {
				u.DisplayName, displaySet = s, true
			}
		case p == "name.givenname":
			given, _ = stringValue(v)
			nameParts = true
		case p == "name.familyname":
			family, _ = stringValue(v)
			nameParts = true
		case p == "name":
			var n nameInput
			_ = json.Unmarshal(raw, &n)
			if d := n.display(); d != "" {
				u.DisplayName, displaySet = d, true
			}
		case p == "externalid":
			u.ExternalID, _ = stringValue(v)
		case strings.HasPrefix(p, "emails"):
			if s, ok := stringValue(v); ok && strings.Contains(s, "@") {
				u.Email = s
			} else {
				var list []emailInput
				if json.Unmarshal(raw, &list) == nil {
					if e := primaryEmail(list); e != "" {
						u.Email = e
					}
				}
			}
		}
		return nil
	}
	for _, op := range req.Operations {
		switch strings.ToLower(op.Op) {
		case "add", "replace":
			if op.Path == "" {
				var obj map[string]json.RawMessage
				if err := json.Unmarshal(op.Value, &obj); err != nil {
					return u, errf(http.StatusBadRequest, "invalidValue", "a patch without a path needs an object value")
				}
				for k, v := range obj {
					if err := apply(k, v); err != nil {
						return u, err
					}
				}
				continue
			}
			if err := apply(op.Path, op.Value); err != nil {
				return u, err
			}
		case "remove":
			if strings.EqualFold(op.Path, "externalId") {
				u.ExternalID = ""
			}
		default:
			return u, errf(http.StatusBadRequest, "invalidSyntax", "unknown patch op %q", op.Op)
		}
	}
	if nameParts && !displaySet {
		if d := strings.TrimSpace(given + " " + family); d != "" {
			u.DisplayName = d
		}
	}
	return u, nil
}

func (h *Handler) updateUser(r *http.Request, id string) (user, error) {
	ctx := r.Context()
	var next user
	if r.Method == http.MethodPut {
		var in userInput
		if err := decode(r, &in); err != nil {
			return user{}, err
		}
		var err error
		if next, err = in.toUser(); err != nil {
			return next, err
		}
	}
	var patch patchRequest
	if r.Method == http.MethodPatch {
		if err := decode(r, &patch); err != nil {
			return user{}, err
		}
	}
	var u user
	err := h.tx(ctx, func(tx pgx.Tx) error {
		before, err := scanUser(tx.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id::text = $1 FOR UPDATE`, id))
		if err != nil {
			return err
		}
		if r.Method == http.MethodPatch {
			if next, err = patchUser(before, patch); err != nil {
				return err
			}
		}
		if err := guardSuperadmin(ctx, tx, before, next); err != nil {
			return err
		}
		status := "active"
		if !next.Active {
			status = "disabled"
		}
		u, err = scanUser(tx.QueryRow(ctx, `UPDATE users SET email = $2, display_name = $3, status = $4, scim_external_id = NULLIF($5, ''),
			updated_at = now() WHERE id = $1 RETURNING `+userCols, before.ID, next.Email, next.DisplayName, status, next.ExternalID))
		if err != nil {
			return err
		}
		if (before.Active && !u.Active) || !strings.EqualFold(before.Email, u.Email) {
			// Losing access, or a new address, ends what the old one
			// could do: sessions, and invite or reset links sent to it.
			if err := endAccess(ctx, tx, u.ID); err != nil {
				return err
			}
		}
		if before.Email == u.Email && before.DisplayName == u.DisplayName && before.Active == u.Active && before.ExternalID == u.ExternalID {
			return nil
		}
		// Deprovisioning usually arrives as active:false, not DELETE; name it
		// so the security log records who lost access.
		action := "user.update"
		if a := identity.StatusAction(before.Active, u.Active); a != "" {
			action = a
		}
		return audit.Record(ctx, tx, audit.Entry{Action: action, ObjectType: "user", ObjectID: u.ID, Before: before, After: u,
			Metadata: map[string]any{"provisioning": tokenName(ctx)}})
	})
	return u, err
}

// deleteUser disables the user and drops its SCIM group memberships.
func (h *Handler) deleteUser(ctx context.Context, id string) error {
	return h.tx(ctx, func(tx pgx.Tx) error {
		before, err := scanUser(tx.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id::text = $1 FOR UPDATE`, id))
		if err != nil {
			return err
		}
		next := before
		next.Active = false
		if err := guardSuperadmin(ctx, tx, before, next); err != nil {
			return err
		}
		for _, q := range []string{
			`UPDATE users SET status = 'disabled', scim_external_id = NULL, updated_at = now() WHERE id = $1`,
			`DELETE FROM group_members WHERE user_id = $1 AND source = 'scim'`,
		} {
			if _, err := tx.Exec(ctx, q, before.ID); err != nil {
				return err
			}
		}
		if err := endAccess(ctx, tx, before.ID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "user.disable", ObjectType: "user", ObjectID: before.ID, Before: before,
			Metadata: map[string]any{"provisioning": tokenName(ctx), "reason": "scim_delete"}})
	})
}

// guardSuperadmin refuses SCIM changes that would take a superadmin's
// account away from them: a new email address (which a password reset
// would then go to) or deactivation. Whoever controls provisioning in the
// identity provider is not necessarily a ProWiki superadmin, so these
// changes are made by a superadmin in ProWiki instead. Names and external
// ids still sync.
func guardSuperadmin(ctx context.Context, tx pgx.Tx, before, next user) error {
	if strings.EqualFold(before.Email, next.Email) && (next.Active || !before.Active) {
		return nil
	}
	var role string
	if err := tx.QueryRow(ctx, `SELECT global_role FROM users WHERE id = $1`, before.ID).Scan(&role); err != nil {
		return err
	}
	if role != identity.RoleSuperadmin {
		return nil
	}
	return errf(http.StatusForbidden, "mutability",
		"the email address and active state of a superadmin can only be changed in ProWiki by another superadmin")
}

// endAccess signs the user out everywhere and expires their unused invite
// and reset links.
func endAccess(ctx context.Context, tx pgx.Tx, userID string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE password_tokens SET expires_at = now() WHERE user_id = $1 AND used_at IS NULL AND expires_at > now()`, userID)
	return err
}
