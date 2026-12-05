package server

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

type statsResp struct {
	Total struct {
		Count int
		Value float64
	}
	Rows []struct {
		Key, Label, Color    string
		SplitKey, SplitLabel *string
		Count                int
		Value                float64
	}
	Truncated bool
}

// summary renders rows as "label=value" (with "/split" when split), in order.
func (s statsResp) summary() string {
	var out []string
	for _, r := range s.Rows {
		l := r.Label
		if r.SplitLabel != nil {
			l += "/" + *r.SplitLabel
		}
		out = append(out, l+"="+strconv.FormatFloat(r.Value, 'f', -1, 64))
	}
	return strings.Join(out, ",")
}

func TestItemStats(t *testing.T) {
	h := newAPI(t)
	admin := devLogin(t, h, "admin@example.com")
	owner := devLogin(t, h, "pm@example.com")
	ada := devLogin(t, h, "ada@example.com")
	bob := devLogin(t, h, "bob@example.com")
	outsider := devLogin(t, h, "outsider@example.com")
	id := func(c *apiClient) string {
		var me struct{ User struct{ ID string } }
		c.do("GET", "/api/v1/me", "", &me)
		return me.User.ID
	}
	adaID, bobID := id(ada), id(bob)
	owner.do("POST", "/api/v1/spaces", `{"key":"OPS","name":"Operations","type":"product"}`, nil)
	for _, uid := range []string{adaID, bobID} {
		owner.do("PUT", "/api/v1/spaces/OPS/members", `{"principalType":"user","principalId":"`+uid+`","role":"editor"}`, nil)
	}
	var hr struct{ ID string }
	admin.do("POST", "/api/v1/groups", `{"name":"HR"}`, &hr)
	admin.do("POST", "/api/v1/groups/"+hr.ID+"/members", `{"userId":"`+adaID+`"}`, nil)

	mk := func(body string) itemResp {
		var it itemResp
		if code := owner.do("POST", "/api/v1/spaces/OPS/items", body, &it); code != http.StatusCreated {
			t.Fatalf("create %s: %d", body, code)
		}
		return it
	}
	mk(`{"type":"bug","title":"Login slow","priority":"high","labels":["web","perf"],"estimate":3,"assigneeId":"` + adaID + `","fields":{"severity":"Major"}}`)
	mk(`{"type":"bug","title":"Typo","priority":"low","labels":["web"],"estimate":1}`)
	mk(`{"type":"story","title":"Export","priority":"high","estimate":5,"assigneeId":"` + bobID + `"}`)
	secret := mk(`{"type":"bug","title":"Payroll leak","priority":"highest","labels":["hr"],"estimate":8,"fields":{"severity":"Critical"}}`)
	if code := owner.do("PUT", "/api/v1/items/"+secret.Key+"/restrictions", `{"view":[{"type":"group","id":"`+hr.ID+`"}]}`, nil); code != 200 {
		t.Fatalf("restrict: %d", code)
	}

	stats := func(c *apiClient, params string) statsResp {
		t.Helper()
		var s statsResp
		if code := c.do("GET", "/api/v1/spaces/OPS/items/stats?"+params, "", &s); code != 200 {
			t.Fatalf("stats %s: %d", params, code)
		}
		return s
	}
	check := func(c *apiClient, params, want string) {
		t.Helper()
		if got := stats(c, params).summary(); got != want {
			t.Fatalf("%s: got %q, want %q", params, got, want)
		}
	}

	// Totals respect item restrictions.
	if s := stats(ada, ""); s.Total.Count != 4 {
		t.Fatalf("ada total: %+v", s.Total)
	}
	if s := stats(bob, "measure=estimate"); s.Total.Count != 3 || s.Total.Value != 9 {
		t.Fatalf("bob total: %+v", s.Total)
	}
	check(bob, "by=priority", "high=2,low=1")
	check(ada, "by=priority", "highest=1,high=2,low=1")
	check(bob, "by=type&q="+url.QueryEscape("priority = high"), "Bug=1,Story=1")
	check(bob, "by=assignee&measure=estimate", "ada@example.com=3,bob@example.com=5,Unassigned=1")
	// Labels count an item once per label; items without labels form a group.
	check(bob, "by=label", "perf=1,web=2,No label=1")
	check(bob, "by=type&split=priority", "Bug/high=1,Bug/low=1,Story/high=1")
	check(bob, "by=category", "todo=3")

	// Numeric custom fields can be summed.
	if code := owner.do("PATCH", "/api/v1/items/OPS-3", `{"fields":{"story_points":5}}`, nil); code != 200 {
		t.Fatalf("points: %d", code)
	}
	check(bob, "by=priority&measure=field:story_points", "high=5,low=0")
	if s := stats(bob, "measure=field:story_points"); s.Total.Value != 5 {
		t.Fatalf("points total: %+v", s.Total)
	}

	// Restricted fields count as empty for those who may not see them.
	var types struct{ ItemTypes []map[string]any }
	owner.do("GET", "/api/v1/spaces/OPS/item-types", "", &types)
	for _, ty := range types.ItemTypes {
		if ty["key"] != "bug" {
			continue
		}
		for _, f := range ty["fields"].([]any) {
			if fm := f.(map[string]any); fm["key"] == "severity" {
				fm["restrictedGroups"] = []string{hr.ID}
			}
		}
		if code := owner.do("PUT", "/api/v1/spaces/OPS/item-types/bug", mustJSON(t, ty), nil); code != 200 {
			t.Fatalf("restrict field: %d", code)
		}
	}
	check(ada, "by=field:severity&q="+url.QueryEscape("type = bug"), "Critical=1,Major=1,None=1")
	check(bob, "by=field:severity&q="+url.QueryEscape("type = bug"), "None=2")

	// Dates group by period.
	if s := stats(bob, "by=created:month"); len(s.Rows) != 1 || s.Rows[0].Value != 3 || len(s.Rows[0].Key) != 10 {
		t.Fatalf("by month: %+v", s.Rows)
	}

	// Errors and other spaces.
	for _, p := range []string{"by=nope", "by=type&split=type", "measure=x", "q=" + url.QueryEscape("type = = bug")} {
		if code := bob.do("GET", "/api/v1/spaces/OPS/items/stats?"+p, "", nil); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", p, code)
		}
	}
	if code := outsider.do("GET", "/api/v1/spaces/OPS/items/stats?by=type", "", nil); code != http.StatusNotFound {
		t.Fatalf("outsider: %d", code)
	}
	var all statsResp
	if code := outsider.do("GET", "/api/v1/items/stats?by=type", "", &all); code != 200 || all.Total.Count != 0 || len(all.Rows) != 0 {
		t.Fatalf("outsider all: %d %+v", code, all)
	}
	if code := bob.do("GET", "/api/v1/items/stats?by=space", "", &all); code != 200 || all.summary() != "Operations=3" {
		t.Fatalf("bob by space: %d %q", code, all.summary())
	}
}
