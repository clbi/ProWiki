package importer_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/importer"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/spacetypes"
	"github.com/clbi/prowiki/internal/testdb"
)

var ctx = audit.WithActor(context.Background(), audit.SystemActor)

func adfText(s string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"type": "doc", "version": 1, "content": []any{
		map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": s}}}}})
	return b
}

func issue(key, typ, status, cat, summary string, extra map[string]any) map[string]any {
	f := map[string]any{"summary": summary, "issuetype": map[string]any{"name": typ, "subtask": typ == "Sub-task"},
		"status": map[string]any{"name": status, "statusCategory": map[string]any{"key": cat}}, "priority": map[string]any{"name": "High"},
		"labels": []string{"Team A", "backend"}, "created": "2024-01-31T09:15:00.000+0100", "description": adfText("About " + key),
		"comment": map[string]any{"comments": []any{}, "total": 0}}
	for k, v := range extra {
		f[k] = v
	}
	return map[string]any{"id": key, "key": key, "fields": f}
}

func fakeAtlassian(t *testing.T) *httptest.Server {
	write := func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
	ada := map[string]any{"accountId": "acc-ada", "displayName": "Ada Lovelace"}
	ghost := map[string]any{"accountId": "acc-ghost", "displayName": "Grace Ghost"}
	page1 := []any{
		issue("ABC-1", "Epic", "In Progress", "indeterminate", "Checkout", nil),
		issue("ABC-2", "Story", "Done", "done", "Pay by card", map[string]any{"parent": map[string]any{"key": "ABC-1"}, "assignee": ada,
			"duedate": "2024-03-01", "description": json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[
				{"type":"text","text":"ask "},{"type":"mention","attrs":{"id":"acc-ada","text":"@Ada"}}]}]}`)}),
	}
	page2 := []any{
		issue("ABC-3", "Bug", "Weird state", "new", "Card declined", map[string]any{"reporter": ghost,
			"issuelinks": []any{map[string]any{"type": map[string]any{"name": "Blocks"}, "outwardIssue": map[string]any{"key": "ABC-2"}}},
			"comment":    map[string]any{"total": 2, "comments": []any{}}}),
		issue("ABC-4", "Spike", "To Do", "new", "Try wallets", nil),
	}
	pageID := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "me@example.com" || p != "tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/rest/api/3/project/ABC":
			write(w, map[string]any{"id": "10", "key": "ABC", "name": "Payments"})
		case "/rest/api/3/search/jql":
			if r.URL.Query().Get("jql") != `project = "ABC" ORDER BY created ASC` {
				t.Errorf("jql %q", r.URL.Query().Get("jql"))
			}
			if r.URL.Query().Get("nextPageToken") == "" {
				write(w, map[string]any{"issues": page1, "nextPageToken": "p2", "isLast": false})
			} else {
				write(w, map[string]any{"issues": page2, "isLast": true})
			}
		case "/rest/api/3/issue/ABC-3/comment":
			write(w, map[string]any{"total": 2, "comments": []any{
				map[string]any{"id": "1", "author": ada, "body": adfText("Looking"), "created": "2024-02-01T10:00:00.000+0000"},
				map[string]any{"id": "2", "author": ghost, "body": adfText("Fixed?"), "created": "2024-02-02T10:00:00.000+0000"},
			}})
		case "/rest/api/3/user", "/wiki/rest/api/user":
			if r.URL.Query().Get("accountId") == "acc-ada" {
				write(w, ada)
			} else {
				w.WriteHeader(http.StatusNotFound)
			}
		case "/wiki/api/v2/spaces":
			write(w, map[string]any{"results": []any{map[string]any{"id": "77", "key": "DOCS", "name": "Docs", "homepageId": "1"}}})
		case "/wiki/api/v2/spaces/77/pages":
			body := func(s string) map[string]any {
				return map[string]any{"atlas_doc_format": map[string]any{"value": string(adfText(s))}}
			}
			if r.URL.Query().Get("cursor") == "" {
				if r.URL.Query().Get("body-format") != "atlas_doc_format" {
					t.Errorf("body format %q", r.URL.RawQuery)
				}
				write(w, map[string]any{"results": []any{
					map[string]any{"id": "3", "title": "Runbook", "parentId": "2", "position": 0, "authorId": "acc-ada", "body": body("steps")},
					map[string]any{"id": "1", "title": "Docs home", "createdAt": "2023-05-01T08:00:00Z", "body": body("welcome")},
				}, "_links": map[string]any{"next": "/wiki/api/v2/spaces/77/pages?cursor=abc"}})
				return
			}
			pageID++
			write(w, map[string]any{"results": []any{
				map[string]any{"id": "2", "title": "Operations", "parentId": "1", "position": 1, "body": body("ops")},
				map[string]any{"id": "4", "title": "Architecture", "parentId": "1", "position": 0,
					"body": map[string]any{"atlas_doc_format": map[string]any{"value": `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"mention","attrs":{"id":"acc-ada"}}]}]}`}}},
			}, "_links": map[string]any{}})
		default:
			t.Errorf("unexpected %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestImport(t *testing.T) {
	pool := testdb.New(t)
	me, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: "me", Email: "me@x.se", Name: "Importer"}, identity.LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ada, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: "ada", Email: "ada@x.se", Name: "Ada Lovelace"}, identity.LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sp, err := spaces.Create(ctx, pool, me.ID, spaces.New{Key: "PAY", Name: "Payments", Type: "product"})
	if err != nil {
		t.Fatal(err)
	}
	if err := spacetypes.SeedItems(ctx, pool, sp); err != nil {
		t.Fatal(err)
	}
	srv := fakeAtlassian(t)
	svc := &importer.Service{Pool: pool, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), AllowPrivate: true, HTTP: srv.Client()}
	req := importer.Request{Source: "jira", Site: srv.URL + "/", Email: "me@example.com", Token: "tok", Key: "abc", SpaceID: sp.ID}

	bad := req
	bad.Token = "nope"
	if _, err := svc.Start(ctx, bad, me.ID); !errors.Is(err, identity.ErrInvalid) || !strings.Contains(err.Error(), "token") {
		t.Fatalf("bad token: %v", err)
	}
	bad = req
	bad.Site = "ftp://x"
	if _, err := svc.Start(ctx, bad, me.ID); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("bad site: %v", err)
	}

	im, err := svc.Start(ctx, req, me.ID)
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	im, err = importer.Get(ctx, pool, im.ID)
	if err != nil || im.Status != "done" || im.Created != 4 || im.ExternalKey != "ABC" {
		t.Fatalf("import %+v %v", im, err)
	}
	if !strings.Contains(strings.Join(im.Warnings, "\n"), `"Spike"`) {
		t.Errorf("warnings %v", im.Warnings)
	}
	byTitle := map[string]items.Item{}
	rows, _ := pool.Query(ctx, `SELECT id FROM items WHERE space_id = $1`, sp.ID)
	var ids []string
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		it, err := items.Get(ctx, pool, id)
		if err != nil {
			t.Fatal(err)
		}
		byTitle[it.Title] = it
	}
	story := byTitle["Pay by card"]
	if story.TypeKey != "story" || story.StatusName != "Done" || story.Assignee == nil || story.Assignee.ID != ada.ID ||
		story.ParentKey == nil || *story.ParentKey != byTitle["Checkout"].Key || story.Priority != "high" ||
		story.DueDate == nil || *story.DueDate != "2024-03-01" || !strings.Contains(string(story.Description), `"mention"`) {
		t.Errorf("story %+v", story)
	}
	if byTitle["Checkout"].TypeKey != "epic" || byTitle["Checkout"].StatusCategory != "in_progress" {
		t.Errorf("epic %+v", byTitle["Checkout"])
	}
	bug := byTitle["Card declined"]
	if bug.TypeKey != "bug" || bug.StatusCategory != "todo" || strings.Join(bug.Labels, ",") != "backend,team-a" {
		t.Errorf("bug %+v", bug)
	}
	if byTitle["Try wallets"].TypeKey != "spike" {
		t.Errorf("spike %+v", byTitle["Try wallets"])
	}
	links, _ := items.Links(ctx, pool, bug.ID, "true", nil)
	if len(links) != 1 || links[0].Type != "blocks" || links[0].ItemID != story.ID {
		t.Errorf("links %+v", links)
	}
	comments, _ := items.Comments(ctx, pool, bug.ID)
	if len(comments) != 2 || comments[0].Author == nil || comments[0].Author.ID != ada.ID ||
		comments[1].Author.ID != me.ID || !strings.Contains(string(comments[1].Body), "Grace Ghost wrote on 2024-02-02") {
		t.Errorf("comments %+v", comments)
	}
	var notified int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&notified)
	if notified != 0 {
		t.Errorf("%d notifications sent during import", notified)
	}

	// A second run adds nothing.
	im2, err := svc.Start(ctx, req, me.ID)
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	im2, _ = importer.Get(ctx, pool, im2.ID)
	if im2.Status != "done" || im2.Created != 0 || im2.Skipped != 4 {
		t.Fatalf("rerun %+v", im2)
	}

	// Confluence.
	creq := importer.Request{Source: "confluence", Site: srv.URL, Email: "me@example.com", Token: "tok", Key: "docs", SpaceID: sp.ID}
	ci, err := svc.Start(ctx, creq, me.ID)
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	ci, _ = importer.Get(ctx, pool, ci.ID)
	if ci.Status != "done" || ci.Created != 4 {
		t.Fatalf("confluence %+v", ci)
	}
	type pg struct{ title, parent, author, body string }
	got := map[string]pg{}
	prow, _ := pool.Query(ctx, `SELECT p.title, coalesce(pp.title, ''), p.created_by::text, p.body::text FROM pages p
		LEFT JOIN pages pp ON pp.id = p.parent_id WHERE p.space_id = $1 ORDER BY p.position`, sp.ID)
	for prow.Next() {
		var p pg
		_ = prow.Scan(&p.title, &p.parent, &p.author, &p.body)
		got[p.title] = p
	}
	prow.Close()
	if got["Docs home"].parent != "" || got["Operations"].parent != "Docs home" || got["Runbook"].parent != "Operations" ||
		got["Runbook"].author != ada.ID || !strings.Contains(got["Architecture"].body, ada.ID) {
		t.Errorf("pages %+v", got)
	}
	var archPos, opsPos int
	_ = pool.QueryRow(ctx, `SELECT (SELECT position FROM pages WHERE title = 'Architecture'), (SELECT position FROM pages WHERE title = 'Operations')`).Scan(&archPos, &opsPos)
	if archPos >= opsPos {
		t.Errorf("order: architecture %d, operations %d", archPos, opsPos)
	}
	list, err := importer.List(ctx, pool)
	if err != nil || len(list) != 3 {
		t.Fatalf("list %d %v", len(list), err)
	}
}
