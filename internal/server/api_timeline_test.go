package server

import (
	"net/http"
	"net/url"
	"testing"
)

func TestTimeline(t *testing.T) {
	h := newAPI(t)
	owner := devLogin(t, h, "pm@example.com")
	viewer := devLogin(t, h, "viewer@example.com")
	outsider := devLogin(t, h, "outsider@example.com")
	var vm struct{ User struct{ ID string } }
	viewer.do("GET", "/api/v1/me", "", &vm)
	owner.do("POST", "/api/v1/spaces", `{"key":"PROD","name":"Product","type":"product"}`, nil)
	owner.do("PUT", "/api/v1/spaces/PROD/members", `{"principalType":"user","principalId":"`+vm.User.ID+`","role":"viewer"}`, nil)

	owner.do("POST", "/api/v1/spaces/PROD/items", `{"type":"epic","title":"Checkout","startDate":"2027-01-04","dueDate":"2027-03-26"}`, nil)
	owner.do("POST", "/api/v1/spaces/PROD/items", `{"type":"story","title":"Card payments","parent":"PROD-1","startDate":"2027-01-04","dueDate":"2027-01-29"}`, nil)
	owner.do("POST", "/api/v1/spaces/PROD/items", `{"type":"story","title":"Receipts","parent":"PROD-1","startDate":"2027-02-01","dueDate":"2027-02-26"}`, nil)
	owner.do("POST", "/api/v1/spaces/PROD/items", `{"type":"milestone","title":"Launch","dueDate":"2027-03-31"}`, nil)
	if code := owner.do("POST", "/api/v1/items/PROD-2/links", `{"type":"blocks","target":"PROD-3"}`, nil); code != http.StatusOK {
		t.Fatalf("link: %d", code)
	}
	owner.do("POST", "/api/v1/items/PROD-2/links", `{"type":"relates_to","target":"PROD-4"}`, nil)

	type timeline struct {
		Items []struct {
			Key, TypeID, SpaceID string
			StartDate, DueDate   *string
		}
		Links          []struct{ From, To string }
		MilestoneTypes []string
		EditableSpaces []string
	}
	var tl timeline
	if code := owner.do("GET", "/api/v1/spaces/PROD/timeline", "", &tl); code != 200 || len(tl.Items) != 4 || len(tl.Links) != 1 ||
		len(tl.MilestoneTypes) != 1 || len(tl.EditableSpaces) != 1 {
		t.Fatalf("timeline: %d %+v", code, tl)
	}
	for _, it := range tl.Items {
		if it.Key == "PROD-4" && it.TypeID != tl.MilestoneTypes[0] {
			t.Fatalf("milestone type: %+v", tl)
		}
	}
	// A filter narrows both the items and the links.
	if code := owner.do("GET", "/api/v1/timeline?space=PROD&q="+url.QueryEscape("type = story"), "", &tl); code != 200 || len(tl.Items) != 2 || len(tl.Links) != 1 {
		t.Fatalf("filtered: %d %+v", code, tl)
	}
	if code := owner.do("GET", "/api/v1/timeline?q="+url.QueryEscape("key = PROD-2"), "", &tl); code != 200 || len(tl.Items) != 1 || len(tl.Links) != 0 {
		t.Fatalf("one item: %d %+v", code, tl)
	}
	// Viewers see the timeline but cannot reschedule.
	if code := viewer.do("GET", "/api/v1/timeline", "", &tl); code != 200 || len(tl.Items) != 4 || len(tl.EditableSpaces) != 0 {
		t.Fatalf("viewer: %d %+v", code, tl)
	}
	if code := outsider.do("GET", "/api/v1/timeline", "", &tl); code != 200 || len(tl.Items) != 0 {
		t.Fatalf("outsider: %d %+v", code, tl)
	}
	if code := outsider.do("GET", "/api/v1/spaces/PROD/timeline", "", nil); code != http.StatusNotFound {
		t.Fatalf("outsider space: %d", code)
	}
	// Item types carry the milestone flag.
	var types struct {
		ItemTypes []struct {
			Key       string
			Milestone bool
		}
	}
	owner.do("GET", "/api/v1/spaces/PROD/item-types", "", &types)
	found := false
	for _, ty := range types.ItemTypes {
		found = found || (ty.Key == "milestone" && ty.Milestone)
	}
	if !found {
		t.Fatalf("types: %+v", types)
	}
}
