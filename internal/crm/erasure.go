package crm

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
)

// Right to erasure (GDPR Art. 17). Erasing a contact removes the person
// from the CRM space while keeping what the business may keep:
//
//   - the contact is deleted, and so are activities that were only about
//     them (linked to no deal or organization);
//   - deals and shared activities lose the link to them but keep their
//     value, stage, status and dates, so pipeline figures still add up;
//   - their name, email and phone are replaced with [erased] wherever they
//     appear in the space's free text (titles, subjects, notes);
//   - the CRM audit history of the space is redacted the same way, and the
//     contact's own entries lose their values entirely.
//
// The erasure itself is recorded in crm_erasures and the audit log, with
// who, when, the case reference and counts, but nothing about the person.

// Erased replaces erased personal data.
const Erased = "[erased]"

// ErasureCounts says how much an erasure removes or changed.
type ErasureCounts struct {
	ActivitiesDeleted int `json:"activitiesDeleted"`
	LinksRemoved      int `json:"linksRemoved"`
	TextsScrubbed     int `json:"textsScrubbed"`
	// AssistantRunsScrubbed counts assistant runs whose prompt or tool
	// calls named the person; TextsScrubbed counts CRM records.
	AssistantRunsScrubbed int `json:"assistantRunsScrubbed"`
	AuditEntriesRedacted  int `json:"auditEntriesRedacted"`
}

// ErasureInput says why a contact is erased.
type ErasureInput struct {
	// CaseReference identifies the data subject request, such as a ticket
	// number. It must not name the person.
	CaseReference string
	// RequestItemID is the item that tracks the request, if any.
	RequestItemID string
}

// ItemRef names an item by key only: a request's title may name the person.
type ItemRef struct {
	ID  string `json:"id"`
	Key string `json:"key"`
}

// Erasure is the record that a contact was erased.
type Erasure struct {
	ID            string    `json:"id"`
	CaseReference string    `json:"caseReference"`
	RequestItem   *ItemRef  `json:"requestItem"`
	ErasedBy      *UserRef  `json:"erasedBy"`
	ErasedAt      time.Time `json:"erasedAt"`
	ErasureCounts
}

// PreviewErasure returns what erasing the contact would remove, without
// changing anything.
func PreviewErasure(ctx context.Context, db DB, spaceID, id string) (ErasureCounts, error) {
	return erase(ctx, db, spaceID, id, "", false)
}

// EraseContact erases a contact and records the erasure. Run it in a
// transaction: it changes several tables and the audit log.
func EraseContact(ctx context.Context, tx DB, spaceID, id string, in ErasureInput, actor string) (Erasure, error) {
	ref := strings.TrimSpace(in.CaseReference)
	if err := required("caseReference", ref); err != nil {
		return Erasure{}, err
	}
	if _, err := GetContact(ctx, tx, spaceID, id); err != nil {
		return Erasure{}, err
	}
	reqArg, err := optID("requestItem", &in.RequestItemID)
	if err != nil {
		return Erasure{}, err
	}
	var actorArg any
	if actor != "" {
		actorArg = actor
	}
	var e Erasure
	if err := tx.QueryRow(ctx, `INSERT INTO crm_erasures (space_id, case_reference, request_item_id, erased_by)
		VALUES ($1, $2, $3, $4) RETURNING id`, spaceID, ref, reqArg, actorArg).Scan(&e.ID); err != nil {
		return e, mapErr(err)
	}
	counts, err := erase(ctx, tx, spaceID, id, e.ID, true)
	if err != nil {
		return e, err
	}
	if _, err := tx.Exec(ctx, `UPDATE crm_erasures SET activities_deleted = $2, links_removed = $3, texts_scrubbed = $4,
		assistant_runs_scrubbed = $5, audit_entries_redacted = $6 WHERE id = $1`, e.ID, counts.ActivitiesDeleted, counts.LinksRemoved,
		counts.TextsScrubbed, counts.AssistantRunsScrubbed, counts.AuditEntriesRedacted); err != nil {
		return e, err
	}
	if e, err = getErasure(ctx, tx, spaceID, e.ID); err != nil {
		return e, err
	}
	after := map[string]any{"caseReference": e.CaseReference, "counts": e.ErasureCounts}
	if e.RequestItem != nil {
		after["requestItem"] = e.RequestItem.Key
	}
	return e, record(ctx, tx, spaceID, "crm.contact.erase", "crm_erasure", e.ID, nil, after)
}

const erasureSelect = `SELECT e.id, e.case_reference, e.request_item_id, s.key || '-' || i.number,
	e.erased_by, u.display_name, u.email, e.erased_at,
	e.activities_deleted, e.links_removed, e.texts_scrubbed, e.assistant_runs_scrubbed, e.audit_entries_redacted
	FROM crm_erasures e
	LEFT JOIN items i ON i.id = e.request_item_id LEFT JOIN spaces s ON s.id = i.space_id
	LEFT JOIN users u ON u.id = e.erased_by`

func scanErasure(r pgx.Row) (Erasure, error) {
	var e Erasure
	var itemID, itemKey, uid, uname, uemail *string
	err := r.Scan(&e.ID, &e.CaseReference, &itemID, &itemKey, &uid, &uname, &uemail, &e.ErasedAt,
		&e.ActivitiesDeleted, &e.LinksRemoved, &e.TextsScrubbed, &e.AssistantRunsScrubbed, &e.AuditEntriesRedacted)
	if itemID != nil && itemKey != nil {
		e.RequestItem = &ItemRef{ID: *itemID, Key: *itemKey}
	}
	e.ErasedBy = userRef(uid, uname, uemail)
	return e, err
}

func getErasure(ctx context.Context, db DB, spaceID, id string) (Erasure, error) {
	e, err := scanErasure(db.QueryRow(ctx, erasureSelect+` WHERE e.id = $1 AND e.space_id = $2`, id, spaceID))
	return e, mapErr(err)
}

// ListErasures lists the space's erasures, newest first.
func ListErasures(ctx context.Context, db DB, spaceID string) ([]Erasure, error) {
	rows, err := db.Query(ctx, erasureSelect+` WHERE e.space_id = $1 ORDER BY e.erased_at DESC LIMIT 1000`, spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Erasure, error) { return scanErasure(r) })
}

// erase finds, and when apply is set removes, the contact's personal data
// in the space. erasureID marks redacted audit entries.
func erase(ctx context.Context, db DB, spaceID, id, erasureID string, apply bool) (ErasureCounts, error) {
	var n ErasureCounts
	c, err := GetContact(ctx, db, spaceID, id)
	if err != nil {
		return n, err
	}
	s := newScrubber(c.Name, c.Email, c.Phone)

	// Activities only about the person go; shared ones lose the link.
	const onlyTheirs = `contact_id = $1 AND deal_id IS NULL AND organization_id IS NULL AND space_id = $2`
	rows, err := db.Query(ctx, `SELECT id::text FROM crm_activities WHERE `+onlyTheirs, id, spaceID)
	if err != nil {
		return n, err
	}
	theirs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return n, err
	}
	n.ActivitiesDeleted = len(theirs)
	if err := db.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM crm_activities WHERE contact_id = $1 AND space_id = $2) +
			(SELECT count(*) FROM crm_deals WHERE contact_id = $1 AND space_id = $2)`, id, spaceID).
		Scan(&n.LinksRemoved); err != nil {
		return n, err
	}
	n.LinksRemoved -= n.ActivitiesDeleted
	if apply {
		if _, err := db.Exec(ctx, `DELETE FROM crm_activities WHERE `+onlyTheirs, id, spaceID); err != nil {
			return n, err
		}
		if _, err := db.Exec(ctx, `UPDATE crm_activities SET contact_id = NULL, updated_at = now() WHERE contact_id = $1 AND space_id = $2`, id, spaceID); err != nil {
			return n, err
		}
		if _, err := db.Exec(ctx, `UPDATE crm_deals SET contact_id = NULL, updated_at = now() WHERE contact_id = $1 AND space_id = $2`, id, spaceID); err != nil {
			return n, err
		}
	}

	// Free text in the rest of the space.
	// The space is $1 in each condition; args continue from $2.
	texts := []struct {
		table, cols, where string
		args               []any
	}{
		{"crm_deals", "title, notes, lost_reason", "", nil},
		{"crm_activities", "subject, notes", ` AND NOT (contact_id = $2 AND deal_id IS NULL AND organization_id IS NULL)`, []any{id}},
		{"crm_organizations", "notes", "", nil},
		{"crm_contacts", "notes", ` AND id <> $2`, []any{id}},
	}
	for _, t := range texts {
		changed, err := scrubTable(ctx, db, s, t.table, t.cols, spaceID, t.where, t.args, apply)
		if err != nil {
			return n, err
		}
		n.TextsScrubbed += changed
	}

	// Assistant runs that used the CRM keep prompts and tool arguments,
	// which can name the person.
	runs, err := scrubAssistantRuns(ctx, db, s, spaceID, c, apply)
	if err != nil {
		return n, err
	}
	n.AssistantRunsScrubbed = runs

	// The audit history.
	if n.AuditEntriesRedacted, err = redactAudit(ctx, db, s, spaceID, c, theirs, erasureID, apply); err != nil {
		return n, err
	}
	if apply {
		if _, err := db.Exec(ctx, `DELETE FROM crm_contacts WHERE id = $1 AND space_id = $2`, id, spaceID); err != nil {
			return n, mapErr(err)
		}
	}
	return n, nil
}

// scrubTable blanks the person in the text columns of a table's rows in the
// space and returns how many rows change. where narrows the rows further;
// the space is $1 in it and args are $2 onwards.
func scrubTable(ctx context.Context, db DB, s scrubber, table, cols, spaceID, where string, args []any, apply bool) (int, error) {
	names := strings.Split(cols, ", ")
	rows, err := db.Query(ctx, `SELECT id, `+cols+` FROM `+table+` WHERE space_id = $1`+where, append([]any{spaceID}, args...)...)
	if err != nil {
		return 0, err
	}
	type row struct {
		id   string
		vals []string
	}
	var changed []row
	for rows.Next() {
		vals := make([]string, len(names))
		dst := []any{new(string)}
		for i := range vals {
			dst = append(dst, &vals[i])
		}
		if err := rows.Scan(dst...); err != nil {
			rows.Close()
			return 0, err
		}
		dirty := false
		for i, v := range vals {
			if out := s.scrub(v); out != v {
				vals[i], dirty = out, true
			}
		}
		if dirty {
			changed = append(changed, row{*dst[0].(*string), vals})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if apply {
		set := make([]string, len(names))
		for i, n := range names {
			set[i] = n + " = $" + strconv.Itoa(i+2)
		}
		for _, r := range changed {
			args := []any{r.id}
			for _, v := range r.vals {
				args = append(args, v)
			}
			if _, err := db.Exec(ctx, `UPDATE `+table+` SET `+strings.Join(set, ", ")+` WHERE id = $1`, args...); err != nil {
				return 0, mapErr(err)
			}
		}
	}
	return len(changed), nil
}

// candidates returns ILIKE patterns and case-insensitive regular
// expressions that find text which may hold the person. They match more
// than the scrubber does (any separators in phone numbers and names), so
// nothing it would blank is missed.
func candidates(c Contact) (patterns, regexps []string) {
	patterns = []string{like(c.ID)}
	if e := strings.TrimSpace(c.Email); e != "" {
		patterns = append(patterns, like(e))
	}
	var digits []string
	for _, r := range c.Phone {
		if r >= '0' && r <= '9' {
			digits = append(digits, string(r))
		}
	}
	if len(digits) >= 6 {
		regexps = append(regexps, strings.Join(digits, `[^0-9]{0,4}`))
	}
	if parts := strings.Fields(c.Name); len(parts) > 0 && len([]rune(strings.Join(parts, ""))) >= 2 {
		quoted := make([]string, len(parts))
		for i, p := range parts {
			quoted[i] = quoteARE(p)
		}
		regexps = append(regexps, strings.Join(quoted, `[^[:alnum:]]{1,8}`))
	}
	if regexps == nil {
		regexps = []string{}
	}
	return patterns, regexps
}

// quoteARE escapes s for a Postgres regular expression.
func quoteARE(s string) string {
	var b strings.Builder
	for _, r := range s {
		if !isWord(r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// scrubAssistantRuns blanks the person in the prompts and tool calls of
// assistant runs that used the CRM and could have reached this space: runs
// by global admins, by members of the space (directly or through a group)
// and by users since deleted. Runs about a namesake in another CRM space
// stay as they are. It returns how many runs change.
func scrubAssistantRuns(ctx context.Context, db DB, s scrubber, spaceID string, c Contact, apply bool) (int, error) {
	patterns, regexps := candidates(c)
	rows, err := db.Query(ctx, `SELECT r.id::text, r.prompt, r.tool_calls FROM ai_runs r
		WHERE r.tool_calls::text LIKE '%crm\_%'
		  AND (r.prompt ILIKE ANY ($1) OR r.tool_calls::text ILIKE ANY ($1) OR r.prompt ~* ANY ($2) OR r.tool_calls::text ~* ANY ($2))
		  AND (r.user_id IS NULL OR EXISTS (SELECT 1 FROM users u WHERE u.id = r.user_id AND u.global_role IN ('admin', 'superadmin'))
		       OR EXISTS (SELECT 1 FROM space_members m LEFT JOIN group_members g ON m.principal_type = 'group' AND g.group_id = m.principal_id
		                  WHERE m.space_id = $3 AND r.user_id = CASE WHEN m.principal_type = 'user' THEN m.principal_id ELSE g.user_id END))`,
		patterns, regexps, spaceID)
	if err != nil {
		return 0, err
	}
	type run struct {
		id, prompt string
		calls      []byte
	}
	var changed []run
	for rows.Next() {
		var r run
		if err := rows.Scan(&r.id, &r.prompt, &r.calls); err != nil {
			rows.Close()
			return 0, err
		}
		prompt := s.scrub(r.prompt)
		calls, dirty := redactJSON(r.calls, s, c.ID, false)
		if prompt != r.prompt || dirty {
			changed = append(changed, run{r.id, prompt, calls})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if apply {
		for _, r := range changed {
			if _, err := db.Exec(ctx, `UPDATE ai_runs SET prompt = $2, tool_calls = $3 WHERE id = $1`, r.id, r.prompt, r.calls); err != nil {
				return 0, err
			}
		}
	}
	return len(changed), nil
}

// redactAudit rewrites the space's CRM audit entries that hold the person:
// entries about the contact and their deleted activities lose their values,
// others have the person blanked. It returns how many entries change.
func redactAudit(ctx context.Context, db DB, s scrubber, spaceID string, c Contact, activities []string, erasureID string, apply bool) (int, error) {
	own := map[string]string{c.ID: "crm_contact"}
	ids := []string{c.ID}
	for _, a := range activities {
		own[a] = "crm_activity"
		ids = append(ids, a)
	}
	patterns, regexps := candidates(c)
	// CRM entries written before CRM spaces existed have no space. They all
	// belong to the space the CRM was moved into, which is the one that
	// holds objects they are about.
	var legacy bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM audit_log a WHERE a.space_id IS NULL AND a.action LIKE 'crm.%'
		AND a.object_id IN (SELECT id::text FROM crm_contacts WHERE space_id = $1 UNION ALL SELECT id::text FROM crm_deals WHERE space_id = $1
			UNION ALL SELECT id::text FROM crm_organizations WHERE space_id = $1 UNION ALL SELECT id::text FROM crm_activities WHERE space_id = $1))`,
		spaceID).Scan(&legacy); err != nil {
		return 0, err
	}
	// The SQL only narrows the candidates (loosely, so differently spaced
	// phone numbers and names are found too); the scrubber decides.
	rows, err := db.Query(ctx, `SELECT id, occurred_at, object_type, object_id, before, after FROM audit_log
		WHERE (space_id = $1 OR ($5 AND space_id IS NULL)) AND action LIKE 'crm.%' AND action <> 'crm.contact.erase'
		  AND (object_id = ANY ($2) OR before::text ILIKE ANY ($3) OR after::text ILIKE ANY ($3)
		       OR before::text ~* ANY ($4) OR after::text ~* ANY ($4))`, spaceID, ids, patterns, regexps, legacy)
	if err != nil {
		return 0, err
	}
	type entry struct {
		id            string
		at            time.Time
		before, after []byte
	}
	var changed []entry
	for rows.Next() {
		var e entry
		var objType, objID string
		if err := rows.Scan(&e.id, &e.at, &objType, &objID, &e.before, &e.after); err != nil {
			rows.Close()
			return 0, err
		}
		whole := own[objID] == objType
		nb, b1 := redactJSON(e.before, s, c.ID, whole)
		na, b2 := redactJSON(e.after, s, c.ID, whole)
		if b1 || b2 {
			e.before, e.after = nb, na
			changed = append(changed, e)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if apply && len(changed) > 0 {
		if _, err := db.Exec(ctx, `SELECT set_config('prowiki.audit_redact', 'on', true)`); err != nil {
			return 0, err
		}
		meta, _ := json.Marshal(map[string]string{"redactedBy": "crm_erasure:" + erasureID})
		for _, e := range changed {
			if _, err := db.Exec(ctx, `UPDATE audit_log SET before = $3, after = $4, metadata = metadata || $5::jsonb
				WHERE id = $1 AND occurred_at = $2`, e.id, e.at, e.before, e.after, meta); err != nil {
				return 0, err
			}
		}
		if _, err := db.Exec(ctx, `SELECT set_config('prowiki.audit_redact', 'off', true)`); err != nil {
			return 0, err
		}
	}
	return len(changed), nil
}

// redactJSON blanks the person in an audit value. The contact's own entries
// (own) keep only the fact that they were erased. It reports whether the
// value changed.
func redactJSON(raw []byte, s scrubber, contactID string, whole bool) ([]byte, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return raw, false
	}
	if whole {
		var cur map[string]any
		if json.Unmarshal(raw, &cur) == nil && len(cur) == 1 && cur["erased"] == true {
			return raw, false
		}
		return []byte(`{"erased":true}`), true
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return raw, false
	}
	changed := false
	var walk func(any) any
	walk = func(x any) any {
		switch t := x.(type) {
		case map[string]any:
			// A reference to the contact, such as a deal's or activity's
			// "contact": {"id": ..., "name": ...}.
			if id, _ := t["id"].(string); id == contactID {
				for _, k := range []string{"name", "email", "phone"} {
					if val, ok := t[k].(string); ok && val != Erased {
						t[k] = Erased
						changed = true
					}
				}
			}
			for k, val := range t {
				t[k] = walk(val)
			}
			return t
		case []any:
			for i, val := range t {
				t[i] = walk(val)
			}
			return t
		case string:
			if out := s.scrub(t); out != t {
				changed = true
				return out
			}
			return t
		}
		return x
	}
	v = walk(v)
	if !changed {
		return raw, false
	}
	out, err := json.Marshal(v)
	if err != nil {
		return raw, false
	}
	return out, true
}

// scrubber finds a person's name, email and phone number in free text.
type scrubber struct{ res []*regexp.Regexp }

const wordChar = `\p{L}\p{N}_`

// newScrubber matches the email address first (a name can be part of it),
// then the phone number (ignoring spaces, dashes, dots and brackets between
// digits) and the full name (any whitespace between its parts), ignoring
// case and only as whole words.
func newScrubber(name, email, phone string) scrubber {
	var s scrubber
	add := func(body string, first, last rune) {
		pre, post := "()", "()"
		if isWord(first) {
			pre = `(^|[^` + wordChar + `])`
		}
		if isWord(last) {
			post = `($|[^` + wordChar + `])`
		}
		s.res = append(s.res, regexp.MustCompile(`(?i)`+pre+body+post))
	}
	if e := strings.TrimSpace(email); e != "" {
		add(regexp.QuoteMeta(e), firstRune(e), lastRune(e))
	}
	var digits []string
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			digits = append(digits, string(r))
		}
	}
	if len(digits) >= 6 {
		add(`\+?`+strings.Join(digits, `[\s\-.()]*`), '0', '0')
	}
	if parts := strings.Fields(name); len(parts) > 0 && len([]rune(strings.Join(parts, ""))) >= 2 {
		quoted := make([]string, len(parts))
		for i, p := range parts {
			quoted[i] = regexp.QuoteMeta(p)
		}
		joined := strings.Join(parts, " ")
		add(strings.Join(quoted, `\s+`), firstRune(joined), lastRune(joined))
	}
	return s
}

// scrub replaces every match with [erased].
func (s scrubber) scrub(text string) string {
	for _, re := range s.res {
		// A match eats the separator after it, so run until stable for
		// back-to-back mentions.
		for i := 0; i < 5; i++ {
			out := re.ReplaceAllString(text, "${1}"+Erased+"${2}")
			if out == text {
				break
			}
			text = out
		}
	}
	return text
}

func isWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) }

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

func lastRune(s string) rune {
	r := []rune(s)
	if len(r) == 0 {
		return 0
	}
	return r[len(r)-1]
}
