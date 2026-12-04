package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestSavedViewsAndBulkEdit(t *testing.T) {
	h := newAPI(t)
	owner := devLogin(t, h, "pm@example.com")
	viewer := devLogin(t, h, "viewer@example.com")
	if code := owner.do("POST", "/api/v1/spaces", `{"key":"PROD","name":"Product","type":"product"}`, nil); code != http.StatusCreated {
		t.Fatalf("create space: %d", code)
	}
	var vm struct{ User struct{ ID string } }
	viewer.do("GET", "/api/v1/me", "", &vm)
	owner.do("PUT", "/api/v1/spaces/PROD/members", `{"principalType":"user","principalId":"`+vm.User.ID+`","role":"viewer"}`, nil)

	// Views: private by default, shared ones visible to the space.
	type view struct {
		ID, Name, Query string
		Shared          bool
	}
	var private, shared view
	if code := owner.do("POST", "/api/v1/spaces/PROD/views", `{"kind":"list","name":"Mine","query":"assignee = me()"}`, &private); code != 201 {
		t.Fatalf("create view: %d", code)
	}
	if code := owner.do("POST", "/api/v1/spaces/PROD/views", `{"kind":"board","name":"Team board","config":{"lanes":"assignee"},"shared":true}`, &shared); code != 201 {
		t.Fatalf("create shared view: %d", code)
	}
	var list struct{ Views []view }
	viewer.do("GET", "/api/v1/spaces/PROD/views", "", &list)
	if len(list.Views) != 1 || list.Views[0].Name != "Team board" {
		t.Fatalf("viewer views: %+v", list)
	}
	if code := viewer.do("POST", "/api/v1/spaces/PROD/views", `{"kind":"list","name":"x","shared":true}`, nil); code != http.StatusForbidden {
		t.Fatalf("viewer shares view: %d", code)
	}
	if code := viewer.do("POST", "/api/v1/spaces/PROD/views", `{"kind":"list","name":"My own","query":"type = bug"}`, nil); code != 201 {
		t.Fatalf("viewer private view: %d", code)
	}
	if code := viewer.do("DELETE", "/api/v1/spaces/PROD/views/"+shared.ID, "", nil); code != http.StatusForbidden {
		t.Fatalf("viewer deletes shared view: %d", code)
	}
	if code := viewer.do("PUT", "/api/v1/spaces/PROD/views/"+private.ID, `{"name":"stolen"}`, nil); code != http.StatusNotFound {
		t.Fatalf("viewer edits private view: %d", code)
	}
	var upd view
	if code := owner.do("PUT", "/api/v1/spaces/PROD/views/"+private.ID, `{"name":"Assigned to me","query":"assignee = me() ORDER BY due"}`, &upd); code != 200 || upd.Name != "Assigned to me" {
		t.Fatalf("update view: %d %+v", code, upd)
	}
	if code := owner.do("DELETE", "/api/v1/spaces/PROD/views/"+private.ID, "", nil); code != http.StatusNoContent {
		t.Fatalf("delete view: %d", code)
	}

	// Bulk edit.
	keys := []string{}
	for _, title := range []string{"One", "Two", "Three"} {
		var it itemResp
		if code := owner.do("POST", "/api/v1/spaces/PROD/items", `{"type":"story","title":"`+title+`","labels":["old","keep"]}`, &it); code != 201 {
			t.Fatalf("create item: %d", code)
		}
		keys = append(keys, `"`+it.Key+`"`)
	}
	var me struct{ User struct{ ID string } }
	owner.do("GET", "/api/v1/me", "", &me)
	body := `{"keys":[` + strings.Join(keys[:2], ",") + `],"patch":{"assigneeId":"` + me.User.ID + `","priority":"high"},"labelsAdd":["gdpr"],"labelsRemove":["old"]}`
	var res struct {
		Updated int
		Error   struct{ Message string }
	}
	if code := owner.do("POST", "/api/v1/spaces/PROD/items/bulk", body, &res); code != 200 || res.Updated != 2 {
		t.Fatalf("bulk: %d %+v", code, res)
	}
	var got struct{ Items []itemResp }
	owner.do("GET", "/api/v1/spaces/PROD/items?q="+url.QueryEscape("priority = high ORDER BY key"), "", &got)
	if len(got.Items) != 2 || got.Items[0].Assignee == nil || strings.Join(got.Items[0].Labels, ",") != "gdpr,keep" {
		t.Fatalf("after bulk: %+v", got.Items)
	}
	if code := viewer.do("POST", "/api/v1/spaces/PROD/items/bulk", `{"keys":[`+keys[0]+`],"patch":{"priority":"low"}}`, nil); code != http.StatusForbidden {
		t.Fatalf("viewer bulk: %d", code)
	}
	if code := owner.do("POST", "/api/v1/spaces/PROD/items/bulk", `{"keys":[`+keys[0]+`],"patch":{"title":"x"}}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bulk title: %d", code)
	}
	// A bad status for one item rolls back all of them.
	if code := owner.do("POST", "/api/v1/spaces/PROD/items/bulk", `{"keys":[`+strings.Join(keys, ",")+`],"patch":{"priority":"low"},"status":"Nope"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bulk bad status: %d", code)
	}
	owner.do("GET", "/api/v1/spaces/PROD/items?q="+url.QueryEscape("priority = low"), "", &got)
	if len(got.Items) != 0 {
		t.Fatalf("bulk was not atomic: %+v", got.Items)
	}
}
