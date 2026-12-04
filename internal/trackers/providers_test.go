package trackers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type rec struct {
	method, path, ctype, auth string
	body                      any
}

func fake(t *testing.T, routes map[string]string) (*httptest.Server, *[]rec) {
	var got []rec
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body any
		_ = json.NewDecoder(r.Body).Decode(&body)
		got = append(got, rec{r.Method, r.URL.RequestURI(), r.Header.Get("Content-Type"), r.Header.Get("Authorization"), body})
		key := r.Method + " " + r.URL.Path
		out, ok := routes[key]
		if !ok {
			t.Errorf("unexpected %s", r.URL.RequestURI())
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, out)
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

func TestGitHub(t *testing.T) {
	srv, got := fake(t, map[string]string{
		"GET /repos/acme/shop":            `{"has_issues":true}`,
		"POST /repos/acme/shop/issues":    `{"number":7,"html_url":"https://github.com/acme/shop/issues/7","state":"open"}`,
		"PATCH /repos/acme/shop/issues/7": `{"number":7,"html_url":"https://github.com/acme/shop/issues/7","state":"closed"}`,
		"GET /repos/acme/shop/issues":     `[{"number":7,"state":"closed"},{"number":8,"state":"open","pull_request":{}},{"number":9,"state":"open"}]`,
	})
	g := newGitHub(srv.Client(), srv.URL, "acme/shop", "ghp")
	ctx := context.Background()
	if err := g.check(ctx); err != nil {
		t.Fatal(err)
	}
	is, err := g.create(ctx, IssueInput{Title: "T", Markdown: "M", Labels: []string{"web"}})
	if err != nil || is.Key != "#7" || is.Closed {
		t.Fatalf("%+v %v", is, err)
	}
	if is, err = g.update(ctx, "7", IssueInput{Title: "T", Markdown: "M", Closed: true}); err != nil || !is.Closed {
		t.Fatalf("%+v %v", is, err)
	}
	list, err := g.fetch(ctx, []string{"7", "8"}, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || len(list) != 1 || list[0].ID != "7" {
		t.Fatalf("%+v %v", list, err)
	}
	last := (*got)[len(*got)-1]
	if !strings.Contains(last.path, "since=2026-01-01T00%3A00%3A00Z") || !strings.Contains(last.path, "state=all") || last.auth != "Bearer ghp" {
		t.Errorf("fetch %+v", last)
	}
	if b := (*got)[2].body.(map[string]any); b["state"] != "closed" {
		t.Errorf("patch %v", b)
	}
}

func TestAzureDevOps(t *testing.T) {
	srv, got := fake(t, map[string]string{
		"GET /acme/Web Shop/_apis/wit/workitemtypes/User Story/states": `{"value":[{"name":"New","category":"Proposed"},
			{"name":"Active","category":"InProgress"},{"name":"Resolved","category":"Resolved"},{"name":"Closed","category":"Completed"}]}`,
		"POST /acme/Web Shop/_apis/wit/workitems/$User Story": `{"id":41,"fields":{"System.State":"New"}}`,
		"GET /acme/_apis/wit/workitems/41":                    `{"id":41,"fields":{"System.State":"New"}}`,
		"PATCH /acme/_apis/wit/workitems/41":                  `{"id":41,"fields":{"System.State":"Closed"}}`,
		"GET /acme/_apis/wit/workitems":                       `{"value":[{"id":41,"fields":{"System.State":"Closed"}},null]}`,
	})
	a := newAzure(srv.Client(), srv.URL+"/acme", "Web Shop", "", "pat")
	ctx := context.Background()
	if err := a.check(ctx); err != nil {
		t.Fatal(err)
	}
	is, err := a.create(ctx, IssueInput{Title: "T", HTML: "<p>x</p>", Labels: []string{"a", "b"}})
	if err != nil || is.ID != "41" || is.Closed || !strings.HasSuffix(is.URL, "/acme/Web%20Shop/_workitems/edit/41") {
		t.Fatalf("%+v %v", is, err)
	}
	create := (*got)[1]
	if create.ctype != "application/json-patch+json" || !strings.HasPrefix(create.auth, "Basic ") || !strings.Contains(create.path, "api-version=7.1") {
		t.Errorf("create %+v", create)
	}
	ops, _ := json.Marshal(create.body)
	if !strings.Contains(string(ops), `"path":"/fields/System.Tags","value":"a; b"`) || strings.Contains(string(ops), "System.State") {
		t.Errorf("create ops %s", ops)
	}
	if is, err = a.update(ctx, "41", IssueInput{Title: "T", Closed: true}); err != nil || !is.Closed {
		t.Fatalf("%+v %v", is, err)
	}
	ops, _ = json.Marshal((*got)[3].body)
	if !strings.Contains(string(ops), `"path":"/fields/System.State","value":"Closed"`) {
		t.Errorf("update ops %s", ops)
	}
	list, err := a.fetch(ctx, []string{"41", "42"}, time.Time{})
	if err != nil || len(list) != 1 || !list[0].Closed {
		t.Fatalf("%+v %v", list, err)
	}
	if !strings.Contains((*got)[4].path, "ids=41%2C42") {
		t.Errorf("fetch %s", (*got)[4].path)
	}
}
