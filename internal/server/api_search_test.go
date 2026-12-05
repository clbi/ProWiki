package server

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/clbi/prowiki/internal/search"
)

type searchResp struct {
	Results []struct {
		Kind, Title, Snippet, ItemKey, PageID, SpaceKey string
	}
}

func (r searchResp) titles() string {
	var t []string
	for _, x := range r.Results {
		t = append(t, x.Kind+":"+x.Title)
	}
	return strings.Join(t, ", ")
}

func TestSearchAPI(t *testing.T) {
	h := newAPI(t)
	owner := devLogin(t, h, "owner@example.com")
	editor := devLogin(t, h, "editor@example.com")
	outsider := devLogin(t, h, "outsider@example.com")
	owner.do("POST", "/api/v1/spaces", `{"key":"DOC","name":"Docs","type":"product"}`, nil)
	var em, om struct{ User struct{ ID string } }
	editor.do("GET", "/api/v1/me", "", &em)
	owner.do("GET", "/api/v1/me", "", &om)
	owner.do("PUT", "/api/v1/spaces/DOC/members", `{"principalType":"user","principalId":"`+em.User.ID+`","role":"editor"}`, nil)

	body := func(text string) string {
		return `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + text + `"}]}]}`
	}
	var plan, hr struct{ ID string }
	owner.do("POST", "/api/v1/spaces/DOC/pages", `{"title":"Incident response","body":`+body("Roll back the Swish integration when payments fail.")+`}`, &plan)
	owner.do("POST", "/api/v1/spaces/DOC/pages", `{"title":"HR"}`, &hr)
	owner.do("POST", "/api/v1/spaces/DOC/pages", `{"title":"Swish bonus plan","parentId":"`+hr.ID+`"}`, nil)
	owner.do("PUT", "/api/v1/pages/"+hr.ID+"/restrictions", `{"view":[{"type":"user","id":"`+om.User.ID+`"}],"edit":[]}`, nil)
	owner.do("POST", "/api/v1/spaces/DOC/items", `{"type":"story","title":"Pay with Swish"}`, nil)
	owner.do("POST", "/api/v1/spaces/DOC/items", `{"type":"bug","title":"Checkout crash"}`, nil)
	owner.do("POST", "/api/v1/items/DOC-2/comments", `{"body":`+body("Started after the Swish SDK upgrade")+`}`, nil)

	find := func(c *apiClient, q string) searchResp {
		t.Helper()
		var r searchResp
		if code := c.do("GET", "/api/v1/search?q="+url.QueryEscape(q), "", &r); code != 200 {
			t.Fatalf("search %q: %d", q, code)
		}
		return r
	}

	// Prefix match on every word; title hits rank first; the restricted
	// page's child is hidden from the editor but not from the owner.
	r := find(editor, "swi")
	if r.titles() != "item:Pay with Swish, page:Incident response, comment:Checkout crash" {
		t.Fatalf("editor results: %s", r.titles())
	}
	if !strings.Contains(r.Results[1].Snippet, search.MarkStart+"Swish"+search.MarkEnd) {
		t.Fatalf("snippet: %q", r.Results[1].Snippet)
	}
	if got := find(owner, "swish bonus").titles(); got != "page:Swish bonus plan" {
		t.Fatalf("owner results: %s", got)
	}
	if got := find(outsider, "swish").titles(); got != "" {
		t.Fatalf("outsider results: %s", got)
	}
	// An item key finds the item, even with no text match.
	if r := find(editor, "doc-2"); len(r.Results) == 0 || r.Results[0].ItemKey != "DOC-2" {
		t.Fatalf("key search: %s", r.titles())
	}
	// Kind filter and bad input.
	var only searchResp
	editor.do("GET", "/api/v1/search?q=swish&kind=page", "", &only)
	if only.titles() != "page:Incident response" {
		t.Fatalf("kind filter: %s", only.titles())
	}
	if code := editor.do("GET", "/api/v1/search?q=x&kind=risk", "", nil); code != http.StatusBadRequest {
		t.Fatalf("bad kind: %d", code)
	}
	if got := find(editor, "  !!  ").titles(); got != "" {
		t.Fatalf("no words: %s", got)
	}
}

func TestLabelsAPI(t *testing.T) {
	h := newAPI(t)
	owner := devLogin(t, h, "owner@example.com")
	editor := devLogin(t, h, "editor@example.com")
	outsider := devLogin(t, h, "outsider@example.com")
	owner.do("POST", "/api/v1/spaces", `{"key":"DOC","name":"Docs","type":"product"}`, nil)
	var em, om struct{ User struct{ ID string } }
	editor.do("GET", "/api/v1/me", "", &em)
	owner.do("GET", "/api/v1/me", "", &om)
	owner.do("PUT", "/api/v1/spaces/DOC/members", `{"principalType":"user","principalId":"`+em.User.ID+`","role":"editor"}`, nil)

	// Pages take labels on create and through their own endpoint; they are
	// cleaned like item labels.
	var gdpr, secret struct {
		ID     string
		Labels []string
	}
	if code := owner.do("POST", "/api/v1/spaces/DOC/pages", `{"title":"Privacy policy","labels":["GDPR","policy"]}`, &gdpr); code != 201 {
		t.Fatalf("create page: %d", code)
	}
	if strings.Join(gdpr.Labels, ",") != "gdpr,policy" {
		t.Fatalf("page labels: %v", gdpr.Labels)
	}
	owner.do("POST", "/api/v1/spaces/DOC/pages", `{"title":"Board notes","labels":["gdpr-secret"]}`, &secret)
	owner.do("PUT", "/api/v1/pages/"+secret.ID+"/restrictions", `{"view":[{"type":"user","id":"`+om.User.ID+`"}],"edit":[]}`, nil)
	var set struct{ Labels []string }
	if code := editor.do("PUT", "/api/v1/pages/"+gdpr.ID+"/labels", `{"labels":["gdpr","Policy","nis2","gdpr"]}`, &set); code != 200 {
		t.Fatalf("set labels: %d", code)
	}
	if strings.Join(set.Labels, ",") != "gdpr,nis2,policy" {
		t.Fatalf("set labels: %v", set.Labels)
	}
	if code := editor.do("PUT", "/api/v1/pages/"+gdpr.ID+"/labels", `{"labels":["two words"]}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bad label: %d", code)
	}
	if code := outsider.do("PUT", "/api/v1/pages/"+gdpr.ID+"/labels", `{"labels":["x"]}`, nil); code == 200 {
		t.Fatal("outsider set labels")
	}
	var page struct{ Labels []string }
	editor.do("GET", "/api/v1/pages/"+gdpr.ID, "", &page)
	if strings.Join(page.Labels, ",") != "gdpr,nis2,policy" {
		t.Fatalf("page view labels: %v", page.Labels)
	}
	owner.do("POST", "/api/v1/spaces/DOC/items", `{"type":"story","title":"Consent banner","labels":["gdpr"]}`, nil)
	owner.do("POST", "/api/v1/spaces/DOC/items", `{"type":"bug","title":"Crash"}`, nil)

	// Autocomplete counts visible pages and items, most used first.
	type labelsResp struct {
		Labels []struct {
			Label string
			Count int
		}
	}
	list := func(c *apiClient, q string) string {
		t.Helper()
		var r labelsResp
		if code := c.do("GET", "/api/v1/labels?q="+url.QueryEscape(q), "", &r); code != 200 {
			t.Fatalf("labels %q: %d", q, code)
		}
		var out []string
		for _, l := range r.Labels {
			out = append(out, l.Label+"="+strconv.Itoa(l.Count))
		}
		return strings.Join(out, ",")
	}
	if got := list(editor, ""); got != "gdpr=2,nis2=1,policy=1" {
		t.Fatalf("editor labels: %s", got)
	}
	if got := list(owner, "GD"); got != "gdpr=2,gdpr-secret=1" {
		t.Fatalf("owner labels: %s", got)
	}
	if got := list(outsider, ""); got != "" {
		t.Fatalf("outsider labels: %s", got)
	}
	if got := list(editor, "%"); got != "" {
		t.Fatalf("wildcard labels: %s", got)
	}

	// Search by label, with or without text.
	var r searchResp
	editor.do("GET", "/api/v1/search?label=gdpr", "", &r)
	if got := r.titles(); got != "item:Consent banner, page:Privacy policy" && got != "page:Privacy policy, item:Consent banner" {
		t.Fatalf("label search: %s", got)
	}
	editor.do("GET", "/api/v1/search?label=gdpr&q=privacy", "", &r)
	if got := r.titles(); got != "page:Privacy policy" {
		t.Fatalf("label and text search: %s", got)
	}
	editor.do("GET", "/api/v1/search?label=gdpr-secret", "", &r)
	if got := r.titles(); got != "" {
		t.Fatalf("restricted label search: %s", got)
	}
}
