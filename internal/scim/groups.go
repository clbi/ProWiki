package scim

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
)

type member struct {
	Value   string `json:"value"`
	Display string `json:"display,omitempty"`
}

type group struct {
	ID         string
	Name       string
	ExternalID string
	Created    time.Time
	Members    []member
}

const groupCols = `id, name, COALESCE(scim_external_id, ''), created_at`

func scanGroup(row pgx.Row) (group, error) {
	var g group
	err := row.Scan(&g.ID, &g.Name, &g.ExternalID, &g.Created)
	if errors.Is(err, pgx.ErrNoRows) {
		return g, errNotFound
	}
	return g, err
}

// loadMembers fills the members set over SCIM.
func loadMembers(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, g *group) error {
	rows, err := db.Query(ctx, `SELECT u.id, u.display_name FROM group_members m JOIN users u ON u.id = m.user_id
		WHERE m.group_id = $1 AND m.source = 'scim' ORDER BY u.display_name`, g.ID)
	if err != nil {
		return err
	}
	g.Members, err = pgx.CollectRows(rows, pgx.RowToStructByPos[member])
	return err
}

func (h *Handler) groupResource(g group, withMembers bool) map[string]any {
	res := map[string]any{
		"schemas":     []string{SchemaGroup},
		"id":          g.ID,
		"displayName": g.Name,
		"meta":        meta("Group", g.Created, g.Created, h.location("Groups", g.ID)),
	}
	if g.ExternalID != "" {
		res["externalId"] = g.ExternalID
	}
	if withMembers {
		ms := make([]map[string]any, 0, len(g.Members))
		for _, m := range g.Members {
			ms = append(ms, map[string]any{"value": m.Value, "display": m.Display, "$ref": h.location("Users", m.Value)})
		}
		res["members"] = ms
	}
	return res
}

func wantMembers(r *http.Request) bool {
	ex := strings.ToLower(r.URL.Query().Get("excludedAttributes"))
	return !strings.Contains(ex, "members")
}

func (h *Handler) groups(w http.ResponseWriter, r *http.Request, id string) {
	var res any
	status := http.StatusOK
	var err error
	switch {
	case id == "" && r.Method == http.MethodGet:
		res, err = h.listGroups(r)
	case id == "" && r.Method == http.MethodPost:
		var g group
		g, err = h.createGroup(r)
		if err == nil {
			status, res = http.StatusCreated, h.groupResource(g, true)
			w.Header().Set("Location", h.location("Groups", g.ID))
		}
	case id != "" && r.Method == http.MethodGet:
		var g group
		g, err = h.getGroup(r.Context(), id)
		res = h.groupResource(g, wantMembers(r))
	case id != "" && r.Method == http.MethodPut:
		var g group
		g, err = h.putGroup(r, id)
		res = h.groupResource(g, true)
	case id != "" && r.Method == http.MethodPatch:
		var g group
		g, err = h.patchGroup(r, id)
		if err == nil {
			// Entra and others accept 204 for PATCH; members can be many.
			w.WriteHeader(http.StatusNoContent)
			return
		}
		res = g
	case id != "" && r.Method == http.MethodDelete:
		err = h.deleteGroup(r.Context(), id)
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

func (h *Handler) getGroup(ctx context.Context, id string) (group, error) {
	g, err := scanGroup(h.Pool.QueryRow(ctx, `SELECT `+groupCols+` FROM groups WHERE id::text = $1`, id))
	if err != nil {
		return g, err
	}
	return g, loadMembers(ctx, h.Pool, &g)
}

func (h *Handler) listGroups(r *http.Request) (any, error) {
	attr, value, err := parseFilter(r.URL.Query().Get("filter"))
	if err != nil {
		return nil, err
	}
	where, args := "TRUE", []any{}
	switch attr {
	case "":
	case "displayname":
		where, args = "lower(name) = lower($1)", []any{value}
	case "externalid":
		where, args = "scim_external_id = $1", []any{value}
	case "id":
		where, args = "id::text = $1", []any{value}
	default:
		return nil, errf(http.StatusBadRequest, "invalidFilter", "filtering on %s is not supported", attr)
	}
	start, count := paging(r)
	var total int
	if err := h.Pool.QueryRow(r.Context(), `SELECT count(*) FROM groups WHERE `+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	rows, err := h.Pool.Query(r.Context(), `SELECT `+groupCols+` FROM groups WHERE `+where+
		` ORDER BY created_at, id OFFSET `+itoa(start-1)+` LIMIT `+itoa(count), args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (group, error) { return scanGroup(row) })
	if err != nil {
		return nil, err
	}
	members := wantMembers(r)
	out := make([]any, 0, len(list))
	for _, g := range list {
		if members {
			if err := loadMembers(r.Context(), h.Pool, &g); err != nil {
				return nil, err
			}
		}
		out = append(out, h.groupResource(g, members))
	}
	return listResponse(out, total, start), nil
}

type groupInput struct {
	DisplayName string   `json:"displayName"`
	ExternalID  string   `json:"externalId"`
	Members     []member `json:"members"`
}

func memberIDs(ms []member) []string {
	ids := make([]string, 0, len(ms))
	for _, m := range ms {
		if v := strings.TrimSpace(m.Value); v != "" {
			ids = append(ids, v)
		}
	}
	return ids
}

func addMembers(ctx context.Context, tx pgx.Tx, groupID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO group_members (group_id, user_id, source)
		SELECT $1, u.id, 'scim' FROM users u WHERE u.id::text = ANY($2) ON CONFLICT DO NOTHING`, groupID, ids)
	return err
}

func removeMembers(ctx context.Context, tx pgx.Tx, groupID string, ids []string) error {
	_, err := tx.Exec(ctx, `DELETE FROM group_members WHERE group_id = $1 AND source = 'scim' AND user_id::text = ANY($2)`, groupID, ids)
	return err
}

func setMembers(ctx context.Context, tx pgx.Tx, groupID string, ids []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM group_members WHERE group_id = $1 AND source = 'scim'`, groupID); err != nil {
		return err
	}
	return addMembers(ctx, tx, groupID, ids)
}

func (h *Handler) createGroup(r *http.Request) (group, error) {
	var in groupInput
	if err := decode(r, &in); err != nil {
		return group{}, err
	}
	name := strings.TrimSpace(in.DisplayName)
	if name == "" || len(name) > 200 {
		return group{}, errf(http.StatusBadRequest, "invalidValue", "displayName must be 1 to 200 characters")
	}
	ctx := r.Context()
	var g group
	err := h.tx(ctx, func(tx pgx.Tx) error {
		existing, err := scanGroup(tx.QueryRow(ctx, `SELECT `+groupCols+` FROM groups WHERE lower(name) = lower($1) FOR UPDATE`, name))
		action := "group.create"
		switch {
		case err == nil && existing.ExternalID != "" && existing.ExternalID != in.ExternalID:
			return errf(http.StatusConflict, "uniqueness", "a provisioned group with this name exists")
		case err == nil:
			// Take over the local group of the same name, keeping its space roles.
			g, err = scanGroup(tx.QueryRow(ctx, `UPDATE groups SET scim_external_id = NULLIF($2, '') WHERE id = $1 RETURNING `+groupCols,
				existing.ID, in.ExternalID))
			action = "group.provision"
		case errors.Is(err, errNotFound):
			g, err = scanGroup(tx.QueryRow(ctx, `INSERT INTO groups (name, scim_external_id) VALUES ($1, NULLIF($2, '')) RETURNING `+groupCols,
				name, in.ExternalID))
		}
		if err != nil {
			return err
		}
		if err := setMembers(ctx, tx, g.ID, memberIDs(in.Members)); err != nil {
			return err
		}
		if err := loadMembers(ctx, tx, &g); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: action, ObjectType: "group", ObjectID: g.ID,
			After: map[string]any{"name": g.Name, "members": len(g.Members)}, Metadata: map[string]any{"provisioning": tokenName(ctx)}})
	})
	return g, err
}

func (h *Handler) putGroup(r *http.Request, id string) (group, error) {
	var in groupInput
	if err := decode(r, &in); err != nil {
		return group{}, err
	}
	name := strings.TrimSpace(in.DisplayName)
	if name == "" || len(name) > 200 {
		return group{}, errf(http.StatusBadRequest, "invalidValue", "displayName must be 1 to 200 characters")
	}
	ctx := r.Context()
	var g group
	err := h.tx(ctx, func(tx pgx.Tx) error {
		var err error
		g, err = scanGroup(tx.QueryRow(ctx, `UPDATE groups SET name = $2, scim_external_id = NULLIF($3, '') WHERE id::text = $1 RETURNING `+groupCols,
			id, name, in.ExternalID))
		if err != nil {
			return err
		}
		if err := setMembers(ctx, tx, g.ID, memberIDs(in.Members)); err != nil {
			return err
		}
		if err := loadMembers(ctx, tx, &g); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "group.update", ObjectType: "group", ObjectID: g.ID,
			After: map[string]any{"name": g.Name, "members": len(g.Members)}, Metadata: map[string]any{"provisioning": tokenName(ctx)}})
	})
	return g, err
}

var memberFilterPath = regexp.MustCompile(`(?i)^members\[\s*value\s+eq\s+"([^"]+)"\s*\]$`)

func (h *Handler) patchGroup(r *http.Request, id string) (group, error) {
	var req patchRequest
	if err := decode(r, &req); err != nil {
		return group{}, err
	}
	ctx := r.Context()
	var g group
	err := h.tx(ctx, func(tx pgx.Tx) error {
		var err error
		g, err = scanGroup(tx.QueryRow(ctx, `SELECT `+groupCols+` FROM groups WHERE id::text = $1 FOR UPDATE`, id))
		if err != nil {
			return err
		}
		name, ext := g.Name, g.ExternalID
		var added, removed int
		for _, op := range req.Operations {
			o, path := strings.ToLower(op.Op), strings.TrimSpace(op.Path)
			var ms []member
			_ = json.Unmarshal(op.Value, &ms)
			switch {
			case strings.EqualFold(path, "members") && o == "add":
				err, added = addMembers(ctx, tx, g.ID, memberIDs(ms)), added+len(ms)
			case strings.EqualFold(path, "members") && o == "replace":
				err, added = setMembers(ctx, tx, g.ID, memberIDs(ms)), added+len(ms)
			case strings.EqualFold(path, "members") && o == "remove":
				if len(ms) == 0 {
					_, err = tx.Exec(ctx, `DELETE FROM group_members WHERE group_id = $1 AND source = 'scim'`, g.ID)
				} else {
					err = removeMembers(ctx, tx, g.ID, memberIDs(ms))
				}
				removed += max(len(ms), 1)
			case memberFilterPath.MatchString(path) && o == "remove":
				err, removed = removeMembers(ctx, tx, g.ID, []string{memberFilterPath.FindStringSubmatch(path)[1]}), removed+1
			case (o == "add" || o == "replace") && path == "":
				var obj struct {
					DisplayName *string  `json:"displayName"`
					ExternalID  *string  `json:"externalId"`
					Members     []member `json:"members"`
				}
				if json.Unmarshal(op.Value, &obj) != nil {
					return errf(http.StatusBadRequest, "invalidValue", "a patch without a path needs an object value")
				}
				if obj.DisplayName != nil {
					name = strings.TrimSpace(*obj.DisplayName)
				}
				if obj.ExternalID != nil {
					ext = strings.TrimSpace(*obj.ExternalID)
				}
				if obj.Members != nil {
					err, added = addMembers(ctx, tx, g.ID, memberIDs(obj.Members)), added+len(obj.Members)
				}
			case (o == "add" || o == "replace") && strings.EqualFold(path, "displayName"):
				var s string
				_ = json.Unmarshal(op.Value, &s)
				name = strings.TrimSpace(s)
			case (o == "add" || o == "replace") && strings.EqualFold(path, "externalId"):
				var s string
				_ = json.Unmarshal(op.Value, &s)
				ext = strings.TrimSpace(s)
			case o == "remove" && strings.EqualFold(path, "externalId"):
				ext = ""
			case o != "add" && o != "replace" && o != "remove":
				return errf(http.StatusBadRequest, "invalidSyntax", "unknown patch op %q", op.Op)
			}
			if err != nil {
				return err
			}
		}
		if name == "" || len(name) > 200 {
			return errf(http.StatusBadRequest, "invalidValue", "displayName must be 1 to 200 characters")
		}
		if name != g.Name || ext != g.ExternalID {
			if g, err = scanGroup(tx.QueryRow(ctx, `UPDATE groups SET name = $2, scim_external_id = NULLIF($3, '') WHERE id = $1 RETURNING `+groupCols,
				g.ID, name, ext)); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "group.update", ObjectType: "group", ObjectID: g.ID,
			After: map[string]any{"name": g.Name, "membersAdded": added, "membersRemoved": removed}, Metadata: map[string]any{"provisioning": tokenName(ctx)}})
	})
	return g, err
}

// deleteGroup removes the SCIM members and hands the group back to ProWiki.
func (h *Handler) deleteGroup(ctx context.Context, id string) error {
	return h.tx(ctx, func(tx pgx.Tx) error {
		g, err := scanGroup(tx.QueryRow(ctx, `SELECT `+groupCols+` FROM groups WHERE id::text = $1 FOR UPDATE`, id))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM group_members WHERE group_id = $1 AND source = 'scim'`, g.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE groups SET scim_external_id = NULL WHERE id = $1`, g.ID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "group.deprovision", ObjectType: "group", ObjectID: g.ID,
			Metadata: map[string]any{"provisioning": tokenName(ctx)}})
	})
}
