package importer_test

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/importer"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/spacetypes"
	"github.com/clbi/prowiki/internal/testdb"
)

func fakeDataCenter(t *testing.T) *httptest.Server {
	write := func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
	ada := map[string]any{"name": "ada", "key": "JIRAUSER1", "displayName": "Ada Lovelace", "emailAddress": "ada@x.se"}
	dcIssue := func(key, typ, cat, summary string, extra map[string]any) map[string]any {
		f := map[string]any{"summary": summary, "issuetype": map[string]any{"name": typ}, "status": map[string]any{"name": "Open",
			"statusCategory": map[string]any{"key": cat}}, "created": "2020-05-01T10:00:00.000+0200",
			"description": "h2. About\nSee *" + key + "* and ask [~ada].", "comment": map[string]any{"total": 1, "comments": []any{
				map[string]any{"id": "9", "author": ada, "body": "Looks good {{ok}}", "created": "2020-05-02T10:00:00.000+0200"}}}}
		for k, v := range extra {
			f[k] = v
		}
		return map[string]any{"id": key, "key": key, "fields": f}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer pat" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		q := r.URL.Query()
		switch r.URL.Path {
		case "/jira/rest/api/2/project/OPS":
			write(w, map[string]any{"id": "1", "key": "OPS", "name": "Operations"})
		case "/jira/rest/api/2/field":
			write(w, []any{map[string]any{"id": "summary", "name": "Summary"}, map[string]any{"id": "customfield_10008", "name": "Epic Link", "custom": true}})
		case "/jira/rest/api/2/search":
			if !strings.Contains(q.Get("fields"), "customfield_10008") {
				t.Errorf("fields %q", q.Get("fields"))
			}
			if q.Get("startAt") == "0" {
				write(w, map[string]any{"total": 2, "issues": []any{dcIssue("OPS-1", "Epic", "indeterminate", "Platform", nil)}})
			} else {
				write(w, map[string]any{"total": 2, "issues": []any{dcIssue("OPS-2", "Story", "new", "Patch hosts",
					map[string]any{"customfield_10008": "OPS-1", "assignee": ada})}})
			}
		case "/jira/rest/api/2/user":
			if q.Get("username") == "ada" {
				write(w, ada)
			} else {
				w.WriteHeader(http.StatusNotFound)
			}
		case "/confluence/rest/api/space/KB":
			write(w, map[string]any{"id": 98306, "key": "KB", "name": "Knowledge base"})
		case "/confluence/rest/api/content":
			if q.Get("spaceKey") != "KB" || !strings.Contains(q.Get("expand"), "body.storage") {
				t.Errorf("content query %q", r.URL.RawQuery)
			}
			creator := map[string]any{"type": "known", "username": "ada", "userKey": "8a7f", "displayName": "Ada Lovelace"}
			write(w, map[string]any{"size": 2, "results": []any{
				map[string]any{"id": "200", "title": "How-to", "ancestors": []any{map[string]any{"id": "100"}},
					"history":    map[string]any{"createdBy": creator, "createdDate": "2019-03-01T08:00:00.000+01:00"},
					"extensions": map[string]any{"position": "none"},
					"body": map[string]any{"storage": map[string]any{"value": `<p>Ask <ac:link><ri:user ri:userkey="8a7f" /></ac:link></p>` +
						`<ac:structured-macro ac:name="code"><ac:plain-text-body><![CDATA[kubectl get pods]]></ac:plain-text-body></ac:structured-macro>`}}},
				map[string]any{"id": "100", "title": "KB home", "ancestors": []any{}, "history": map[string]any{"createdDate": "2019-01-01T08:00:00.000+01:00"},
					"body": map[string]any{"storage": map[string]any{"value": "<h1>Welcome</h1>"}}},
			}})
		default:
			t.Errorf("unexpected %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestImportDataCenter(t *testing.T) {
	pool := testdb.New(t)
	me, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: "me", Email: "me@x.se", Name: "Importer"}, identity.LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ada, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: "ada", Email: "ada@x.se", Name: "Ada Lovelace"}, identity.LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sp, err := spaces.Create(ctx, pool, me.ID, spaces.New{Key: "OPS", Name: "Ops", Type: "product"})
	if err != nil {
		t.Fatal(err)
	}
	if err := spacetypes.SeedItems(ctx, pool, sp); err != nil {
		t.Fatal(err)
	}
	srv := fakeDataCenter(t)
	svc := &importer.Service{Pool: pool, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), AllowPrivate: true, HTTP: srv.Client()}
	req := importer.Request{Source: "jira", Edition: "datacenter", Site: srv.URL + "/jira/", Token: "pat", Key: "ops", SpaceID: sp.ID}

	bad := req
	bad.Token = ""
	if _, err := svc.Start(ctx, bad, me.ID); !errors.Is(err, identity.ErrInvalid) || !strings.Contains(err.Error(), "personal access token") {
		t.Fatalf("no token: %v", err)
	}
	im, err := svc.Start(ctx, req, me.ID)
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	im, _ = importer.Get(ctx, pool, im.ID)
	if im.Status != "done" || im.Created != 2 || im.Site != srv.URL+"/jira" {
		t.Fatalf("import %+v", im)
	}
	var storyID string
	if err := pool.QueryRow(ctx, `SELECT id FROM items WHERE space_id = $1 AND title = 'Patch hosts'`, sp.ID).Scan(&storyID); err != nil {
		t.Fatal(err)
	}
	story, _ := items.Get(ctx, pool, storyID)
	desc := string(story.Description)
	if story.ParentKey == nil || story.Assignee == nil || story.Assignee.ID != ada.ID || !strings.Contains(desc, `"heading"`) ||
		!strings.Contains(desc, `"bold"`) || !strings.Contains(desc, ada.ID) {
		t.Errorf("story %+v %s", story, desc)
	}
	comments, _ := items.Comments(ctx, pool, storyID)
	if len(comments) != 1 || comments[0].Author == nil || comments[0].Author.ID != ada.ID || !strings.Contains(string(comments[0].Body), `"code"`) {
		t.Errorf("comments %+v", comments)
	}

	creq := importer.Request{Source: "confluence", Edition: "datacenter", Site: srv.URL + "/confluence", Token: "pat", Key: "KB", SpaceID: sp.ID}
	ci, err := svc.Start(ctx, creq, me.ID)
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	ci, _ = importer.Get(ctx, pool, ci.ID)
	if ci.Status != "done" || ci.Created != 2 {
		t.Fatalf("confluence %+v", ci)
	}
	var parent, author, body string
	if err := pool.QueryRow(ctx, `SELECT pp.title, p.created_by::text, p.body::text FROM pages p JOIN pages pp ON pp.id = p.parent_id
		WHERE p.title = 'How-to'`).Scan(&parent, &author, &body); err != nil {
		t.Fatal(err)
	}
	if parent != "KB home" || author != ada.ID || !strings.Contains(body, "kubectl get pods") || !strings.Contains(body, ada.ID) {
		t.Errorf("page parent=%q author=%q body=%s", parent, author, body)
	}
	var url string
	_ = pool.QueryRow(ctx, `SELECT url FROM import_objects WHERE external_id = '200'`).Scan(&url)
	if url != srv.URL+"/confluence/pages/viewpage.action?pageId=200" {
		t.Errorf("url %q", url)
	}
}
