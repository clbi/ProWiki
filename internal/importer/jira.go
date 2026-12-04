package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
)

type jiraProject struct {
	ID   string `json:"id"`
	Key  string `json:"key"`
	Name string `json:"name"`
}

type jiraIssue struct {
	ID     string `json:"id"`
	Key    string `json:"key"`
	Fields struct {
		Summary     string          `json:"summary"`
		Description json.RawMessage `json:"description"`
		IssueType   struct {
			Name    string `json:"name"`
			Subtask bool   `json:"subtask"`
		} `json:"issuetype"`
		Status struct {
			Name     string `json:"name"`
			Category struct {
				Key string `json:"key"`
			} `json:"statusCategory"`
		} `json:"status"`
		Priority *struct {
			Name string `json:"name"`
		} `json:"priority"`
		Labels   []string       `json:"labels"`
		Assignee *atlassianUser `json:"assignee"`
		Reporter *atlassianUser `json:"reporter"`
		DueDate  string         `json:"duedate"`
		Created  string         `json:"created"`
		Parent   *struct {
			Key string `json:"key"`
		} `json:"parent"`
		Comment *struct {
			Comments []jiraComment `json:"comments"`
			Total    int           `json:"total"`
		} `json:"comment"`
		IssueLinks []struct {
			Type struct {
				Name string `json:"name"`
			} `json:"type"`
			OutwardIssue *struct {
				Key string `json:"key"`
			} `json:"outwardIssue"`
		} `json:"issuelinks"`
	} `json:"fields"`
}

type jiraComment struct {
	ID      string          `json:"id"`
	Author  *atlassianUser  `json:"author"`
	Body    json.RawMessage `json:"body"`
	Created string          `json:"created"`
}

const jiraFields = "summary,description,issuetype,status,priority,labels,assignee,reporter,duedate,created,parent,comment,issuelinks"

// jiraTime parses Jira's timestamps, such as 2024-01-31T09:15:00.000+0100.
func jiraTime(s string) (time.Time, bool) {
	for _, layout := range []string{"2006-01-02T15:04:05.000-0700", time.RFC3339Nano} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// jiraAPI is the REST API base: v3 with ADF on Cloud, v2 with wiki markup
// on Data Center and Server.
func jiraAPI(dc bool) string {
	if dc {
		return "/rest/api/2"
	}
	return "/rest/api/3"
}

func (r *run) jiraUser(ctx context.Context, id string) (*atlassianUser, error) {
	var u atlassianUser
	q := url.Values{"accountId": {id}}
	if r.dc {
		q = url.Values{"username": {id}}
	}
	err := r.c.get(ctx, jiraAPI(r.dc)+"/user", q, &u)
	return &u, err
}

// jiraDoc converts a description or comment: ADF on Cloud, wiki markup as a
// string on Data Center.
func jiraDoc(raw json.RawMessage, mention mentionFunc) json.RawMessage {
	if len(raw) > 0 && raw[0] == '"' {
		var s string
		_ = json.Unmarshal(raw, &s)
		return ConvertWiki(s, mention)
	}
	return ConvertADF(raw, mention)
}

// jiraPage is one page of search results with each issue's epic link, which
// Data Center keeps in a custom field.
type jiraPage struct {
	issues []jiraIssue
	epics  []string
	more   bool
}

// epicLinkField finds the Data Center "Epic Link" custom field, if any.
func (r *run) epicLinkField(ctx context.Context) string {
	var fields []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Custom bool   `json:"custom"`
	}
	if err := r.c.get(ctx, "/rest/api/2/field", nil, &fields); err != nil {
		return ""
	}
	for _, f := range fields {
		if f.Custom && strings.EqualFold(f.Name, "Epic Link") {
			return f.ID
		}
	}
	return ""
}

// searchDC reads issues with offsets, as Data Center has no page tokens.
func (r *run) searchDC(ctx context.Context, jql, epicField string, start int) (jiraPage, error) {
	fields := jiraFields
	if epicField != "" {
		fields += "," + epicField
	}
	q := url.Values{"jql": {jql}, "fields": {fields}, "maxResults": {"100"}, "startAt": {strconv.Itoa(start)}}
	var res struct {
		Issues []json.RawMessage `json:"issues"`
		Total  int               `json:"total"`
	}
	if err := r.c.get(ctx, "/rest/api/2/search", q, &res); err != nil {
		return jiraPage{}, err
	}
	var p jiraPage
	for _, raw := range res.Issues {
		var is jiraIssue
		if err := json.Unmarshal(raw, &is); err != nil {
			return jiraPage{}, err
		}
		var extra struct {
			Fields map[string]json.RawMessage `json:"fields"`
		}
		_ = json.Unmarshal(raw, &extra)
		var epic string
		if epicField != "" {
			_ = json.Unmarshal(extra.Fields[epicField], &epic)
		}
		p.issues = append(p.issues, is)
		p.epics = append(p.epics, epic)
	}
	p.more = len(res.Issues) > 0 && start+len(res.Issues) < res.Total
	return p, nil
}

// jira imports every issue of a project, oldest first, then sets parents
// and links once all issues exist.
func (r *run) jira(ctx context.Context, p jiraProject) error {
	types, err := newTypeMapper(ctx, r)
	if err != nil {
		return err
	}
	mention := r.mention(ctx, r.jiraUser)
	type later struct {
		itemID, parent string
		links          [][2]string // link type name, target key
	}
	var pending []later
	jql := fmt.Sprintf(`project = "%s" ORDER BY created ASC`, p.Key)
	q := url.Values{"jql": {jql}, "fields": {jiraFields}, "maxResults": {"100"}}
	epicField := ""
	if r.dc {
		epicField = r.epicLinkField(ctx)
	}
	start := 0
	for pages := 0; pages < 10000; pages++ {
		var res struct {
			Issues        []jiraIssue `json:"issues"`
			NextPageToken string      `json:"nextPageToken"`
			IsLast        bool        `json:"isLast"`
		}
		var epics []string
		if r.dc {
			pg, err := r.searchDC(ctx, jql, epicField, start)
			if err != nil {
				return fmt.Errorf("read issues: %w", err)
			}
			res.Issues, epics, res.IsLast = pg.issues, pg.epics, !pg.more
			start += len(pg.issues)
		} else if err := r.c.get(ctx, "/rest/api/3/search/jql", q, &res); err != nil {
			return fmt.Errorf("read issues: %w", err)
		}
		for n, is := range res.Issues {
			id, created, err := r.jiraIssue(ctx, types, mention, is)
			if err != nil {
				if errors.Is(err, identity.ErrInvalid) {
					r.warn(ctx, "%s skipped: %v", is.Key, err)
					continue
				}
				return fmt.Errorf("%s: %w", is.Key, err)
			}
			r.count(ctx, created)
			if !created {
				continue
			}
			l := later{itemID: id}
			if is.Fields.Parent != nil {
				l.parent = is.Fields.Parent.Key
			} else if n < len(epics) && epics[n] != "" {
				l.parent = epics[n]
			}
			for _, link := range is.Fields.IssueLinks {
				if link.OutwardIssue != nil {
					l.links = append(l.links, [2]string{link.Type.Name, link.OutwardIssue.Key})
				}
			}
			pending = append(pending, l)
		}
		if res.IsLast || len(res.Issues) == 0 || (!r.dc && res.NextPageToken == "") {
			break
		}
		q.Set("nextPageToken", res.NextPageToken)
	}
	for _, l := range pending {
		if l.parent != "" {
			if parentID, ok := r.mapped(ctx, "item", l.parent); ok {
				r.setParent(ctx, l.itemID, parentID)
			}
		}
		for _, link := range l.links {
			if target, ok := r.mapped(ctx, "item", link[1]); ok {
				r.link(ctx, l.itemID, target, jiraLinkType(link[0]))
			}
		}
	}
	return nil
}

func jiraLinkType(name string) string {
	switch n := strings.ToLower(name); {
	case strings.Contains(n, "block"):
		return "blocks"
	case strings.Contains(n, "duplicat"):
		return "duplicates"
	default:
		return "relates_to"
	}
}

var labelSep = regexp.MustCompile(`[\s,]+`)

func cleanLabels(in []string) []string {
	var out []string
	for _, l := range in {
		l = strings.ToLower(labelSep.ReplaceAllString(strings.TrimSpace(l), "-"))
		if l != "" && len(l) <= 50 && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	if len(out) > 20 {
		out = out[:20]
	}
	return out
}

// jiraIssue creates the item for an issue unless it was imported before. It
// reports the item id and whether it was created now.
func (r *run) jiraIssue(ctx context.Context, types *typeMapper, mention mentionFunc, is jiraIssue) (string, bool, error) {
	if id, ok := r.mapped(ctx, "item", is.Key); ok {
		return id, false, nil
	}
	f := is.Fields
	typ, err := types.forName(ctx, f.IssueType.Name, f.IssueType.Subtask)
	if err != nil {
		return "", false, err
	}
	n := items.New{Type: typ.Key, Title: f.Summary, Labels: cleanLabels(f.Labels), AssigneeID: r.user(ctx, f.Assignee)}
	if strings.TrimSpace(n.Title) == "" {
		n.Title = is.Key
	}
	if len(n.Title) > 300 {
		n.Title = n.Title[:300]
	}
	if len(f.Description) > 0 && string(f.Description) != "null" {
		n.Description = jiraDoc(f.Description, mention)
	}
	if st, ok := types.status(ctx, typ, f.Status.Name, f.Status.Category.Key); ok {
		n.Status = st
	}
	if f.Priority != nil {
		if p := strings.ToLower(f.Priority.Name); slices.Contains(items.Priorities, p) {
			n.Priority = p
		}
	}
	if _, err := time.Parse(time.DateOnly, f.DueDate); err == nil {
		n.DueDate = &f.DueDate
	}
	reporter := r.userID
	if u := r.user(ctx, f.Reporter); u != nil {
		reporter = *u
	}
	link := r.site + "/browse/" + is.Key
	var id string
	err = pgx.BeginFunc(ctx, r.s.Pool, func(tx pgx.Tx) error {
		it, err := items.Create(ctx, tx, r.spaceID, reporter, n)
		if err != nil {
			return err
		}
		id = it.ID
		if t, ok := jiraTime(f.Created); ok {
			if _, err := tx.Exec(ctx, `UPDATE items SET created_at = $2 WHERE id = $1`, id, t); err != nil {
				return err
			}
		}
		return r.record(ctx, tx, "item", is.Key, id, link)
	})
	if err != nil {
		return "", false, err
	}
	if err := r.jiraComments(ctx, mention, is, id); err != nil {
		r.warn(ctx, "%s: comments not imported: %v", is.Key, err)
	}
	return id, true, nil
}

func (r *run) jiraComments(ctx context.Context, mention mentionFunc, is jiraIssue, itemID string) error {
	var comments []jiraComment
	if c := is.Fields.Comment; c != nil && c.Total <= len(c.Comments) {
		comments = c.Comments
	} else {
		for start := 0; start < 100000; {
			var res struct {
				Comments []jiraComment `json:"comments"`
				Total    int           `json:"total"`
			}
			q := url.Values{"startAt": {strconv.Itoa(start)}, "maxResults": {"100"}, "orderBy": {"created"}}
			if err := r.c.get(ctx, jiraAPI(r.dc)+"/issue/"+url.PathEscape(is.Key)+"/comment", q, &res); err != nil {
				return err
			}
			comments = append(comments, res.Comments...)
			start += len(res.Comments)
			if len(res.Comments) == 0 || start >= res.Total {
				break
			}
		}
	}
	it, err := items.Get(ctx, r.s.Pool, itemID)
	if err != nil {
		return err
	}
	for _, c := range comments {
		if _, ok := r.mapped(ctx, "comment", is.Key+"/"+c.ID); ok {
			continue
		}
		body := jiraDoc(c.Body, mention)
		author := r.userID
		if u := r.user(ctx, c.Author); u != nil {
			author = *u
		} else if c.Author != nil {
			body = prependByline(body, r.names[c.Author.id()], c.Created)
		}
		err := pgx.BeginFunc(ctx, r.s.Pool, func(tx pgx.Tx) error {
			cm, err := items.AddComment(ctx, tx, it, author, body)
			if err != nil {
				return err
			}
			if t, ok := jiraTime(c.Created); ok {
				if _, err := tx.Exec(ctx, `UPDATE comments SET created_at = $2, updated_at = $2 WHERE id = $1`, cm.ID, t); err != nil {
					return err
				}
			}
			return r.record(ctx, tx, "comment", is.Key+"/"+c.ID, cm.ID, "")
		})
		if errors.Is(err, identity.ErrInvalid) {
			continue // empty comment, such as one with only an image
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// prependByline names the original author of a comment whose author has no
// ProWiki account.
func prependByline(body json.RawMessage, name, created string) json.RawMessage {
	var d map[string]any
	if json.Unmarshal(body, &d) != nil {
		return body
	}
	if name == "" {
		name = "Someone"
	}
	line := name + " wrote"
	if t, ok := jiraTime(created); ok {
		line += " on " + t.Format(time.DateOnly)
	}
	content, _ := d["content"].([]any)
	d["content"] = append([]any{doc{"type": "paragraph", "content": []doc{{"type": "text", "text": line + ":", "marks": []doc{{"type": "italic"}}}}}}, content...)
	out, _ := json.Marshal(d)
	return out
}

func (r *run) setParent(ctx context.Context, itemID, parentID string) {
	child, err1 := items.Get(ctx, r.s.Pool, itemID)
	parent, err2 := items.Get(ctx, r.s.Pool, parentID)
	if err1 != nil || err2 != nil {
		return
	}
	err := pgx.BeginFunc(ctx, r.s.Pool, func(tx pgx.Tx) error {
		key, _ := json.Marshal(parent.Key)
		_, err := items.Update(ctx, tx, itemID, items.Patch{"parent": key})
		return err
	})
	if err != nil {
		// Jira allows parents ProWiki's hierarchy doesn't, such as a
		// sub-task under a task of the same level: link them instead.
		r.link(ctx, parentID, itemID, "relates_to")
		r.warn(ctx, "%s: %s can't be its parent here (%v); linked them instead", child.Key, parent.Key, err)
	}
}

func (r *run) link(ctx context.Context, sourceID, targetID, linkType string) {
	source, err1 := items.Get(ctx, r.s.Pool, sourceID)
	target, err2 := items.Get(ctx, r.s.Pool, targetID)
	if err1 != nil || err2 != nil {
		return
	}
	_ = pgx.BeginFunc(ctx, r.s.Pool, func(tx pgx.Tx) error {
		_, err := items.AddLink(ctx, tx, source, target, linkType, r.userID)
		return err
	})
}

// typeMapper finds or creates the ProWiki item type for a Jira issue type.
type typeMapper struct {
	r      *run
	types  []items.ItemType
	flows  map[string]items.Workflow
	byName map[string]items.ItemType
}

func newTypeMapper(ctx context.Context, r *run) (*typeMapper, error) {
	types, err := items.ListTypes(ctx, r.s.Pool, r.spaceID)
	if err != nil {
		return nil, err
	}
	if len(types) == 0 {
		return nil, errors.New("the space has no item types; add one first")
	}
	return &typeMapper{r: r, types: types, flows: map[string]items.Workflow{}, byName: map[string]items.ItemType{}}, nil
}

var typeAliases = map[string][]string{
	"sub-task": {"subtask", "task"}, "subtask": {"task"}, "new feature": {"story", "feature"}, "improvement": {"story", "task"},
	"feature": {"story"}, "user story": {"story"}, "defect": {"bug"},
}

func (m *typeMapper) find(name string) (items.ItemType, bool) {
	for _, t := range m.types {
		if strings.EqualFold(t.Name, name) || strings.EqualFold(t.Key, name) {
			return t, true
		}
	}
	return items.ItemType{}, false
}

var nonKey = regexp.MustCompile(`[^a-z0-9]+`)

func (m *typeMapper) forName(ctx context.Context, name string, subtask bool) (items.ItemType, error) {
	lname := strings.ToLower(strings.TrimSpace(name))
	if t, ok := m.byName[lname]; ok {
		return t, nil
	}
	t, ok := m.find(lname)
	if !ok {
		alts := typeAliases[lname]
		if subtask {
			alts = append(alts, "subtask", "task")
		}
		for _, a := range alts {
			if t, ok = m.find(a); ok {
				break
			}
		}
	}
	if !ok {
		// Add the type, using the workflow of the space's first ordinary type.
		key := strings.Trim(nonKey.ReplaceAllString(lname, "-"), "-")
		if key == "" || key[0] < 'a' || key[0] > 'z' {
			key = "t-" + key
		}
		key = strings.TrimRight(key[:min(len(key), 30)], "-")
		base := m.types[0]
		if b, ok := m.find("task"); ok {
			base = b
		}
		nt := items.ItemType{Key: key, Name: strings.TrimSpace(name), Color: "slate", WorkflowID: base.WorkflowID}
		if len(nt.Name) > 60 {
			nt.Name = nt.Name[:60]
		}
		err := pgx.BeginFunc(ctx, m.r.s.Pool, func(tx pgx.Tx) error {
			var err error
			nt, err = items.CreateType(ctx, tx, m.r.spaceID, nt)
			return err
		})
		if err != nil {
			return items.ItemType{}, fmt.Errorf("add item type %q: %w", name, err)
		}
		m.types = append(m.types, nt)
		m.r.warn(ctx, "added the item type %q for Jira issues of that type", nt.Name)
		t = nt
	}
	m.byName[lname] = t
	return t, nil
}

// status picks the status of the type's workflow with the Jira status's
// name, or else the first one in the same category.
func (m *typeMapper) status(ctx context.Context, t items.ItemType, name, category string) (string, bool) {
	wf, ok := m.flows[t.WorkflowID]
	if !ok {
		var err error
		if wf, err = items.GetWorkflow(ctx, m.r.s.Pool, t.WorkflowID); err != nil {
			return "", false
		}
		m.flows[t.WorkflowID] = wf
	}
	for _, s := range wf.Statuses {
		if strings.EqualFold(s.Name, name) {
			return s.ID, true
		}
	}
	cat := map[string]string{"new": items.CategoryTodo, "indeterminate": items.CategoryInProgress, "done": items.CategoryDone}[category]
	for _, s := range wf.Statuses {
		if s.Category == cat {
			return s.ID, true
		}
	}
	return "", false
}
