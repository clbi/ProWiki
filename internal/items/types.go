package items

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

// Field types for custom fields.
var FieldTypes = []string{"text", "number", "select", "multi_select", "user", "date", "url", "rating", "yes_no"}

// FieldDef defines a custom field on an item type.
type FieldDef struct {
	ID      string   `json:"id"`
	Key     string   `json:"key"`
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Options []string `json:"options"`
	// Required fields may be empty while an item is open, but must be
	// filled in before it moves to a done status, and cannot be cleared.
	Required bool `json:"required"`
	// Group is "" or "screening" (shown as a checklist on the item).
	Group string `json:"group"`
	// CreatesType: answering a yes_no field "yes" creates a linked item of
	// this type, titled from CreatesTitle ({{title}} and {{key}} expand).
	CreatesType  string `json:"createsType"`
	CreatesTitle string `json:"createsTitle"`
	// RestrictedGroups limits who sees and changes the field's value to
	// these groups (and space admins). Empty means everyone.
	RestrictedGroups []string `json:"restrictedGroups"`
	// OnReport fields are asked for in the report form of a reportable type.
	OnReport bool `json:"onReport"`
}

// ItemType is a kind of item in a space, such as story, bug or risk.
type ItemType struct {
	ID          string     `json:"id"`
	Key         string     `json:"key"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Color       string     `json:"color"`
	WorkflowID  string     `json:"workflowId"`
	Level       int        `json:"level"`
	Position    int        `json:"position"`
	Fields      []FieldDef `json:"fields"`
	Scoring     *Scoring   `json:"scoring"`
	// Risk marks the type as a risk: items get risk scoring and appear in
	// the risk register (spec 5.2).
	Risk bool `json:"risk"`
	// Milestone draws the type's items as a point at their due date on the
	// timeline (spec 4.6).
	Milestone bool `json:"milestone"`
	// DueInDays gives new items without a due date one this many days out
	// (0 = none), such as 3 for the 72-hour breach notification deadline.
	DueInDays int `json:"dueInDays"`
	// Reporting lets every signed-in member report items of this type, such
	// as security incidents, without access to the space.
	Reporting bool `json:"reporting"`
	// NotifyGroupID names a group whose members are told about every new
	// item of this type and start watching it. Without one, the space
	// admins are told about new items of reportable types.
	NotifyGroupID *string `json:"notifyGroupId"`
}

// Colors the UI knows how to draw.
var Colors = []string{"slate", "red", "orange", "amber", "green", "teal", "sky", "blue", "violet", "pink"}

var (
	uuidPattern     = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	typeKeyPattern  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,29}$`)
	fieldKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
)

// Field keys that clash with built-in item fields or query words.
var reservedFieldKeys = map[string]bool{
	"key": true, "space": true, "type": true, "status": true, "category": true, "title": true, "text": true,
	"description": true, "assignee": true, "reporter": true, "priority": true, "label": true, "labels": true,
	"start": true, "due": true, "estimate": true, "created": true, "updated": true, "resolved": true,
	"parent": true, "rank": true, "score": true, "and": true, "or": true, "not": true, "in": true, "is": true, "empty": true,
	"order": true, "by": true,
}

func (t *ItemType) validate() error {
	t.Key = strings.ToLower(strings.TrimSpace(t.Key))
	t.Name = strings.TrimSpace(t.Name)
	if !typeKeyPattern.MatchString(t.Key) {
		return fmt.Errorf("%w: type key must be lowercase letters, digits or dashes and start with a letter", identity.ErrInvalid)
	}
	if t.Name == "" || len(t.Name) > 60 {
		return fmt.Errorf("%w: type name must be 1 to 60 characters", identity.ErrInvalid)
	}
	if t.Color == "" {
		t.Color = "slate"
	}
	if !contains(Colors, t.Color) {
		return fmt.Errorf("%w: color must be one of %s", identity.ErrInvalid, strings.Join(Colors, ", "))
	}
	if t.Level < 0 || t.Level > 9 {
		return fmt.Errorf("%w: level must be 0 to 9", identity.ErrInvalid)
	}
	if t.WorkflowID == "" {
		return fmt.Errorf("%w: choose a workflow", identity.ErrInvalid)
	}
	if t.NotifyGroupID != nil && *t.NotifyGroupID == "" {
		t.NotifyGroupID = nil
	}
	if t.NotifyGroupID != nil && !uuidPattern.MatchString(*t.NotifyGroupID) {
		return fmt.Errorf("%w: notify group not found", identity.ErrInvalid)
	}
	if t.DueInDays < 0 || t.DueInDays > 365 {
		return fmt.Errorf("%w: due in days must be 0 to 365", identity.ErrInvalid)
	}
	seen := map[string]bool{}
	for i := range t.Fields {
		f := &t.Fields[i]
		f.Key = strings.ToLower(strings.TrimSpace(f.Key))
		f.Name = strings.TrimSpace(f.Name)
		if !fieldKeyPattern.MatchString(f.Key) || reservedFieldKeys[f.Key] {
			return fmt.Errorf("%w: field key %q must be lowercase letters, digits or underscores and not a built-in field name", identity.ErrInvalid, f.Key)
		}
		if seen[f.Key] {
			return fmt.Errorf("%w: field key %q appears twice", identity.ErrInvalid, f.Key)
		}
		seen[f.Key] = true
		if f.Name == "" || len(f.Name) > 60 {
			return fmt.Errorf("%w: field names must be 1 to 60 characters", identity.ErrInvalid)
		}
		if !contains(FieldTypes, f.Type) {
			return fmt.Errorf("%w: field type must be one of %s", identity.ErrInvalid, strings.Join(FieldTypes, ", "))
		}
		var opts []string
		for _, o := range f.Options {
			if o = strings.TrimSpace(o); o != "" && !contains(opts, o) {
				opts = append(opts, o)
			}
		}
		f.Options = opts
		if f.Options == nil {
			f.Options = []string{}
		}
		if (f.Type == "select" || f.Type == "multi_select") && len(f.Options) == 0 {
			return fmt.Errorf("%w: select field %q needs options", identity.ErrInvalid, f.Name)
		}
		if err := validateFieldExtras(f); err != nil {
			return err
		}
		if f.RestrictedGroups == nil {
			f.RestrictedGroups = []string{}
		}
		for _, g := range f.RestrictedGroups {
			if !uuidPattern.MatchString(g) {
				return fmt.Errorf("%w: field %q restricted to an unknown group", identity.ErrInvalid, f.Name)
			}
		}
	}
	if t.Scoring != nil {
		if err := t.Scoring.validate(t.Fields); err != nil {
			return err
		}
	}
	return nil
}

// ListTypes returns a space's item types with their fields, in display order.
func ListTypes(ctx context.Context, db identity.DB, spaceID string) ([]ItemType, error) {
	rows, err := db.Query(ctx, `SELECT id, key, name, description, color, workflow_id, level, position, scoring, is_risk, is_milestone, due_in_days,
		reporting, notify_group_id::text FROM item_types WHERE space_id = $1 ORDER BY position, lower(name)`, spaceID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ItemType, error) {
		var t ItemType
		err := r.Scan(&t.ID, &t.Key, &t.Name, &t.Description, &t.Color, &t.WorkflowID, &t.Level, &t.Position, &t.Scoring, &t.Risk, &t.Milestone, &t.DueInDays,
			&t.Reporting, &t.NotifyGroupID)
		t.Fields = []FieldDef{}
		return t, err
	})
	if err != nil || len(list) == 0 {
		return list, err
	}
	byID := map[string]*ItemType{}
	ids := make([]string, len(list))
	for i := range list {
		byID[list[i].ID] = &list[i]
		ids[i] = list[i].ID
	}
	rows, err = db.Query(ctx, `SELECT item_type_id, id, key, name, type, options, required, field_group, creates_type, creates_title,
		restricted_groups::text[], on_report FROM field_definitions
		WHERE item_type_id = ANY($1::uuid[]) ORDER BY position, lower(name)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var typeID string
		var f FieldDef
		if err := rows.Scan(&typeID, &f.ID, &f.Key, &f.Name, &f.Type, &f.Options, &f.Required, &f.Group, &f.CreatesType, &f.CreatesTitle, &f.RestrictedGroups, &f.OnReport); err != nil {
			return nil, err
		}
		byID[typeID].Fields = append(byID[typeID].Fields, f)
	}
	return list, rows.Err()
}

// GetType returns an item type by space and key.
func GetType(ctx context.Context, db identity.DB, spaceID, key string) (ItemType, error) {
	list, err := ListTypes(ctx, db, spaceID)
	if err != nil {
		return ItemType{}, err
	}
	for _, t := range list {
		if t.Key == strings.ToLower(key) || t.ID == key {
			return t, nil
		}
	}
	return ItemType{}, identity.ErrNotFound
}

func checkWorkflow(ctx context.Context, db identity.DB, spaceID, workflowID string) error {
	var ok bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM workflows WHERE id::text = $1 AND space_id = $2)`, workflowID, spaceID).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: workflow not found in this space", identity.ErrInvalid)
	}
	return nil
}

// CreateType adds an item type to a space, last in order.
func CreateType(ctx context.Context, db identity.DB, spaceID string, t ItemType) (ItemType, error) {
	if err := t.validate(); err != nil {
		return ItemType{}, err
	}
	if err := checkWorkflow(ctx, db, spaceID, t.WorkflowID); err != nil {
		return ItemType{}, err
	}
	if err := checkCreatesTypes(ctx, db, spaceID, t); err != nil {
		return ItemType{}, err
	}
	if err := checkGroup(ctx, db, t.NotifyGroupID); err != nil {
		return ItemType{}, err
	}
	err := db.QueryRow(ctx, `INSERT INTO item_types (space_id, key, name, description, color, workflow_id, level, scoring, is_risk, is_milestone, due_in_days,
			reporting, notify_group_id, position)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, (SELECT coalesce(max(position) + 1, 0) FROM item_types WHERE space_id = $1))
		RETURNING id, position`, spaceID, t.Key, t.Name, t.Description, t.Color, t.WorkflowID, t.Level, t.Scoring, t.Risk, t.Milestone, t.DueInDays,
		t.Reporting, t.NotifyGroupID).Scan(&t.ID, &t.Position)
	if err := uniqueErr(err, "an item type with this key already exists"); err != nil {
		return ItemType{}, err
	}
	for i := range t.Fields {
		t.Fields[i].ID = ""
	}
	if err := saveFields(ctx, db, &t, nil); err != nil {
		return ItemType{}, err
	}
	return t, audit.Record(ctx, db, audit.Entry{Action: "item_type.create", ObjectType: "item_type", ObjectID: t.ID, SpaceID: &spaceID, After: t})
}

// UpdateType replaces an item type's settings and fields. The key cannot
// change. Changing the workflow is allowed only when every item's status has
// a status with the same name in the new workflow; items are moved to it.
func UpdateType(ctx context.Context, db identity.DB, spaceID, key string, t ItemType) (ItemType, error) {
	before, err := GetType(ctx, db, spaceID, key)
	if err != nil {
		return ItemType{}, err
	}
	t.Key = before.Key
	if err := t.validate(); err != nil {
		return ItemType{}, err
	}
	if err := checkWorkflow(ctx, db, spaceID, t.WorkflowID); err != nil {
		return ItemType{}, err
	}
	if err := checkCreatesTypes(ctx, db, spaceID, t); err != nil {
		return ItemType{}, err
	}
	if err := checkGroup(ctx, db, t.NotifyGroupID); err != nil {
		return ItemType{}, err
	}
	t.ID, t.Position = before.ID, before.Position
	if t.WorkflowID != before.WorkflowID {
		var missing *string
		err := db.QueryRow(ctx, `SELECT min(s.name) FROM items i JOIN statuses s ON s.id = i.status_id
			WHERE i.type_id = $1 AND NOT EXISTS (SELECT 1 FROM statuses n WHERE n.workflow_id = $2 AND lower(n.name) = lower(s.name))`,
			t.ID, t.WorkflowID).Scan(&missing)
		if err != nil {
			return ItemType{}, err
		}
		if missing != nil {
			return ItemType{}, fmt.Errorf("%w: the new workflow has no status named %q, which items of this type use", identity.ErrInvalid, *missing)
		}
		if _, err := db.Exec(ctx, `UPDATE items i SET status_id = n.id FROM statuses s, statuses n
			WHERE i.type_id = $1 AND s.id = i.status_id AND n.workflow_id = $2 AND lower(n.name) = lower(s.name)`, t.ID, t.WorkflowID); err != nil {
			return ItemType{}, err
		}
	}
	if _, err := db.Exec(ctx, `UPDATE item_types SET name = $2, description = $3, color = $4, workflow_id = $5, level = $6, scoring = $7, is_risk = $8, is_milestone = $9, due_in_days = $10,
		reporting = $11, notify_group_id = $12 WHERE id = $1`,
		t.ID, t.Name, t.Description, t.Color, t.WorkflowID, t.Level, t.Scoring, t.Risk, t.Milestone, t.DueInDays, t.Reporting, t.NotifyGroupID); err != nil {
		return ItemType{}, err
	}
	if err := saveFields(ctx, db, &t, before.Fields); err != nil {
		return ItemType{}, err
	}
	if err := rescore(ctx, db, t); err != nil {
		return ItemType{}, err
	}
	return t, audit.Record(ctx, db, audit.Entry{Action: "item_type.update", ObjectType: "item_type", ObjectID: t.ID, SpaceID: &spaceID,
		Before: before, After: t})
}

// saveFields replaces a type's field definitions, keeping ids of fields that
// still exist. Values of removed fields stay in items.fields but are hidden.
func saveFields(ctx context.Context, db identity.DB, t *ItemType, before []FieldDef) error {
	old := map[string]bool{}
	for _, f := range before {
		old[f.ID] = true
	}
	keep := map[string]bool{}
	for i := range t.Fields {
		if !old[t.Fields[i].ID] {
			t.Fields[i].ID = ""
		} else {
			keep[t.Fields[i].ID] = true
		}
	}
	if _, err := db.Exec(ctx, `DELETE FROM field_definitions WHERE item_type_id = $1 AND NOT (id = ANY($2::uuid[]))`, t.ID, keys(keep)); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE field_definitions SET key = 'x' || replace(id::text, '-', '_') WHERE item_type_id = $1`, t.ID); err != nil {
		return err
	}
	for i := range t.Fields {
		f := &t.Fields[i]
		var err error
		if f.ID == "" {
			err = db.QueryRow(ctx, `INSERT INTO field_definitions (item_type_id, key, name, type, options, required, position,
				field_group, creates_type, creates_title, restricted_groups, on_report)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::uuid[], $12) RETURNING id`, t.ID, f.Key, f.Name, f.Type, f.Options, f.Required, i,
				f.Group, f.CreatesType, f.CreatesTitle, f.RestrictedGroups, f.OnReport).Scan(&f.ID)
		} else {
			_, err = db.Exec(ctx, `UPDATE field_definitions SET key = $2, name = $3, type = $4, options = $5, required = $6, position = $7,
				field_group = $8, creates_type = $9, creates_title = $10, restricted_groups = $11::uuid[], on_report = $12
				WHERE id = $1`, f.ID, f.Key, f.Name, f.Type, f.Options, f.Required, i, f.Group, f.CreatesType, f.CreatesTitle, f.RestrictedGroups, f.OnReport)
		}
		if err != nil {
			return fmt.Errorf("save field %q: %w", f.Name, err)
		}
	}
	return nil
}

// DeleteType removes an item type that has no items.
func DeleteType(ctx context.Context, db identity.DB, spaceID, key string) error {
	t, err := GetType(ctx, db, spaceID, key)
	if err != nil {
		return err
	}
	var used bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM items WHERE type_id = $1)`, t.ID).Scan(&used); err != nil {
		return err
	}
	if used {
		return fmt.Errorf("%w: this type still has items", identity.ErrInvalid)
	}
	if _, err := db.Exec(ctx, `DELETE FROM item_types WHERE id = $1`, t.ID); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "item_type.delete", ObjectType: "item_type", ObjectID: t.ID, SpaceID: &spaceID, Before: t})
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// checkCreatesTypes makes sure follow-up types named by yes/no fields exist
// in the space (or are the type itself).
func checkCreatesTypes(ctx context.Context, db identity.DB, spaceID string, t ItemType) error {
	for _, f := range t.Fields {
		if f.CreatesType == "" || f.CreatesType == t.Key {
			continue
		}
		var ok bool
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM item_types WHERE space_id = $1 AND key = $2)`, spaceID, f.CreatesType).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: field %q creates items of type %q, which does not exist in this space", identity.ErrInvalid, f.Name, f.CreatesType)
		}
	}
	return nil
}

// rescore recalculates the score of every item of the type, after its
// scoring model or fields changed.
func rescore(ctx context.Context, db identity.DB, t ItemType) error {
	if t.Scoring == nil {
		_, err := db.Exec(ctx, `UPDATE items SET score = NULL WHERE type_id = $1 AND score IS NOT NULL`, t.ID)
		return err
	}
	rows, err := db.Query(ctx, `SELECT id, fields FROM items WHERE type_id = $1`, t.ID)
	if err != nil {
		return err
	}
	type row struct {
		id     string
		fields map[string]any
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.id, &x.fields)
	})
	if err != nil {
		return err
	}
	for _, x := range list {
		if _, err := db.Exec(ctx, `UPDATE items SET score = $2 WHERE id = $1`, x.id, t.Scoring.Score(x.fields)); err != nil {
			return err
		}
	}
	return nil
}

// checkGroup makes sure a notify group exists.
func checkGroup(ctx context.Context, db identity.DB, groupID *string) error {
	if groupID == nil {
		return nil
	}
	var ok bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM groups WHERE id = $1)`, *groupID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: notify group not found", identity.ErrInvalid)
	}
	return nil
}
