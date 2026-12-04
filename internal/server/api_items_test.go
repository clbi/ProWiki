package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
)

type itemResp struct {
	Key        string
	StatusName string
	ParentKey  *string
	Title      string
	Version    int
	Fields     map[string]any
	Labels     []string
	Assignee   *struct{ ID string }
}

type itemViewResp struct {
	Item        itemResp
	Transitions []struct{ ID, Name string }
	Statuses    []struct{ ID, Name string }
	Children    []itemResp
	Links       []struct{ ID, Label, ItemKey string }
	CanEdit     bool
}

func TestItemsAPI(t *testing.T) {
	h := newAPI(t)
	owner := devLogin(t, h, "pm@example.com")
	viewer := devLogin(t, h, "viewer@example.com")
	outsider := devLogin(t, h, "outsider@example.com")

	if code := owner.do("POST", "/api/v1/spaces", `{"key":"PROD","name":"Product","type":"product"}`, nil); code != http.StatusCreated {
		t.Fatalf("create space: %d", code)
	}
	var vm struct{ User struct{ ID string } }
	viewer.do("GET", "/api/v1/me", "", &vm)
	owner.do("PUT", "/api/v1/spaces/PROD/members", `{"principalType":"user","principalId":"`+vm.User.ID+`","role":"viewer"}`, nil)

	// Seeded defaults for a product space.
	var types struct{ ItemTypes []struct{ Key string } }
	if code := owner.do("GET", "/api/v1/spaces/PROD/item-types", "", &types); code != 200 || len(types.ItemTypes) != 5 || types.ItemTypes[0].Key != "initiative" {
		t.Fatalf("item types: %d %+v", code, types)
	}
	var wfs struct {
		Workflows []struct {
			ID       string
			Name     string
			Statuses []struct{ ID, Name, Category string }
		}
	}
	if code := owner.do("GET", "/api/v1/spaces/PROD/workflows", "", &wfs); code != 200 || len(wfs.Workflows) != 1 || len(wfs.Workflows[0].Statuses) != 5 {
		t.Fatalf("workflows: %d %+v", code, wfs)
	}

	// Create items with hierarchy and custom fields.
	var epic, story itemResp
	if code := owner.do("POST", "/api/v1/spaces/PROD/items", `{"type":"epic","title":"Checkout","labels":["Payments"]}`, &epic); code != http.StatusCreated || epic.Key != "PROD-1" || epic.StatusName != "Backlog" {
		t.Fatalf("create epic: %d %+v", code, epic)
	}
	if code := owner.do("POST", "/api/v1/spaces/PROD/items", `{"type":"story","title":"Pay by card","parent":"PROD-1","fields":{"story_points":3}}`, &story); code != http.StatusCreated || story.Key != "PROD-2" || *story.ParentKey != "PROD-1" {
		t.Fatalf("create story: %d %+v", code, story)
	}
	if code := owner.do("POST", "/api/v1/spaces/PROD/items", `{"type":"epic","title":"Bad","parent":"PROD-2"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("epic under story: %d", code)
	}
	if code := owner.do("POST", "/api/v1/spaces/PROD/items", `{"type":"bug","title":"Bad","fields":{"severity":"Huge"}}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bad select value: %d", code)
	}
	if code := owner.do("POST", "/api/v1/spaces/PROD/items", `{"type":"task","title":"Bad","fields":{"nope":1}}`, nil); code != http.StatusBadRequest {
		t.Fatalf("unknown field: %d", code)
	}

	// Permissions: viewers read, outsiders see nothing.
	var view itemViewResp
	if code := viewer.do("GET", "/api/v1/items/PROD-1", "", &view); code != 200 || view.CanEdit || len(view.Children) != 1 {
		t.Fatalf("viewer get: %d %+v", code, view)
	}
	if code := viewer.do("PATCH", "/api/v1/items/PROD-1", `{"title":"x"}`, nil); code != http.StatusForbidden {
		t.Fatalf("viewer patch: %d", code)
	}
	if code := outsider.do("GET", "/api/v1/items/PROD-1", "", nil); code != http.StatusNotFound {
		t.Fatalf("outsider get: %d", code)
	}
	var list struct{ Items []itemResp }
	if code := outsider.do("GET", "/api/v1/items?q="+url.QueryEscape("type = epic"), "", &list); code != 200 || len(list.Items) != 0 {
		t.Fatalf("outsider query: %d %+v", code, list)
	}

	// Patch with history and optimistic locking.
	var om struct{ User struct{ ID string } }
	owner.do("GET", "/api/v1/me", "", &om)
	if code := owner.do("PATCH", "/api/v1/items/PROD-2", `{"title":"Pay by card or Swish","assigneeId":"`+om.User.ID+`","priority":"high","baseVersion":1}`, &view); code != 200 || view.Item.Version != 2 || view.Item.Assignee == nil {
		t.Fatalf("patch: %d %+v", code, view)
	}
	if code := owner.do("PATCH", "/api/v1/items/PROD-2", `{"title":"Stale","baseVersion":1}`, nil); code != http.StatusConflict {
		t.Fatalf("stale patch: %d", code)
	}

	// Transition and board rank.
	inProgress := ""
	for _, s := range view.Transitions {
		if s.Name == "In progress" {
			inProgress = s.ID
		}
	}
	if code := owner.do("POST", "/api/v1/items/PROD-2/transition", `{"status":"`+inProgress+`"}`, &view); code != 200 || view.Item.StatusName != "In progress" {
		t.Fatalf("transition: %d %+v", code, view)
	}
	var hist struct {
		History []struct{ Changes []struct{ Field string } }
	}
	if code := owner.do("GET", "/api/v1/items/PROD-2/history", "", &hist); code != 200 || len(hist.History) != 3 || hist.History[0].Changes[0].Field != "status" {
		t.Fatalf("history: %d %+v", code, hist)
	}

	// Workflow conditions: Done needs an estimate and an admin.
	wf := wfs.Workflows[0]
	body, _ := json.Marshal(map[string]any{
		"name":     "Delivery",
		"statuses": wf.Statuses,
		"transitions": []map[string]any{
			{"to": "Backlog"}, {"to": "Selected"}, {"to": "In progress"}, {"to": "In review"},
			{"from": "In review", "to": "Done", "requiredFields": []string{"estimate"}},
		},
	})
	if code := owner.do("PUT", "/api/v1/spaces/PROD/workflows/"+wf.ID, string(body), nil); code != 200 {
		t.Fatalf("update workflow: %d", code)
	}
	if code := owner.do("POST", "/api/v1/items/PROD-2/transition", `{"status":"Done"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("disallowed transition: %d", code)
	}
	owner.do("POST", "/api/v1/items/PROD-2/transition", `{"status":"In review"}`, nil)
	if code := owner.do("POST", "/api/v1/items/PROD-2/transition", `{"status":"Done"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("missing required field: %d", code)
	}
	owner.do("PATCH", "/api/v1/items/PROD-2", `{"estimate":5}`, nil)
	if code := owner.do("POST", "/api/v1/items/PROD-2/transition", `{"status":"Done"}`, &view); code != 200 || view.Item.StatusName != "Done" {
		t.Fatalf("done: %d %+v", code, view)
	}
	// A status with items cannot be removed.
	body, _ = json.Marshal(map[string]any{"name": "Delivery", "statuses": wf.Statuses[:4], "transitions": []any{}})
	if code := owner.do("PUT", "/api/v1/spaces/PROD/workflows/"+wf.ID, string(body), nil); code != http.StatusBadRequest {
		t.Fatalf("remove used status: %d", code)
	}

	// Query language within a space.
	for q, want := range map[string]int{
		"":                2,
		"type = story":    1,
		"category = done": 1,
		"assignee = pm@example.com AND priority >= high": 1,
		"assignee = me()":  0,
		"label = payments": 1,
		"parent = PROD-1":  1,
		"story_points > 2": 1,
		"text ~ swish":     1,
	} {
		list.Items = nil
		if code := viewer.do("GET", "/api/v1/spaces/PROD/items?q="+url.QueryEscape(q), "", &list); code != 200 || len(list.Items) != want {
			t.Errorf("query %q: %d, %d items, want %d", q, code, len(list.Items), want)
		}
	}
	if code := viewer.do("GET", "/api/v1/items?q="+url.QueryEscape("type = "), "", nil); code != http.StatusBadRequest {
		t.Fatalf("bad query: %d", code)
	}

	// Links and comments.
	if code := owner.do("POST", "/api/v1/items/PROD-2/links", `{"type":"blocks","target":"PROD-1"}`, &view); code != 200 || len(view.Links) != 1 || view.Links[0].Label != "blocks" {
		t.Fatalf("link: %d %+v", code, view)
	}
	if code := owner.do("GET", "/api/v1/items/PROD-1", "", &view); code != 200 || len(view.Links) != 1 || view.Links[0].Label != "is blocked by" {
		t.Fatalf("inward link: %d %+v", code, view)
	}
	var c struct{ ID string }
	if code := owner.do("POST", "/api/v1/items/PROD-1/comments", `{"body":`+docJSON+`}`, &c); code != http.StatusCreated {
		t.Fatalf("comment: %d", code)
	}
	if code := viewer.do("POST", "/api/v1/items/PROD-1/comments", `{"body":`+docJSON+`}`, nil); code != http.StatusForbidden {
		t.Fatalf("viewer comment: %d", code)
	}
	var comments struct{ Comments []struct{ ID string } }
	if code := viewer.do("GET", "/api/v1/items/PROD-1/comments", "", &comments); code != 200 || len(comments.Comments) != 1 {
		t.Fatalf("comments: %d %+v", code, comments)
	}

	// Delete detaches children.
	if code := owner.do("DELETE", "/api/v1/items/PROD-1", "", nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	if code := owner.do("GET", "/api/v1/items/PROD-2", "", &view); code != 200 || view.Item.ParentKey != nil || len(view.Links) != 0 {
		t.Fatalf("after delete: %d %+v", code, view)
	}
}
