package items

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/notify"
	"github.com/clbi/prowiki/internal/outbound"
	"github.com/clbi/prowiki/internal/pages"
)

// Priorities from lowest to highest.
var Priorities = []string{"lowest", "low", "medium", "high", "highest"}

// UserRef is a user shown on an item.
type UserRef struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
}

// Item is a unit of work or record that moves through a workflow.
type Item struct {
	ID             string          `json:"id"`
	SpaceID        string          `json:"spaceId"`
	SpaceKey       string          `json:"spaceKey"`
	Number         int64           `json:"number"`
	Key            string          `json:"key"`
	TypeID         string          `json:"typeId"`
	TypeKey        string          `json:"typeKey"`
	TypeName       string          `json:"typeName"`
	TypeColor      string          `json:"typeColor"`
	TypeLevel      int             `json:"typeLevel"`
	StatusID       string          `json:"statusId"`
	StatusName     string          `json:"statusName"`
	StatusCategory string          `json:"statusCategory"`
	ParentID       *string         `json:"parentId"`
	ParentKey      *string         `json:"parentKey"`
	ParentTitle    *string         `json:"parentTitle"`
	Title          string          `json:"title"`
	Description    json.RawMessage `json:"description,omitempty"`
	Assignee       *UserRef        `json:"assignee"`
	Reporter       *UserRef        `json:"reporter"`
	Priority       string          `json:"priority"`
	Labels         []string        `json:"labels"`
	StartDate      *string         `json:"startDate"`
	DueDate        *string         `json:"dueDate"`
	Estimate       *float64        `json:"estimate"`
	Fields         map[string]any  `json:"fields"`
	Score          *float64        `json:"score"`
	PromotedToKey  *string         `json:"promotedToKey"`
	Rank           float64         `json:"rank"`
	Version        int             `json:"version"`
	CreatedAt      time.Time       `json:"createdAt"`
	UpdatedAt      time.Time       `json:"updatedAt"`
	ResolvedAt     *time.Time      `json:"resolvedAt"`
}

// SelectSQL selects items with the joins the query language refers to:
// i items, s spaces, t item_types, st statuses, a assignee, r reporter.
// withDescription includes the rich text description (large).
func SelectSQL(withDescription bool) string {
	desc := "NULL::jsonb"
	if withDescription {
		desc = "i.description"
	}
	return `SELECT i.id, i.space_id, s.key, i.number, i.type_id, t.key, t.name, t.color, t.level,
		i.status_id, st.name, st.category, p.id, ps.key || '-' || p.number, p.title, i.title, ` + desc + `,
		a.id, a.display_name, a.email, r.id, r.display_name, r.email,
		i.priority, i.labels, to_char(i.start_date, 'YYYY-MM-DD'), to_char(i.due_date, 'YYYY-MM-DD'), i.estimate::float8,
		i.fields, i.score, prs.key || '-' || pr.number, i.rank, i.version, i.created_at, i.updated_at, i.resolved_at
	FROM items i
	JOIN spaces s ON s.id = i.space_id
	JOIN item_types t ON t.id = i.type_id
	JOIN statuses st ON st.id = i.status_id
	LEFT JOIN items p ON p.id = i.parent_id AND p.deleted_at IS NULL
	LEFT JOIN spaces ps ON ps.id = p.space_id
	LEFT JOIN users a ON a.id = i.assignee_id
	LEFT JOIN users r ON r.id = i.reporter_id
	LEFT JOIN items pr ON pr.id = i.promoted_to AND pr.deleted_at IS NULL
	LEFT JOIN spaces prs ON prs.id = pr.space_id`
}

// ScanItem reads a row selected with SelectSQL.
func ScanItem(row pgx.Row) (Item, error) {
	var it Item
	var aID, aName, aEmail, rID, rName, rEmail *string
	err := row.Scan(&it.ID, &it.SpaceID, &it.SpaceKey, &it.Number, &it.TypeID, &it.TypeKey, &it.TypeName, &it.TypeColor, &it.TypeLevel,
		&it.StatusID, &it.StatusName, &it.StatusCategory, &it.ParentID, &it.ParentKey, &it.ParentTitle, &it.Title, &it.Description,
		&aID, &aName, &aEmail, &rID, &rName, &rEmail,
		&it.Priority, &it.Labels, &it.StartDate, &it.DueDate, &it.Estimate,
		&it.Fields, &it.Score, &it.PromotedToKey, &it.Rank, &it.Version, &it.CreatedAt, &it.UpdatedAt, &it.ResolvedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return it, identity.ErrNotFound
	}
	if err != nil {
		return it, err
	}
	it.Key = it.SpaceKey + "-" + strconv.FormatInt(it.Number, 10)
	if aID != nil {
		it.Assignee = &UserRef{ID: *aID, DisplayName: *aName, Email: *aEmail}
	}
	if rID != nil {
		it.Reporter = &UserRef{ID: *rID, DisplayName: *rName, Email: *rEmail}
	}
	if it.Labels == nil {
		it.Labels = []string{}
	}
	if it.Fields == nil {
		it.Fields = map[string]any{}
	}
	return it, nil
}

var keyPattern = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]{1,9})-([0-9]{1,18})$`)

// ParseKey splits an item key such as ISMS-12 into space key and number.
func ParseKey(key string) (string, int64, bool) {
	m := keyPattern.FindStringSubmatch(strings.TrimSpace(key))
	if m == nil {
		return "", 0, false
	}
	n, err := strconv.ParseInt(m[2], 10, 64)
	return strings.ToUpper(m[1]), n, err == nil
}

// GetByKey returns an item by key such as ISMS-12, with its description.
func GetByKey(ctx context.Context, db identity.DB, key string) (Item, error) {
	space, n, ok := ParseKey(key)
	if !ok {
		return Item{}, identity.ErrNotFound
	}
	return ScanItem(db.QueryRow(ctx, SelectSQL(true)+` WHERE s.key = $1 AND i.number = $2 AND i.deleted_at IS NULL`, space, n))
}

// Get returns an item by id, with its description.
func Get(ctx context.Context, db identity.DB, id string) (Item, error) {
	return ScanItem(db.QueryRow(ctx, SelectSQL(true)+` WHERE i.id::text = $1 AND i.deleted_at IS NULL`, id))
}

// Change is one field change in an item's history.
type Change struct {
	Field string `json:"field"`
	From  any    `json:"from"`
	To    any    `json:"to"`
}

func addHistory(ctx context.Context, db identity.DB, itemID string, changes []Change) error {
	if len(changes) == 0 {
		return nil
	}
	var actor *string
	if a, ok := audit.ActorFrom(ctx); ok {
		actor = a.ID
	}
	_, err := db.Exec(ctx, `INSERT INTO item_history (item_id, actor_id, changes) VALUES ($1, $2, $3)`, itemID, actor, changes)
	return err
}

// New holds the fields for Create.
type New struct {
	Type        string                     `json:"type"`
	Title       string                     `json:"title"`
	Description json.RawMessage            `json:"description"`
	Status      string                     `json:"status"`
	AssigneeID  *string                    `json:"assigneeId"`
	Priority    string                     `json:"priority"`
	Labels      []string                   `json:"labels"`
	StartDate   *string                    `json:"startDate"`
	DueDate     *string                    `json:"dueDate"`
	Estimate    *float64                   `json:"estimate"`
	Parent      *string                    `json:"parent"`
	Fields      map[string]json.RawMessage `json:"fields"`
}

// Create adds an item to a space. It starts in the first status of its
// type's workflow unless Status names another status of that workflow.
func Create(ctx context.Context, db identity.DB, spaceID, reporterID string, n New) (Item, error) {
	typ, err := GetType(ctx, db, spaceID, n.Type)
	if err != nil {
		if errors.Is(err, identity.ErrNotFound) {
			return Item{}, fmt.Errorf("%w: unknown item type %q", identity.ErrInvalid, n.Type)
		}
		return Item{}, err
	}
	wf, err := GetWorkflow(ctx, db, typ.WorkflowID)
	if err != nil {
		return Item{}, err
	}
	status := wf.Statuses[0]
	if n.Status != "" {
		found := false
		for _, s := range wf.Statuses {
			if s.ID == n.Status || strings.EqualFold(s.Name, n.Status) {
				status, found = s, true
			}
		}
		if !found {
			return Item{}, fmt.Errorf("%w: status %q is not in the %s workflow", identity.ErrInvalid, n.Status, wf.Name)
		}
	}
	title, err := validTitle(n.Title)
	if err != nil {
		return Item{}, err
	}
	desc, descText, err := parseDescription(n.Description)
	if err != nil {
		return Item{}, err
	}
	if n.Priority == "" {
		n.Priority = "medium"
	}
	if !slices.Contains(Priorities, n.Priority) {
		return Item{}, fmt.Errorf("%w: priority must be one of %s", identity.ErrInvalid, strings.Join(Priorities, ", "))
	}
	labels, err := cleanLabels(n.Labels)
	if err != nil {
		return Item{}, err
	}
	for _, d := range []*string{n.StartDate, n.DueDate} {
		if err := checkDate(d); err != nil {
			return Item{}, err
		}
	}
	if n.DueDate == nil && typ.DueInDays > 0 {
		d := time.Now().AddDate(0, 0, typ.DueInDays).Format(time.DateOnly)
		n.DueDate = &d
	}
	if n.AssigneeID != nil {
		if err := checkUser(ctx, db, *n.AssigneeID); err != nil {
			return Item{}, err
		}
	}
	fields, err := applyFields(ctx, db, typ.Fields, nil, n.Fields)
	if err != nil {
		return Item{}, err
	}
	// Required fields may be filled in after the item is created, so a
	// quick create with just a type and a title works. They are enforced
	// when the item reaches a done status, here and in Move.
	if status.Category == CategoryDone {
		if missing := missingRequired(typ.Fields, fields); len(missing) > 0 {
			return Item{}, fmt.Errorf("%w: fill in %s before moving to %s", identity.ErrInvalid, strings.Join(missing, ", "), status.Name)
		}
	}
	var parentID *string
	if n.Parent != nil && *n.Parent != "" {
		id, err := checkParent(ctx, db, spaceID, typ.Level, "", *n.Parent)
		if err != nil {
			return Item{}, err
		}
		parentID = &id
	}

	var number int64
	if err := db.QueryRow(ctx, `UPDATE spaces SET item_seq = item_seq + 1 WHERE id = $1 RETURNING item_seq`, spaceID).Scan(&number); err != nil {
		return Item{}, err
	}
	var id string
	err = db.QueryRow(ctx, `
		INSERT INTO items (space_id, number, type_id, status_id, parent_id, title, description, description_text,
			assignee_id, reporter_id, priority, labels, start_date, due_date, estimate, fields, rank, resolved_at, score)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULLIF($10, '')::uuid, $11, $12, $13, $14, $15, $16,
			(SELECT coalesce(max(rank), 0) + 1024 FROM items WHERE space_id = $1 AND status_id = $4 AND deleted_at IS NULL),
			CASE WHEN $17 THEN now() END, $18)
		RETURNING id`, spaceID, number, typ.ID, status.ID, parentID, title, desc, descText,
		n.AssigneeID, reporterID, n.Priority, labels, n.StartDate, n.DueDate, n.Estimate, fields,
		status.Category == CategoryDone, typ.Scoring.Score(fields)).Scan(&id)
	if err != nil {
		return Item{}, fmt.Errorf("create item: %w", err)
	}
	it, err := Get(ctx, db, id)
	if err != nil {
		return Item{}, err
	}
	if err := addHistory(ctx, db, id, []Change{{Field: "created", To: it.Key}}); err != nil {
		return Item{}, err
	}
	if err := createFollowUps(ctx, db, typ, it, nil, reporterID); err != nil {
		return Item{}, err
	}
	if err := onCreated(ctx, db, typ, it); err != nil {
		return Item{}, err
	}
	if err := runChangeHooks(ctx, db, it, ChangeCreated, nil); err != nil {
		return Item{}, err
	}
	if err := emit(ctx, db, it, TriggerCreated, nil); err != nil {
		return Item{}, err
	}
	if err := outbound.Emit(ctx, db, spaceID, "item.created", map[string]any{"item": it}); err != nil {
		return Item{}, err
	}
	return it, audit.Record(ctx, db, audit.Entry{Action: "item.create", ObjectType: "item", ObjectID: id, SpaceID: &spaceID,
		After: map[string]any{"key": it.Key, "type": typ.Key, "title": it.Title, "status": status.Name}})
}

// ErrVersionConflict is returned when an item changed since the caller read it.
var ErrVersionConflict = fmt.Errorf("%w: the item was changed by someone else; reload to see the latest version", identity.ErrConflict)

// Patch is a partial update: only keys present are changed and a JSON null
// clears a value. Known keys: title, description, assigneeId, priority,
// labels, startDate, dueDate, estimate, parent, fields and baseVersion.
type Patch map[string]json.RawMessage

// Update applies a patch and records the changes in the item's history.
func Update(ctx context.Context, db identity.DB, id string, patch Patch) (Item, error) {
	before, err := Get(ctx, db, id)
	if err != nil {
		return Item{}, err
	}
	if raw, ok := patch["baseVersion"]; ok {
		var v int
		if json.Unmarshal(raw, &v) != nil {
			return Item{}, fmt.Errorf("%w: baseVersion must be a number", identity.ErrInvalid)
		}
		if v != before.Version {
			return Item{}, ErrVersionConflict
		}
	}
	typ, err := GetType(ctx, db, before.SpaceID, before.TypeID)
	if err != nil {
		return Item{}, err
	}

	sets := []string{}
	args := []any{id}
	set := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, fmt.Sprintf("%s = $%d", col, len(args)))
	}
	var changes []Change
	isNull := func(raw json.RawMessage) bool { return string(raw) == "null" }
	str := func(field string, raw json.RawMessage) (*string, error) {
		if isNull(raw) {
			return nil, nil
		}
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("%w: %s must be a string", identity.ErrInvalid, field)
		}
		return &s, nil
	}

	for k, raw := range patch {
		switch k {
		case "baseVersion":
		case "title":
			s, err := str(k, raw)
			if err != nil {
				return Item{}, err
			}
			t, err := validTitle(deref(s))
			if err != nil {
				return Item{}, err
			}
			if t != before.Title {
				set("title", t)
				changes = append(changes, Change{"title", before.Title, t})
			}
		case "description":
			desc, text, err := parseDescription(raw)
			if err != nil {
				return Item{}, err
			}
			set("description", desc)
			set("description_text", text)
			changes = append(changes, Change{Field: "description"})
		case "assigneeId":
			s, err := str(k, raw)
			if err != nil {
				return Item{}, err
			}
			var to *UserRef
			if s != nil && *s != "" {
				if to, err = userRef(ctx, db, *s); err != nil {
					return Item{}, err
				}
			} else {
				s = nil
			}
			if refID(to) != refID(before.Assignee) {
				set("assignee_id", s)
				changes = append(changes, Change{"assignee", refName(before.Assignee), refName(to)})
			}
		case "priority":
			s, err := str(k, raw)
			if err != nil || s == nil || !slices.Contains(Priorities, *s) {
				return Item{}, fmt.Errorf("%w: priority must be one of %s", identity.ErrInvalid, strings.Join(Priorities, ", "))
			}
			if *s != before.Priority {
				set("priority", *s)
				changes = append(changes, Change{"priority", before.Priority, *s})
			}
		case "labels":
			var list []string
			if !isNull(raw) && json.Unmarshal(raw, &list) != nil {
				return Item{}, fmt.Errorf("%w: labels must be a list of strings", identity.ErrInvalid)
			}
			labels, err := cleanLabels(list)
			if err != nil {
				return Item{}, err
			}
			if !slices.Equal(labels, before.Labels) {
				set("labels", labels)
				changes = append(changes, Change{"labels", before.Labels, labels})
			}
		case "startDate", "dueDate":
			s, err := str(k, raw)
			if err != nil {
				return Item{}, err
			}
			if s != nil && *s == "" {
				s = nil
			}
			if err := checkDate(s); err != nil {
				return Item{}, err
			}
			old, col := before.StartDate, "start_date"
			if k == "dueDate" {
				old, col = before.DueDate, "due_date"
			}
			if deref(s) != deref(old) {
				set(col, s)
				changes = append(changes, Change{k, old, s})
			}
		case "estimate":
			var f *float64
			if !isNull(raw) && json.Unmarshal(raw, &f) != nil {
				return Item{}, fmt.Errorf("%w: estimate must be a number", identity.ErrInvalid)
			}
			if f != nil && (*f < 0 || *f >= 1e8) {
				return Item{}, fmt.Errorf("%w: estimate must be between 0 and 99999999", identity.ErrInvalid)
			}
			if !floatEq(f, before.Estimate) {
				set("estimate", f)
				changes = append(changes, Change{"estimate", before.Estimate, f})
			}
		case "parent":
			s, err := str(k, raw)
			if err != nil {
				return Item{}, err
			}
			var pid *string
			if s != nil && *s != "" {
				p, err := checkParent(ctx, db, before.SpaceID, typ.Level, id, *s)
				if err != nil {
					return Item{}, err
				}
				pid = &p
			}
			if deref(pid) != deref(before.ParentID) {
				set("parent_id", pid)
				var to *string
				if pid != nil {
					to = s
				}
				changes = append(changes, Change{"parent", before.ParentKey, to})
			}
		case "fields":
			var fc map[string]json.RawMessage
			if json.Unmarshal(raw, &fc) != nil {
				return Item{}, fmt.Errorf("%w: fields must be an object", identity.ErrInvalid)
			}
			fields, err := applyFields(ctx, db, typ.Fields, before.Fields, fc)
			if err != nil {
				return Item{}, err
			}
			changed := false
			for fk := range fc {
				if !jsonEq(before.Fields[fk], fields[fk]) {
					changes = append(changes, Change{"fields." + fk, before.Fields[fk], fields[fk]})
					changed = true
				}
			}
			if changed {
				if missing := clearedRequired(typ.Fields, before.Fields, fields); len(missing) > 0 {
					return Item{}, fmt.Errorf("%w: %s is required", identity.ErrInvalid, strings.Join(missing, ", "))
				}
				set("fields", fields)
				if typ.Scoring != nil {
					set("score", typ.Scoring.Score(fields))
				}
			}
		default:
			return Item{}, fmt.Errorf("%w: unknown or read-only property %q", identity.ErrInvalid, k)
		}
	}
	if len(sets) == 0 {
		return before, nil
	}
	if _, err := db.Exec(ctx, `UPDATE items SET `+strings.Join(sets, ", ")+`, version = version + 1, updated_at = now() WHERE id = $1`, args...); err != nil {
		return Item{}, fmt.Errorf("update item: %w", err)
	}
	if err := addHistory(ctx, db, id, changes); err != nil {
		return Item{}, err
	}
	after, err := Get(ctx, db, id)
	if err != nil {
		return Item{}, err
	}
	if err := createFollowUps(ctx, db, typ, after, before.Fields, actorID(ctx)); err != nil {
		return Item{}, err
	}
	if refID(after.Assignee) != refID(before.Assignee) {
		if err := onAssigned(ctx, db, after); err != nil {
			return Item{}, err
		}
	}
	if len(changes) > 0 {
		if err := outbound.Emit(ctx, db, after.SpaceID, "item.updated", map[string]any{"item": after, "changes": changes}); err != nil {
			return Item{}, err
		}
		fields := make([]string, len(changes))
		for i, c := range changes {
			fields[i] = c.Field
		}
		if err := runChangeHooks(ctx, db, after, ChangeUpdated, fields); err != nil {
			return Item{}, err
		}
	}
	return after, audit.Record(ctx, db, audit.Entry{Action: "item.update", ObjectType: "item", ObjectID: id, SpaceID: &before.SpaceID,
		Metadata: map[string]any{"key": after.Key, "changes": changes}})
}

// Move moves an item to another status of its workflow, if a
// transition allows it and its conditions hold. role is the caller's space
// role. The item goes to the end of the new column.
func Move(ctx context.Context, db identity.DB, id, toStatus string, role authz.Role) (Item, error) {
	it, err := Get(ctx, db, id)
	if err != nil {
		return Item{}, err
	}
	if it.StatusID == toStatus || strings.EqualFold(it.StatusName, toStatus) {
		return it, nil
	}
	wf, err := workflowFor(ctx, db, it.TypeID)
	if err != nil {
		return Item{}, err
	}
	var to *Status
	for i, s := range wf.Statuses {
		if s.ID == toStatus || strings.EqualFold(s.Name, toStatus) {
			to = &wf.Statuses[i]
		}
	}
	if to == nil {
		return Item{}, fmt.Errorf("%w: status %q is not in the %s workflow", identity.ErrInvalid, toStatus, wf.Name)
	}
	tr, ok := wf.Allowed(it.StatusName, to.Name)
	if !ok {
		return Item{}, fmt.Errorf("%w: %s cannot move from %s to %s", identity.ErrInvalid, it.Key, it.StatusName, to.Name)
	}
	if tr.RequiredRole != nil {
		need, _ := authz.ParseRole(*tr.RequiredRole)
		if role < need {
			return Item{}, fmt.Errorf("%w: only space %ss can move items to %s", identity.ErrInvalid, *tr.RequiredRole, to.Name)
		}
	}
	missing := missingForTransition(it, tr.RequiredFields)
	if to.Category == CategoryDone {
		typ, err := GetType(ctx, db, it.SpaceID, it.TypeID)
		if err != nil {
			return Item{}, err
		}
		for _, d := range typ.Fields {
			if d.Required && it.Fields[d.Key] == nil && !slices.Contains(tr.RequiredFields, d.Key) {
				missing = append(missing, d.Name)
			}
		}
	}
	if len(missing) > 0 {
		return Item{}, fmt.Errorf("%w: fill in %s before moving to %s", identity.ErrInvalid, strings.Join(missing, ", "), to.Name)
	}
	_, err = db.Exec(ctx, `UPDATE items SET status_id = $2, version = version + 1, updated_at = now(),
		resolved_at = CASE WHEN $3 THEN coalesce(resolved_at, now()) END,
		rank = (SELECT coalesce(max(rank), 0) + 1024 FROM items WHERE space_id = $4 AND status_id = $2 AND deleted_at IS NULL)
		WHERE id = $1`, id, to.ID, to.Category == CategoryDone, it.SpaceID)
	if err != nil {
		return Item{}, err
	}
	if err := addHistory(ctx, db, id, []Change{{"status", it.StatusName, to.Name}}); err != nil {
		return Item{}, err
	}
	after, err := Get(ctx, db, id)
	if err != nil {
		return Item{}, err
	}
	for _, h := range transitionHooks {
		if err := h(ctx, db, after); err != nil {
			return Item{}, err
		}
	}
	if err := runChangeHooks(ctx, db, after, ChangeTransitioned, []string{"status"}); err != nil {
		return Item{}, err
	}
	if err := outbound.Emit(ctx, db, after.SpaceID, "item.transitioned", map[string]any{"item": after, "from": it.StatusName, "to": to.Name}); err != nil {
		return Item{}, err
	}
	if err := emit(ctx, db, after, TriggerTransitioned, map[string]any{"from": it.StatusName, "to": to.Name}); err != nil {
		return Item{}, err
	}
	if err := notifyWatchers(ctx, db, after, notify.KindStatus, "moved it from "+it.StatusName+" to "+to.Name); err != nil {
		return Item{}, err
	}
	return after, audit.Record(ctx, db, audit.Entry{Action: "item.transition", ObjectType: "item", ObjectID: id, SpaceID: &it.SpaceID,
		Before: map[string]any{"status": it.StatusName}, After: map[string]any{"status": to.Name}, Metadata: map[string]any{"key": it.Key}})
}

func missingForTransition(it Item, required []string) []string {
	var missing []string
	for _, f := range required {
		var empty bool
		switch f {
		case "assignee":
			empty = it.Assignee == nil
		case "description":
			empty = len(it.Description) == 0 || string(it.Description) == "null"
		case "startDate", "start":
			empty = it.StartDate == nil
		case "dueDate", "due":
			empty = it.DueDate == nil
		case "estimate":
			empty = it.Estimate == nil
		case "labels":
			empty = len(it.Labels) == 0
		default:
			empty = it.Fields[f] == nil
		}
		if empty {
			missing = append(missing, f)
		}
	}
	return missing
}

func workflowFor(ctx context.Context, db identity.DB, typeID string) (Workflow, error) {
	var wfID string
	if err := db.QueryRow(ctx, `SELECT workflow_id FROM item_types WHERE id = $1`, typeID).Scan(&wfID); err != nil {
		return Workflow{}, err
	}
	return GetWorkflow(ctx, db, wfID)
}

// Rank places an item between two neighbours in its column (either may be
// empty). Ranks are renumbered when there is no room left between them.
func Rank(ctx context.Context, db identity.DB, id, afterID, beforeID string) error {
	it, err := Get(ctx, db, id)
	if err != nil {
		return err
	}
	rankOf := func(nid string) (*float64, error) {
		if nid == "" {
			return nil, nil
		}
		var r float64
		err := db.QueryRow(ctx, `SELECT rank FROM items WHERE id::text = $1 AND space_id = $2 AND deleted_at IS NULL`, nid, it.SpaceID).Scan(&r)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("%w: neighbour item not found", identity.ErrInvalid)
		}
		return &r, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		lo, err := rankOf(afterID)
		if err != nil {
			return err
		}
		hi, err := rankOf(beforeID)
		if err != nil {
			return err
		}
		var r float64
		switch {
		case lo != nil && hi != nil:
			r = (*lo + *hi) / 2
			if r <= *lo || r >= *hi {
				if err := renumber(ctx, db, it.SpaceID, it.StatusID); err != nil {
					return err
				}
				continue
			}
		case lo != nil:
			r = *lo + 1024
		case hi != nil:
			r = *hi - 1024
		default:
			return nil
		}
		_, err = db.Exec(ctx, `UPDATE items SET rank = $2 WHERE id = $1`, id, r)
		return err
	}
	return fmt.Errorf("%w: neighbours are not in order", identity.ErrInvalid)
}

func renumber(ctx context.Context, db identity.DB, spaceID, statusID string) error {
	_, err := db.Exec(ctx, `UPDATE items i SET rank = o.n * 1024 FROM (
			SELECT id, row_number() OVER (ORDER BY rank, number) AS n FROM items
			WHERE space_id = $1 AND status_id = $2 AND deleted_at IS NULL) o
		WHERE i.id = o.id`, spaceID, statusID)
	return err
}

// Delete soft-deletes an item. Its children lose their parent.
func Delete(ctx context.Context, db identity.DB, id string) error {
	it, err := Get(ctx, db, id)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE items SET deleted_at = now() WHERE id = $1`, id); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE items SET parent_id = NULL WHERE parent_id = $1`, id); err != nil {
		return err
	}
	if err := outbound.Emit(ctx, db, it.SpaceID, "item.deleted", map[string]any{"item": map[string]any{"id": it.ID, "key": it.Key, "title": it.Title}}); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "item.delete", ObjectType: "item", ObjectID: id, SpaceID: &it.SpaceID,
		Before: map[string]any{"key": it.Key, "title": it.Title}})
}

// Children returns the direct children of an item.
// Children returns the item's children that pass filter (an SQL condition on
// aliases i and s whose arguments start at $2).
func Children(ctx context.Context, db identity.DB, id, filter string, args []any) ([]Item, error) {
	rows, err := db.Query(ctx, SelectSQL(false)+` WHERE i.parent_id = $1 AND i.deleted_at IS NULL AND `+filter+` ORDER BY t.level DESC, i.number`,
		append([]any{id}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Item, error) { return ScanItem(r) })
}

// checkParent resolves a parent key and checks that it is in the same space,
// one level up the hierarchy, and not the item itself or a descendant.
func checkParent(ctx context.Context, db identity.DB, spaceID string, level int, selfID, parentKey string) (string, error) {
	p, err := GetByKey(ctx, db, parentKey)
	if errors.Is(err, identity.ErrNotFound) || (err == nil && p.SpaceID != spaceID) {
		return "", fmt.Errorf("%w: parent %s not found in this space", identity.ErrInvalid, parentKey)
	}
	if err != nil {
		return "", err
	}
	if p.TypeLevel <= level {
		return "", fmt.Errorf("%w: a %s cannot be the parent here; the parent must be higher in the hierarchy", identity.ErrInvalid, strings.ToLower(p.TypeName))
	}
	if selfID != "" {
		var cycle bool
		err := db.QueryRow(ctx, `WITH RECURSIVE chain AS (
				SELECT id, parent_id FROM items WHERE id = $1
				UNION ALL
				SELECT i.id, i.parent_id FROM items i JOIN chain c ON i.id = c.parent_id)
			SELECT EXISTS (SELECT 1 FROM chain WHERE id = $2)`, p.ID, selfID).Scan(&cycle)
		if err != nil {
			return "", err
		}
		if cycle {
			return "", fmt.Errorf("%w: an item cannot be its own ancestor", identity.ErrInvalid)
		}
	}
	return p.ID, nil
}

func validTitle(t string) (string, error) {
	t = strings.TrimSpace(t)
	if t == "" || len(t) > 500 {
		return "", fmt.Errorf("%w: title must be 1 to 500 characters", identity.ErrInvalid)
	}
	return t, nil
}

func parseDescription(raw json.RawMessage) (json.RawMessage, string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, "", nil
	}
	return pages.ParseBody(raw)
}

func cleanLabels(in []string) ([]string, error) {
	out := []string{}
	for _, l := range in {
		l = strings.ToLower(strings.TrimSpace(l))
		if l == "" {
			continue
		}
		if len(l) > 50 || strings.ContainsAny(l, " ,\t\n") {
			return nil, fmt.Errorf("%w: labels are single words up to 50 characters", identity.ErrInvalid)
		}
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	if len(out) > 20 {
		return nil, fmt.Errorf("%w: at most 20 labels", identity.ErrInvalid)
	}
	slices.Sort(out)
	return out, nil
}

func checkDate(s *string) error {
	if s == nil {
		return nil
	}
	if _, err := time.Parse(time.DateOnly, *s); err != nil {
		return fmt.Errorf("%w: dates must be YYYY-MM-DD", identity.ErrInvalid)
	}
	return nil
}

func userRef(ctx context.Context, db identity.DB, id string) (*UserRef, error) {
	var u UserRef
	err := db.QueryRow(ctx, `SELECT id, display_name, email FROM users WHERE id::text = $1`, id).Scan(&u.ID, &u.DisplayName, &u.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: user not found", identity.ErrInvalid)
	}
	return &u, err
}

func refID(u *UserRef) string {
	if u == nil {
		return ""
	}
	return u.ID
}

func refName(u *UserRef) any {
	if u == nil {
		return nil
	}
	return u.DisplayName
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func floatEq(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func jsonEq(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
