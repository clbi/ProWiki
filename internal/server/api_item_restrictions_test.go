package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestItemAndFieldRestrictions(t *testing.T) {
	h := newAPI(t)
	admin := devLogin(t, h, "admin@example.com") // global admin
	owner := devLogin(t, h, "pm@example.com")    // space admin (creator)
	ada := devLogin(t, h, "ada@example.com")     // editor in HR
	bob := devLogin(t, h, "bob@example.com")     // editor, not in HR
	id := func(c *apiClient) string {
		var me struct{ User struct{ ID string } }
		c.do("GET", "/api/v1/me", "", &me)
		return me.User.ID
	}
	adaID, bobID := id(ada), id(bob)

	if code := owner.do("POST", "/api/v1/spaces", `{"key":"OPS","name":"Operations","type":"product"}`, nil); code != http.StatusCreated {
		t.Fatalf("create space: %d", code)
	}
	for _, uid := range []string{adaID, bobID} {
		owner.do("PUT", "/api/v1/spaces/OPS/members", `{"principalType":"user","principalId":"`+uid+`","role":"editor"}`, nil)
	}
	var hr struct{ ID string }
	if code := admin.do("POST", "/api/v1/groups", `{"name":"HR"}`, &hr); code != http.StatusCreated {
		t.Fatalf("create group: %d", code)
	}
	if code := admin.do("POST", "/api/v1/groups/"+hr.ID+"/members", `{"userId":"`+adaID+`"}`, nil); code != http.StatusNoContent {
		t.Fatalf("add member: %d", code)
	}
	var members struct {
		Members []struct{ UserID, Source string }
	}
	admin.do("GET", "/api/v1/groups/"+hr.ID+"/members", "", &members)
	if len(members.Members) != 1 || members.Members[0].Source != "local" {
		t.Fatalf("members: %+v", members)
	}

	// A bug only HR sees, and a normal one.
	var secret, open itemResp
	owner.do("POST", "/api/v1/spaces/OPS/items", `{"type":"bug","title":"Payroll leak"}`, &secret)
	owner.do("POST", "/api/v1/spaces/OPS/items", `{"type":"bug","title":"Login slow"}`, &open)
	if code := bob.do("PUT", "/api/v1/items/"+secret.Key+"/restrictions", `{"view":[{"type":"group","id":"`+hr.ID+`"}]}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bob locks himself out: %d", code)
	}
	if code := owner.do("PUT", "/api/v1/items/"+secret.Key+"/restrictions", `{"view":[{"type":"group","id":"`+hr.ID+`"}]}`, nil); code != 200 {
		t.Fatalf("restrict item: %d", code)
	}
	titles := func(c *apiClient, q string) string {
		var res struct{ Items []itemResp }
		c.do("GET", "/api/v1/spaces/OPS/items?q="+url.QueryEscape(q), "", &res)
		var out []string
		for _, it := range res.Items {
			out = append(out, it.Title)
		}
		return strings.Join(out, ",")
	}
	if got := titles(bob, "ORDER BY key"); got != "Login slow" {
		t.Fatalf("bob sees %q", got)
	}
	if got := titles(ada, "ORDER BY key"); got != "Payroll leak,Login slow" {
		t.Fatalf("ada sees %q", got)
	}
	if got := titles(owner, "ORDER BY key"); got != "Payroll leak,Login slow" {
		t.Fatalf("space admin sees %q", got)
	}
	if code := bob.do("GET", "/api/v1/items/"+secret.Key, "", nil); code != http.StatusNotFound {
		t.Fatalf("bob opens restricted item: %d", code)
	}
	if code := bob.do("POST", "/api/v1/items/"+open.Key+"/links", `{"type":"relates","target":"`+secret.Key+`"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bob links to restricted item: %d", code)
	}
	var search struct{ Results []struct{ Title string } }
	bob.do("GET", "/api/v1/search?q=payroll", "", &search)
	if len(search.Results) != 0 {
		t.Fatalf("search leaks: %+v", search)
	}
	ada.do("GET", "/api/v1/search?q=payroll", "", &search)
	if len(search.Results) != 1 {
		t.Fatalf("ada search: %+v", search)
	}
	var view struct{ Restricted bool }
	ada.do("GET", "/api/v1/items/"+secret.Key, "", &view)
	if !view.Restricted {
		t.Fatal("item not marked restricted")
	}

	// Type restriction: only HR may see and create incidents of type "task".
	if code := owner.do("PUT", "/api/v1/spaces/OPS/item-types/task/restrictions", `{"view":[{"type":"group","id":"`+hr.ID+`"}]}`, nil); code != 200 {
		t.Fatalf("restrict type: %d", code)
	}
	if code := bob.do("POST", "/api/v1/spaces/OPS/items", `{"type":"task","title":"x"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bob creates restricted type: %d", code)
	}
	var task itemResp
	if code := ada.do("POST", "/api/v1/spaces/OPS/items", `{"type":"task","title":"Interview notes"}`, &task); code != http.StatusCreated {
		t.Fatalf("ada creates task: %d", code)
	}
	if got := titles(bob, "type = task"); got != "" {
		t.Fatalf("bob sees tasks %q", got)
	}

	// Field restriction: "severity" on bugs is HR-only.
	var types struct {
		ItemTypes []map[string]any
	}
	owner.do("GET", "/api/v1/spaces/OPS/item-types", "", &types)
	var bug map[string]any
	for _, ty := range types.ItemTypes {
		if ty["key"] == "bug" {
			bug = ty
		}
	}
	fields := bug["fields"].([]any)
	found := false
	for _, f := range fields {
		fm := f.(map[string]any)
		if fm["key"] == "severity" {
			fm["restrictedGroups"] = []string{hr.ID}
			found = true
		}
	}
	if !found {
		t.Fatalf("bug type has no severity field: %+v", fields)
	}
	if code := owner.do("PUT", "/api/v1/spaces/OPS/item-types/bug", mustJSON(t, bug), nil); code != 200 {
		t.Fatalf("update bug type: %d", code)
	}
	if code := ada.do("PATCH", "/api/v1/items/"+open.Key, `{"fields":{"severity":"Major"}}`, nil); code != 200 {
		t.Fatalf("ada sets severity: %d", code)
	}
	if code := bob.do("PATCH", "/api/v1/items/"+open.Key, `{"fields":{"severity":"Minor"}}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bob sets severity: %d", code)
	}
	var bobView struct {
		Item itemResp
		Type struct{ Fields []struct{ Key string } }
	}
	bob.do("GET", "/api/v1/items/"+open.Key, "", &bobView)
	if _, ok := bobView.Item.Fields["severity"]; ok {
		t.Fatalf("bob sees severity: %+v", bobView.Item.Fields)
	}
	for _, f := range bobView.Type.Fields {
		if f.Key == "severity" {
			t.Fatal("bob sees severity definition")
		}
	}
	if got := titles(bob, "severity = Major"); got != "" {
		t.Fatalf("bob queries hidden field: %q", got)
	}
	if got := titles(ada, "severity = Major"); got != "Login slow" {
		t.Fatalf("ada queries field: %q", got)
	}
	var hist struct {
		History []struct{ Changes []struct{ Field string } }
	}
	bob.do("GET", "/api/v1/items/"+open.Key+"/history", "", &hist)
	for _, h := range hist.History {
		for _, c := range h.Changes {
			if c.Field == "fields.severity" {
				t.Fatal("history leaks severity")
			}
		}
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
