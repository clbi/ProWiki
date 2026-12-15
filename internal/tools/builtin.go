package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/pages"
	"github.com/clbi/prowiki/internal/risks"
	fulltext "github.com/clbi/prowiki/internal/search"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/views"
)

const queryHelp = `Query language: field = value, field != value, field in (a, b), text ~ "words", ` +
	`combined with and/or and parentheses, then optional "order by field [asc|desc]". ` +
	`Fields include type, status, statusCategory (todo, in_progress, done), assignee (use currentUser()), ` +
	`reporter, priority, label, due, start, created, updated, parent and custom field keys. ` +
	`Dates accept YYYY-MM-DD or relative values such as -7d. Example: type = story and statusCategory != done order by priority desc.`

var coreTools = []Tool{
	{
		Name:        "list_spaces",
		Title:       "List spaces",
		Description: "Lists the spaces you can see, with their keys. Space keys are used by other tools.",
		Schema:      object(map[string]any{}),
		Run:         listSpaces,
	},
	{
		Name:  "search",
		Title: "Search",
		Description: "Full-text search over pages, items and comments you can see. Returns titles, snippets, " +
			"page ids and item keys that get_page and get_item accept. With label, only pages and items with that label.",
		Schema: object(map[string]any{
			"query": str("Words to search for. May be empty when label is set."),
			"label": str("Optional label: only pages and items with this label."),
			"space": str("Optional space key to search in."),
			"kind":  map[string]any{"type": "string", "enum": []string{"page", "item", "comment"}, "description": "Optional: only this kind of result."},
			"limit": integer("Maximum results (default 20).", 1, 50),
		}),
		Run: search,
	},
	{
		Name:        "get_page",
		Title:       "Get page",
		Description: "Reads a wiki page: title, space, breadcrumbs, properties, approval state and the page text.",
		Schema:      object(map[string]any{"id": str("Page id.")}, "id"),
		Run:         getPage,
	},
	{
		Name:  "get_item",
		Title: "Get item",
		Description: "Reads an item (story, task, risk, idea and so on) by key, such as PROD-12: fields, description, " +
			"status, the statuses it can move to, children, links, linked controls and its risk assessment.",
		Schema: object(map[string]any{"key": str("Item key, such as PROD-12.")}, "key"),
		Run:    getItem,
	},
	{
		Name:        "query_items",
		Title:       "Query items",
		Description: "Finds items with the ProWiki query language. " + queryHelp,
		Schema: object(map[string]any{
			"query": str("Query, for example: type = risk and statusCategory != done. Empty lists the latest items."),
			"space": str("Optional space key to query in."),
			"limit": integer("Maximum items (default 50).", 1, 200),
		}),
		Run: queryItems,
	},
	{
		Name:  "count_items",
		Title: "Count items",
		Description: "Counts the items matching a query, optionally grouped by one or two dimensions, over every matching item " +
			"(not a page of results). Use it for questions such as how many open risks there are per status. " + queryHelp,
		Schema: object(map[string]any{
			"query": str("Query; empty counts every item."),
			"space": str("Optional space key."),
			"by": str("Optional grouping: status, category, type, priority, assignee, reporter, space, parent, label, field:<key>, " +
				"or a date per period such as created:week, resolved:month, due:quarter."),
			"split":   str("Optional second grouping, as by."),
			"measure": str("count (default), estimate (sum of estimates) or field:<key> to sum a number field such as field:story_points."),
		}),
		Run: countItems,
	},
	{
		Name:        "list_risks",
		Title:       "List risks",
		Description: "Lists the risk register, highest effective score first, with likelihood, impact, scores, level, treatment and owner.",
		Schema: object(map[string]any{
			"space":         str("Optional space key."),
			"includeClosed": map[string]any{"type": "boolean", "description": "Include risks whose status is done."},
		}),
		Run: listRisks,
	},
	{
		Name:        "list_controls",
		Title:       "List controls",
		Description: "Lists the controls of a space, with status, effectiveness, test schedule, evidence and the framework requirements they meet.",
		Schema:      object(map[string]any{"space": str("Space key.")}, "space"),
		Run:         listControls,
	},
	{
		Name:  "create_item",
		Title: "Create item",
		Write: true,
		Description: "Creates an item in a space. type is an item type key of that space, such as story, task, bug, risk or idea " +
			"(get_item or list_spaces shows what exists). The description is Markdown.",
		Schema: object(map[string]any{
			"space":       str("Space key."),
			"type":        str("Item type key, such as story or risk."),
			"title":       str("Title."),
			"description": str("Optional description in Markdown."),
			"status":      str("Optional starting status name."),
			"assignee":    str("Optional assignee: an email address, a name, or \"me\"."),
			"priority":    map[string]any{"type": "string", "enum": []string{"lowest", "low", "medium", "high", "highest"}},
			"labels":      strList("Optional labels."),
			"startDate":   str("Optional start date, YYYY-MM-DD."),
			"dueDate":     str("Optional due date, YYYY-MM-DD."),
			"parent":      str("Optional parent item key."),
			"fields":      map[string]any{"type": "object", "description": "Optional custom field values by field key. User fields take \"me\", an email address or a name."},
		}, "space", "type", "title"),
		Run: createItem,
	},
	{
		Name:  "update_item",
		Title: "Update item",
		Write: true,
		Description: "Changes fields of an item. Only the fields you pass change; pass an empty string to clear a text or date field. " +
			"Use transition_item to change the status.",
		Schema: object(map[string]any{
			"key":         str("Item key."),
			"title":       str("New title."),
			"description": str("New description in Markdown (replaces the old one)."),
			"assignee":    str("Assignee: an email address, a name, \"me\", or an empty string to unassign."),
			"priority":    map[string]any{"type": "string", "enum": []string{"lowest", "low", "medium", "high", "highest"}},
			"labels":      strList("Labels (replaces the old ones)."),
			"startDate":   str("Start date, YYYY-MM-DD, or empty to clear."),
			"dueDate":     str("Due date, YYYY-MM-DD, or empty to clear."),
			"parent":      str("Parent item key, or empty to clear."),
			"fields":      map[string]any{"type": "object", "description": "Custom field values by field key; null clears a value. User fields take \"me\", an email address or a name."},
		}, "key"),
		Run: updateItem,
	},
	{
		Name:        "transition_item",
		Title:       "Move item to a status",
		Write:       true,
		Description: "Moves an item to another status of its workflow. get_item lists the statuses it can move to.",
		Schema:      object(map[string]any{"key": str("Item key."), "status": str("Target status name.")}, "key", "status"),
		Run:         transitionItem,
	},
	{
		Name:        "add_comment",
		Title:       "Add comment",
		Write:       true,
		Description: "Adds a comment to an item (pass key) or a page (pass pageId). The comment is Markdown.",
		Schema: object(map[string]any{
			"key":    str("Item key, to comment on an item."),
			"pageId": str("Page id, to comment on a page."),
			"body":   str("Comment text in Markdown."),
		}, "body"),
		Run: addComment,
	},
	{
		Name:  "link_items",
		Title: "Link items",
		Write: true,
		Description: "Relates one item to another, such as a story that blocks another story, a control that mitigates a risk, " +
			"a task that is evidence for a control, a contract that is the contract for a vendor (contract_for, from the contract to the vendor), or a test case that tests a story or requirement (tests, from the test case).",
		Schema: object(map[string]any{
			"key":    str("Item key the link goes out from."),
			"type":   map[string]any{"type": "string", "enum": []string{"blocks", "relates_to", "duplicates", "mitigates", "implements", "evidence_for", "contract_for", "tests"}, "description": "How key relates to target."},
			"target": str("Item key the link points to."),
		}, "key", "type", "target"),
		Run: linkItems,
	},
	{
		Name:  "create_page",
		Title: "Create page",
		Write: true,
		Description: "Creates a wiki page in a space, optionally under a parent page. The body is Markdown: headings, paragraphs, " +
			"bullet lists, task lists (- [ ] item) and code fences.",
		Schema: object(map[string]any{
			"space":    str("Space key."),
			"title":    str("Page title."),
			"body":     str("Page text in Markdown."),
			"parentId": str("Optional id of the parent page."),
		}, "space", "title"),
		Run: createPage,
	},
	{
		Name:  "update_page",
		Title: "Edit page",
		Write: true,
		Description: "Changes the title or text of a wiki page. mode replace (the default) replaces the whole text with body; append adds body " +
			"at the end. Pages that require approval get a draft that waits for an approver instead of a new version.",
		Schema: object(map[string]any{
			"id":    str("Page id."),
			"title": str("New title. Leave out to keep the title."),
			"body":  str("Text in Markdown. Leave out to keep the text."),
			"mode":  map[string]any{"type": "string", "enum": []string{"replace", "append"}, "description": "replace (default) or append."},
		}, "id"),
		Run: updatePage,
	},
}

func listSpaces(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	all, err := visibleSpaces(ctx, env)
	if err != nil {
		return nil, err
	}
	list := make([]map[string]any, 0, len(all))
	for _, s := range all {
		m, err := asMap(s)
		if err != nil {
			return nil, err
		}
		list = append(list, pick(m, "key", "name", "description", "type"))
	}
	return map[string]any{"spaces": list}, nil
}

// visibleSpaces lists the active spaces the caller may see.
func visibleSpaces(ctx context.Context, env Env) ([]spaces.Space, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var list []spaces.Space
	err = env.read(func(db identity.DB) (err error) {
		filter, args := authz.SpaceFilter(p, "s", 0)
		list, err = spaces.List(ctx, db, filter, args)
		return err
	})
	return list, err
}

func search(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Query string `json:"query"`
		Label string `json:"label"`
		Space string `json:"space"`
		Kind  string `json:"kind"`
		Limit int    `json:"limit"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if a.Label == "" {
		if err := required("query", a.Query); err != nil {
			return nil, err
		}
	}
	if err := fulltext.CheckText(a.Query); err != nil {
		return nil, argErr("%s", err)
	}
	q := fulltext.Query{Text: a.Query, SpaceKey: a.Space, Label: a.Label, Limit: clamp(a.Limit, 20, 50)}
	kind, err := fulltext.ParseKind(a.Kind)
	if err != nil {
		return nil, argErr("%s", err)
	}
	if kind != "" {
		q.Kinds = []string{kind}
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var results []fulltext.Result
	if err := env.read(func(db identity.DB) (err error) {
		results, err = fulltext.Search(ctx, db, p, q)
		return err
	}); err != nil {
		return nil, err
	}
	list := make([]map[string]any, 0, len(results))
	for _, res := range results {
		r, err := asMap(res)
		if err != nil {
			return nil, err
		}
		delete(r, "rank")
		delete(r, "typeColor")
		if res.PageID != "" {
			r["url"] = env.link(pagePath(res.SpaceKey, res.PageID))
		} else if res.ItemKey != "" {
			r["url"] = env.link(itemPath(res.ItemKey))
		}
		list = append(list, r)
	}
	return map[string]any{"results": prune(list)}, nil
}

func getPage(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("id", a.ID); err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var view views.PageView
	if err := env.read(func(db identity.DB) error {
		acc, err := views.OpenPage(ctx, db, p, a.ID)
		if err != nil {
			return err
		}
		view, err = views.Page(ctx, db, p, a.ID, acc)
		return err
	}); err != nil {
		return nil, err
	}
	pg, err := asMap(view)
	if err != nil {
		return nil, err
	}
	out := pick(pg, "id", "title", "spaceKey", "version", "updatedAt", "labels", "properties", "restricted")
	out["text"] = docText(pg["body"])
	if crumbs, ok := pg["ancestors"].([]any); ok && len(crumbs) > 0 {
		out["ancestors"] = crumbs
	}
	if ap, ok := pg["approval"].(map[string]any); ok {
		if req, _ := ap["required"].(bool); req {
			appr := map[string]any{"required": true}
			if d, ok := ap["draft"].(map[string]any); ok {
				appr["draft"] = pick(d, "title", "authorName", "state", "submittedAt", "decidedByName", "decisionComment")
			}
			out["approval"] = appr
		}
	}
	spaceKey, _ := pg["spaceKey"].(string)
	out["url"] = env.link(pagePath(spaceKey, a.ID))
	return prune(out), nil
}

func getItem(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Key string `json:"key"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("key", a.Key); err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var view views.ItemView
	if err := env.read(func(db identity.DB) error {
		o, err := items.As(p).Open(ctx, db, strings.TrimSpace(a.Key))
		if err != nil {
			return err
		}
		view, err = views.Item(ctx, db, p, o.Item.ID, o.Role)
		return err
	}); err != nil {
		return nil, err
	}
	v, err := asMap(view)
	if err != nil {
		return nil, err
	}
	it, _ := v["item"].(map[string]any)
	out := slimItem(it)
	out["description"] = docText(it["description"])
	out["url"] = env.link(itemPath(a.Key))
	if typ, ok := v["type"].(map[string]any); ok {
		if fields, ok := typ["fields"].([]any); ok && len(fields) > 0 {
			defs := []map[string]any{}
			for _, f := range fields {
				if m, ok := f.(map[string]any); ok {
					defs = append(defs, pick(m, "key", "name", "type", "options"))
				}
			}
			out["fieldDefinitions"] = defs
		}
	}
	var next []string
	if trs, ok := v["transitions"].([]any); ok {
		for _, t := range trs {
			if m, ok := t.(map[string]any); ok {
				if n, _ := m["name"].(string); n != "" {
					next = append(next, n)
				}
			}
		}
	}
	out["canMoveTo"] = next
	out["canEdit"] = v["canEdit"]
	for _, k := range []string{"links", "controls", "externalLinks", "risk"} {
		out[k] = v[k]
	}
	if ch, ok := v["children"].([]any); ok && len(ch) > 0 {
		kids := []map[string]any{}
		for _, c := range ch {
			if m, ok := c.(map[string]any); ok {
				kids = append(kids, pick(m, "key", "title", "typeName", "statusName"))
			}
		}
		out["children"] = kids
	}
	return prune(out), nil
}

func countItems(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Query   string `json:"query"`
		Space   string `json:"space"`
		By      string `json:"by"`
		Split   string `json:"split"`
		Measure string `json:"measure"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var out items.Stats
	if err := env.read(func(db identity.DB) error {
		q, err := itemsQuery(ctx, db, p, a.Query, a.Space)
		if err != nil {
			return err
		}
		out, err = items.As(p).Stats(ctx, db, q, items.StatsRequest{By: a.By, Split: a.Split, Measure: a.Measure})
		return err
	}); err != nil {
		return nil, err
	}
	return asMap(out)
}

// itemsQuery is the item query text in the space with key (all spaces
// when empty) that p can see.
func itemsQuery(ctx context.Context, db identity.DB, p auth.Principal, text, space string) (items.Query, error) {
	q := items.Query{Text: text}
	if space != "" {
		id, err := visibleSpace(ctx, db, p, space)
		if err != nil {
			return q, err
		}
		q.SpaceID = id
	}
	return q, nil
}

func queryItems(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Query string `json:"query"`
		Space string `json:"space"`
		Limit int    `json:"limit"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var found []items.Item
	var truncated bool
	if err := env.read(func(db identity.DB) error {
		q, err := itemsQuery(ctx, db, p, a.Query, a.Space)
		if err != nil {
			return err
		}
		q.Limit = clamp(a.Limit, 50, 200)
		found, truncated, err = items.As(p).List(ctx, db, q)
		return err
	}); err != nil {
		return nil, err
	}
	list := make([]map[string]any, 0, len(found))
	for _, it := range found {
		m, err := asMap(it)
		if err != nil {
			return nil, err
		}
		list = append(list, prune(slimItem(m)))
	}
	return map[string]any{"items": list, "truncated": truncated}, nil
}

func listRisks(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Space         string `json:"space"`
		IncludeClosed bool   `json:"includeClosed"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var rows any
	if err := env.read(func(db identity.DB) error {
		f := risks.Filter{Open: !a.IncludeClosed}
		if strings.TrimSpace(a.Space) != "" {
			s, err := spaces.As(p).Open(ctx, db, strings.TrimSpace(a.Space))
			if err != nil {
				return err
			}
			f.SpaceID = s.ID
		}
		m, err := risks.GetMatrix(ctx, db)
		if err != nil {
			return err
		}
		rows, err = risks.Register(ctx, db, m, p, f)
		return err
	}); err != nil {
		return nil, err
	}
	var out struct {
		Risks []map[string]any `json:"risks"`
	}
	if err := json.Unmarshal(mustJSON(map[string]any{"risks": rows}), &out); err != nil {
		return nil, err
	}
	if out.Risks == nil {
		out.Risks = []map[string]any{}
	}
	for _, r := range out.Risks {
		delete(r, "itemId")
		if key, _ := r["key"].(string); key != "" {
			r["url"] = env.link(itemPath(key))
		}
	}
	return map[string]any{"risks": prune(out.Risks)}, nil
}

func listControls(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Space string `json:"space"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("space", a.Space); err != nil {
		return nil, err
	}
	list, _, err := spaceControls(ctx, env, a.Space)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(list))
	for _, c := range list {
		m, err := asMap(c)
		if err != nil {
			return nil, err
		}
		delete(m, "spaceId")
		out = append(out, m)
	}
	return map[string]any{"controls": prune(out)}, nil
}

type itemArgs struct {
	Space       string                     `json:"space"`
	Key         string                     `json:"key"`
	Type        string                     `json:"type"`
	Title       *string                    `json:"title"`
	Description *string                    `json:"description"`
	Status      string                     `json:"status"`
	Assignee    *string                    `json:"assignee"`
	Priority    *string                    `json:"priority"`
	Labels      []string                   `json:"labels"`
	StartDate   *string                    `json:"startDate"`
	DueDate     *string                    `json:"dueDate"`
	Parent      *string                    `json:"parent"`
	Fields      map[string]json.RawMessage `json:"fields"`
}

func createItem(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a itemArgs
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	for name, v := range map[string]string{"space": a.Space, "type": a.Type, "title": deref(a.Title)} {
		if err := required(name, v); err != nil {
			return nil, err
		}
	}
	if len(a.Fields) > 0 {
		var typ items.ItemType
		if err := env.tx(ctx, func(tx pgx.Tx) error {
			s, err := spaces.GetByKey(ctx, tx, strings.TrimSpace(a.Space))
			if err != nil {
				return err
			}
			typ, err = items.GetType(ctx, tx, s.ID, a.Type)
			return err
		}); err == nil {
			if err := resolveUserFields(ctx, env, typ.Fields, a.Fields); err != nil {
				return nil, err
			}
		}
	}
	body := map[string]any{"type": a.Type, "title": *a.Title, "status": a.Status, "labels": a.Labels, "fields": a.Fields}
	if a.Description != nil && strings.TrimSpace(*a.Description) != "" {
		body["description"] = pages.DocFromMarkdown(*a.Description, "")
	}
	if a.Assignee != nil && *a.Assignee != "" {
		id, err := resolveUser(ctx, env, *a.Assignee)
		if err != nil {
			return nil, err
		}
		body["assigneeId"] = id
	}
	if a.Priority != nil {
		body["priority"] = *a.Priority
	}
	for k, v := range map[string]*string{"startDate": a.StartDate, "dueDate": a.DueDate, "parent": a.Parent} {
		if v != nil && *v != "" {
			body[k] = *v
		}
	}
	var n items.New
	if err := json.Unmarshal(mustJSON(body), &n); err != nil {
		return nil, argErr("invalid arguments: %v", err)
	}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var it items.Item
	err = env.tx(ctx, func(tx pgx.Tx) error {
		s, err := spaces.GetByKey(ctx, tx, strings.TrimSpace(a.Space))
		if err != nil {
			return err
		}
		it, err = items.As(p).Create(ctx, tx, s.ID, n)
		return err
	})
	if err != nil {
		return nil, err
	}
	m, err := asMap(it)
	if err != nil {
		return nil, err
	}
	return itemResult(env, m), nil
}

func updateItem(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a itemArgs
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("key", a.Key); err != nil {
		return nil, err
	}
	patch := map[string]any{}
	if a.Title != nil {
		patch["title"] = *a.Title
	}
	if a.Description != nil {
		if strings.TrimSpace(*a.Description) == "" {
			patch["description"] = nil
		} else {
			patch["description"] = pages.DocFromMarkdown(*a.Description, "")
		}
	}
	if a.Assignee != nil {
		if *a.Assignee == "" {
			patch["assigneeId"] = nil
		} else {
			id, err := resolveUser(ctx, env, *a.Assignee)
			if err != nil {
				return nil, err
			}
			patch["assigneeId"] = id
		}
	}
	if a.Priority != nil {
		patch["priority"] = *a.Priority
	}
	if a.Labels != nil {
		patch["labels"] = a.Labels
	}
	for k, v := range map[string]*string{"startDate": a.StartDate, "dueDate": a.DueDate, "parent": a.Parent} {
		if v != nil {
			if *v == "" {
				patch[k] = nil
			} else {
				patch[k] = *v
			}
		}
	}
	if len(a.Fields) > 0 {
		typ, err := withItem(ctx, env, a.Key, func(tx pgx.Tx, o items.Opened) (items.ItemType, error) {
			return items.GetType(ctx, tx, o.Item.SpaceID, o.Item.TypeID)
		})
		if err != nil {
			return nil, err
		}
		if err := resolveUserFields(ctx, env, typ.Fields, a.Fields); err != nil {
			return nil, err
		}
		patch["fields"] = a.Fields
	}
	if len(patch) == 0 {
		return nil, argErr("nothing to change: pass at least one field")
	}
	it, err := withItem(ctx, env, a.Key, func(tx pgx.Tx, o items.Opened) (items.Item, error) {
		return o.Update(ctx, tx, items.Patch(raw(patch)))
	})
	if err != nil {
		return nil, err
	}
	m, err := asMap(it)
	if err != nil {
		return nil, err
	}
	return itemResult(env, m), nil
}

func transitionItem(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Key    string `json:"key"`
		Status string `json:"status"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("key", a.Key); err != nil {
		return nil, err
	}
	if err := required("status", a.Status); err != nil {
		return nil, err
	}
	it, err := withItem(ctx, env, a.Key, func(tx pgx.Tx, o items.Opened) (items.Item, error) {
		return o.Move(ctx, tx, a.Status)
	})
	if err != nil {
		return nil, err
	}
	m, err := asMap(it)
	if err != nil {
		return nil, err
	}
	return itemResult(env, m), nil
}

func addComment(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Key    string `json:"key"`
		PageID string `json:"pageId"`
		Body   string `json:"body"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("body", a.Body); err != nil {
		return nil, err
	}
	if (a.Key == "") == (a.PageID == "") {
		return nil, argErr("pass either key (an item) or pageId (a page)")
	}
	body := map[string]any{"body": pages.DocFromMarkdown(a.Body, "")}
	var c map[string]any
	if a.Key != "" {
		cm, err := withItem(ctx, env, a.Key, func(tx pgx.Tx, o items.Opened) (items.Comment, error) {
			return o.Comment(ctx, tx, mustJSON(body["body"]))
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"commented": true, "id": cm.ID, "url": env.link(itemPath(a.Key))}, nil
	}
	var pg struct {
		SpaceKey string `json:"spaceKey"`
	}
	if err := env.call(ctx, http.MethodPost, "/pages/"+esc(a.PageID)+"/comments", body, &c); err != nil {
		return nil, err
	}
	if env.BaseURL != "" {
		_ = env.call(ctx, http.MethodGet, "/pages/"+esc(a.PageID), nil, &pg)
	}
	return map[string]any{"commented": true, "id": c["id"], "url": env.link(pagePath(pg.SpaceKey, a.PageID))}, nil
}

func linkItems(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Key    string `json:"key"`
		Type   string `json:"type"`
		Target string `json:"target"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	for name, v := range map[string]string{"key": a.Key, "type": a.Type, "target": a.Target} {
		if err := required(name, v); err != nil {
			return nil, err
		}
	}
	if _, err := withItem(ctx, env, a.Key, func(tx pgx.Tx, o items.Opened) (string, error) {
		return o.Link(ctx, tx, a.Type, a.Target)
	}); err != nil {
		return nil, err
	}
	return map[string]any{"linked": true, "key": a.Key, "type": a.Type, "target": a.Target, "url": env.link(itemPath(a.Key))}, nil
}

func createPage(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Space    string `json:"space"`
		Title    string `json:"title"`
		Body     string `json:"body"`
		ParentID string `json:"parentId"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	for name, v := range map[string]string{"space": a.Space, "title": a.Title} {
		if err := required(name, v); err != nil {
			return nil, err
		}
	}
	space := strings.TrimSpace(a.Space)
	body := map[string]any{"title": a.Title, "body": pages.DocFromMarkdown(a.Body, space)}
	if p := strings.TrimSpace(a.ParentID); p != "" {
		body["parentId"] = p
	}
	var pg struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Version int    `json:"version"`
	}
	if err := env.call(ctx, http.MethodPost, "/spaces/"+esc(space)+"/pages", body, &pg); err != nil {
		return nil, err
	}
	return map[string]any{"created": true, "id": pg.ID, "title": pg.Title, "version": pg.Version, "url": env.link(pagePath(strings.ToUpper(space), pg.ID))}, nil
}

func updatePage(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		ID    string  `json:"id"`
		Title *string `json:"title"`
		Body  *string `json:"body"`
		Mode  string  `json:"mode"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("id", a.ID); err != nil {
		return nil, err
	}
	if a.Title == nil && a.Body == nil {
		return nil, argErr("pass title, body or both")
	}
	if a.Mode != "" && a.Mode != "replace" && a.Mode != "append" {
		return nil, argErr("mode must be replace or append")
	}
	var pg struct {
		Title    string          `json:"title"`
		Version  int             `json:"version"`
		Body     json.RawMessage `json:"body"`
		SpaceKey string          `json:"spaceKey"`
		CanEdit  bool            `json:"canEdit"`
	}
	if err := env.call(ctx, http.MethodGet, "/pages/"+esc(a.ID), nil, &pg); err != nil {
		return nil, err
	}
	if !pg.CanEdit {
		return nil, &Error{Status: http.StatusForbidden, Code: "forbidden", Message: "you cannot edit this page"}
	}
	edit := map[string]any{"title": pg.Title, "body": pg.Body, "baseVersion": pg.Version}
	if a.Title != nil {
		edit["title"] = *a.Title
	}
	if a.Body != nil {
		doc := pages.DocFromMarkdown(*a.Body, pg.SpaceKey)
		if a.Mode == "append" {
			merged, err := appendDoc(pg.Body, doc)
			if err != nil {
				return nil, err
			}
			doc = merged
		}
		edit["body"] = doc
	}
	var out struct {
		Version  int `json:"version"`
		Approval struct {
			Required bool `json:"required"`
			Draft    *struct {
				State string `json:"state"`
			} `json:"draft"`
		} `json:"approval"`
	}
	if err := env.call(ctx, http.MethodPut, "/pages/"+esc(a.ID), edit, &out); err != nil {
		return nil, err
	}
	res := map[string]any{"id": a.ID, "url": env.link(pagePath(pg.SpaceKey, a.ID))}
	if out.Approval.Required {
		res["submittedForApproval"] = true
		res["note"] = "The page requires approval, so the change waits as a draft until an approver accepts it."
	} else {
		res["updated"] = true
		res["version"] = out.Version
	}
	return res, nil
}

// appendDoc adds the blocks of extra to the end of the page document doc.
func appendDoc(doc, extra json.RawMessage) (json.RawMessage, error) {
	var base, add struct {
		Type    string            `json:"type"`
		Content []json.RawMessage `json:"content"`
	}
	if len(doc) > 0 && string(doc) != "null" {
		if err := json.Unmarshal(doc, &base); err != nil {
			return nil, fmt.Errorf("page body: %w", err)
		}
	}
	if err := json.Unmarshal(extra, &add); err != nil {
		return nil, err
	}
	base.Type = "doc"
	base.Content = append(base.Content, add.Content...)
	return json.Marshal(base)
}

// itemResult turns the item a write returned into a short confirmation.
// Writes return either the item or an item view ({"item": ...}).
func itemResult(env Env, v map[string]any) map[string]any {
	if inner, ok := v["item"].(map[string]any); ok {
		v = inner
	}
	out := pick(v, "key", "title", "typeName", "statusName", "version")
	if key, _ := v["key"].(string); key != "" {
		out["url"] = env.link(itemPath(key))
	}
	return prune(out)
}

// resolveUser finds a user id from "me", an email address or a name.
func resolveUser(ctx context.Context, env Env, who string) (string, error) {
	who = strings.TrimSpace(who)
	if strings.EqualFold(who, "me") {
		var me struct {
			User struct {
				ID string `json:"id"`
			} `json:"user"`
		}
		if err := env.call(ctx, http.MethodGet, "/me", nil, &me); err != nil {
			return "", err
		}
		return me.User.ID, nil
	}
	var out struct {
		Users []struct {
			ID          string `json:"id"`
			Email       string `json:"email"`
			DisplayName string `json:"displayName"`
		} `json:"users"`
	}
	if err := env.call(ctx, http.MethodGet, "/users?"+url.Values{"q": {who}}.Encode(), nil, &out); err != nil {
		return "", err
	}
	for _, u := range out.Users {
		if strings.EqualFold(u.Email, who) || strings.EqualFold(u.DisplayName, who) {
			return u.ID, nil
		}
	}
	if len(out.Users) == 1 {
		return out.Users[0].ID, nil
	}
	if len(out.Users) == 0 {
		return "", argErr("no user matches %q", who)
	}
	return "", argErr("%q matches %d users; use an email address", who, len(out.Users))
}

var userIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// resolveUserFields lets user-type custom fields take "me", an email
// address or a name, like the assignee, by replacing them with user ids.
func resolveUserFields(ctx context.Context, env Env, defs []items.FieldDef, fields map[string]json.RawMessage) error {
	for _, d := range defs {
		raw, ok := fields[d.Key]
		if d.Type != "user" || !ok {
			continue
		}
		var who string
		if json.Unmarshal(raw, &who) != nil {
			continue
		}
		who = strings.TrimSpace(who)
		if who == "" || userIDPattern.MatchString(who) {
			continue
		}
		id, err := resolveUser(ctx, env, who)
		if err != nil {
			return argErr("%s: %v", d.Name, err)
		}
		fields[d.Key] = mustJSON(id)
	}
	return nil
}

// slimItem keeps the fields of an item that are useful to a model.
func slimItem(it map[string]any) map[string]any {
	out := pick(it, "key", "spaceKey", "typeKey", "typeName", "statusName", "statusCategory", "title", "priority", "labels",
		"startDate", "dueDate", "estimate", "fields", "score", "parentKey", "parentTitle", "promotedToKey", "version", "createdAt", "updatedAt", "resolvedAt")
	for _, k := range []string{"assignee", "reporter"} {
		if u, ok := it[k].(map[string]any); ok {
			out[k] = pick(u, "displayName", "email")
		}
	}
	return out
}

// docText returns the plain text of a rich text document.
func docText(v any) string {
	if v == nil {
		return ""
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	_, text, err := pages.ParseBody(raw)
	if err != nil {
		return ""
	}
	return text
}

func itemPath(key string) string {
	space, _, _ := strings.Cut(key, "-")
	return fmt.Sprintf("/spaces/%s/items/%s", url.PathEscape(space), url.PathEscape(key))
}

func pagePath(spaceKey, id string) string {
	return fmt.Sprintf("/spaces/%s/pages/%s", url.PathEscape(spaceKey), url.PathEscape(id))
}

func pick(m map[string]any, keys ...string) map[string]any {
	out := map[string]any{}
	for _, k := range keys {
		if v, ok := m[k]; ok {
			out[k] = v
		}
	}
	return out
}

// prune drops null values, empty strings, empty lists and empty objects, so
// results stay short.
func prune[T any](v T) T {
	pruneValue(any(v))
	return v
}

func pruneValue(v any) {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			pruneValue(x)
			if empty(x) {
				delete(t, k)
			}
		}
	case []map[string]any:
		for _, m := range t {
			pruneValue(m)
		}
	case []any:
		for _, x := range t {
			pruneValue(x)
		}
	}
}

func empty(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	case []any:
		return len(t) == 0
	case []string:
		return len(t) == 0
	case []map[string]any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}

func clamp(n, def, maximum int) int {
	if n <= 0 {
		return def
	}
	return min(n, maximum)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// withItem opens the item with the given key as the user in ctx and runs f
// on it in a transaction.
func withItem[T any](ctx context.Context, env Env, key string, f func(pgx.Tx, items.Opened) (T, error)) (T, error) {
	var out T
	p, err := principal(ctx)
	if err != nil {
		return out, err
	}
	err = env.tx(ctx, func(tx pgx.Tx) error {
		o, err := items.As(p).Open(ctx, tx, strings.TrimSpace(key))
		if err != nil {
			return err
		}
		out, err = f(tx, o)
		return err
	})
	return out, err
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
