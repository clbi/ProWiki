package server

import (
	"net/http"
	"strings"
	"testing"
)

type activityResp struct {
	Entries []struct {
		Action, ObjectType, Title, Link, SpaceKey, ItemKey, Detail string
		Count                                                      int
		Actor                                                      *struct{ DisplayName string }
	}
	Next string
}

func (r activityResp) summary() string {
	var s []string
	for _, e := range r.Entries {
		x := e.Action + ":" + e.Title
		if e.Detail != "" {
			x += "(" + e.Detail + ")"
		}
		s = append(s, x)
	}
	return strings.Join(s, ", ")
}

func TestActivityAPI(t *testing.T) {
	h := newAPI(t)
	owner := devLogin(t, h, "owner@example.com")
	editor := devLogin(t, h, "editor@example.com")
	outsider := devLogin(t, h, "outsider@example.com")
	owner.do("POST", "/api/v1/spaces", `{"key":"DOC","name":"Docs","type":"product"}`, nil)
	owner.do("POST", "/api/v1/spaces", `{"key":"OPS","name":"Ops","type":"product"}`, nil)
	var em, om struct{ User struct{ ID string } }
	editor.do("GET", "/api/v1/me", "", &em)
	owner.do("GET", "/api/v1/me", "", &om)
	owner.do("PUT", "/api/v1/spaces/DOC/members", `{"principalType":"user","principalId":"`+em.User.ID+`","role":"editor"}`, nil)

	var plan, secret, gone struct{ ID string }
	owner.do("POST", "/api/v1/spaces/DOC/pages", `{"title":"Incident plan"}`, &plan)
	owner.do("POST", "/api/v1/spaces/DOC/pages", `{"title":"Salaries"}`, &secret)
	owner.do("PUT", "/api/v1/pages/"+secret.ID+"/restrictions", `{"view":[{"type":"user","id":"`+om.User.ID+`"}],"edit":[]}`, nil)
	owner.do("POST", "/api/v1/spaces/DOC/pages", `{"title":"Old notes"}`, &gone)
	if code := owner.do("DELETE", "/api/v1/pages/"+gone.ID, "", nil); code != http.StatusNoContent && code != 200 {
		t.Fatalf("delete page: %d", code)
	}
	var view struct {
		Transitions []struct{ ID, Name string }
	}
	owner.do("POST", "/api/v1/spaces/DOC/items", `{"type":"story","title":"Pay with Swish"}`, nil)
	owner.do("GET", "/api/v1/items/DOC-1", "", &view)
	for _, s := range view.Transitions {
		if s.Name == "In progress" {
			if code := owner.do("POST", "/api/v1/items/DOC-1/transition", `{"status":"`+s.ID+`"}`, nil); code != 200 {
				t.Fatalf("transition: %d", code)
			}
		}
	}
	// Two saves by the editor fold into one entry.
	editor.do("PUT", "/api/v1/pages/"+plan.ID, `{"title":"Incident plan v2","baseVersion":1}`, nil)
	editor.do("PUT", "/api/v1/pages/"+plan.ID, `{"title":"Incident response plan","baseVersion":2}`, nil)
	editor.do("POST", "/api/v1/items/DOC-1/comments", `{"body":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Looks good"}]}]}}`, nil)
	owner.do("POST", "/api/v1/spaces/OPS/pages", `{"title":"Runbook"}`, nil)

	feed := func(c *apiClient, q string) activityResp {
		t.Helper()
		var r activityResp
		if code := c.do("GET", "/api/v1/activity"+q, "", &r); code != 200 {
			t.Fatalf("activity %s: %d", q, code)
		}
		return r
	}

	// The editor sees only DOC, not the restricted or deleted page; the
	// newest entry per object comes first and titles are current.
	got := feed(editor, "")
	want := "comment.create:Pay with Swish(commented), page.update:Incident response plan(version 3), item.transition:Pay with Swish(Backlog → In progress), item.create:Pay with Swish, page.create:Incident response plan, space.create:Docs"
	if got.summary() != want {
		t.Fatalf("editor feed:\n got %s\nwant %s", got.summary(), want)
	}
	if e := got.Entries[1]; e.Count != 2 || e.Actor == nil || e.Link != "/spaces/DOC/pages/"+plan.ID {
		t.Fatalf("folded page entry: %+v", e)
	}
	if e := got.Entries[0]; e.ObjectType != "item" || e.ItemKey != "DOC-1" || e.Link != "/spaces/DOC/items/DOC-1" {
		t.Fatalf("comment entry: %+v", e)
	}

	// The owner sees both spaces and the restricted page.
	all := feed(owner, "")
	if !strings.Contains(all.summary(), "page.create:Runbook") || !strings.Contains(all.summary(), "Salaries") {
		t.Fatalf("owner feed: %s", all.summary())
	}
	if s := feed(owner, "?space=ops").summary(); s != "page.create:Runbook, space.create:Ops" {
		t.Fatalf("space filter: %s", s)
	}
	if s := feed(outsider, "").summary(); s != "" {
		t.Fatalf("outsider feed: %s", s)
	}

	// Paging walks the same entries without gaps or repeats.
	var paged []string
	q := "?limit=2"
	for range 10 {
		r := feed(editor, q)
		paged = append(paged, r.summary())
		if r.Next == "" {
			break
		}
		q = "?limit=2&before=" + r.Next
	}
	if s := strings.Join(paged, ", "); s != want {
		t.Fatalf("paged feed:\n got %s\nwant %s", s, want)
	}
	// An archived space leaves the overall feed but keeps its own.
	if code := owner.do("POST", "/api/v1/spaces/OPS/archive", "", nil); code != 200 && code != http.StatusNoContent {
		t.Fatalf("archive: %d", code)
	}
	if s := feed(owner, ""); strings.Contains(s.summary(), "Runbook") {
		t.Fatalf("archived space in feed: %s", s.summary())
	}
	if s := feed(owner, "?space=OPS").summary(); !strings.Contains(s, "page.create:Runbook") {
		t.Fatalf("archived space own feed: %s", s)
	}
	if code := editor.do("GET", "/api/v1/activity?before=nope", "", nil); code != http.StatusBadRequest {
		t.Fatalf("bad cursor: %d", code)
	}
}
