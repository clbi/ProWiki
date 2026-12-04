package server

import (
	"net/http"
	"strings"
	"testing"
)

func doc(parts ...string) string {
	return `{"type":"doc","content":[{"type":"paragraph","content":[` + strings.Join(parts, ",") + `]}]}`
}

func txt(s string) string { return `{"type":"text","text":"` + s + `"}` }

func mentionNode(id string) string {
	return `{"type":"mention","attrs":{"id":"` + id + `","label":"x"}}`
}

func TestPageComments(t *testing.T) {
	h := newAPI(t)
	owner := devLogin(t, h, "pm@example.com")
	reviewer := devLogin(t, h, "auditor@example.com")
	writer := devLogin(t, h, "writer@example.com")
	outsider := devLogin(t, h, "outsider@example.com")
	ids := map[string]string{}
	for name, c := range map[string]*apiClient{"owner": owner, "reviewer": reviewer, "writer": writer, "outsider": outsider} {
		var me struct{ User struct{ ID string } }
		c.do("GET", "/api/v1/me", "", &me)
		ids[name] = me.User.ID
	}
	owner.do("POST", "/api/v1/spaces", `{"key":"ISMS","name":"ISMS"}`, nil)
	owner.do("PUT", "/api/v1/spaces/ISMS/members", `{"principalType":"user","principalId":"`+ids["reviewer"]+`","role":"viewer"}`, nil)
	owner.do("PUT", "/api/v1/spaces/ISMS/members", `{"principalType":"user","principalId":"`+ids["writer"]+`","role":"editor"}`, nil)

	// Creating a page makes the author watch it.
	var pg struct {
		ID       string
		Version  int
		Watching bool
		Watchers int
	}
	owner.do("POST", "/api/v1/spaces/ISMS/pages", `{"title":"Access control policy","body":`+doc(txt("All access is reviewed yearly."))+`}`, &pg)
	owner.do("GET", "/api/v1/pages/"+pg.ID, "", &pg)
	if !pg.Watching || pg.Watchers != 1 {
		t.Fatalf("author should watch: %+v", pg)
	}

	// A viewer comments inline, quoting the text, and mentions the writer.
	var thread struct {
		ID       string
		Quote    string
		ParentID *string
	}
	if code := reviewer.do("POST", "/api/v1/pages/"+pg.ID+"/comments", `{"quote":"reviewed yearly","body":`+doc(txt("Should this be quarterly for admins? "), mentionNode(ids["writer"]))+`}`, &thread); code != http.StatusCreated || thread.Quote != "reviewed yearly" {
		t.Fatalf("inline comment: %d %+v", code, thread)
	}
	if code := outsider.do("POST", "/api/v1/pages/"+pg.ID+"/comments", `{"body":`+doc(txt("hi"))+`}`, nil); code != http.StatusNotFound {
		t.Fatalf("outsider comment: %d", code)
	}
	if code := reviewer.do("POST", "/api/v1/pages/"+pg.ID+"/comments", `{"body":`+doc()+`}`, nil); code != http.StatusBadRequest {
		t.Fatalf("empty comment: %d", code)
	}
	var in inbox
	owner.do("GET", "/api/v1/notifications", "", &in)
	if in.Unread != 1 || in.Notifications[0].Kind != "comment" || in.Notifications[0].Title != "Access control policy" ||
		in.Notifications[0].Link != "/spaces/ISMS/pages/"+pg.ID {
		t.Fatalf("owner inbox: %+v", in)
	}
	writer.do("GET", "/api/v1/notifications", "", &in)
	if in.Unread != 1 || in.Notifications[0].Kind != "mention" {
		t.Fatalf("writer inbox: %+v", in)
	}

	// A reply to the thread; replying to a reply joins the thread.
	var reply struct {
		ID       string
		ParentID *string
		Quote    string
	}
	writer.do("POST", "/api/v1/pages/"+pg.ID+"/comments", `{"parentId":"`+thread.ID+`","quote":"ignored","body":`+doc(txt("Yes, I will change it."))+`}`, &reply)
	if reply.ParentID == nil || *reply.ParentID != thread.ID || reply.Quote != "" {
		t.Fatalf("reply: %+v", reply)
	}
	var reply2 struct{ ParentID *string }
	owner.do("POST", "/api/v1/pages/"+pg.ID+"/comments", `{"parentId":"`+reply.ID+`","body":`+doc(txt("Thanks"))+`}`, &reply2)
	if reply2.ParentID == nil || *reply2.ParentID != thread.ID {
		t.Fatalf("reply to reply: %+v", reply2)
	}
	reviewer.do("GET", "/api/v1/notifications", "", &in)
	if in.Unread != 2 {
		t.Fatalf("thread author should hear replies: %+v", in)
	}

	// Permissions: only the author edits; resolve by thread author or editors.
	if code := writer.do("PUT", "/api/v1/pages/"+pg.ID+"/comments/"+thread.ID, `{"body":`+doc(txt("x"))+`}`, nil); code != http.StatusForbidden {
		t.Fatalf("edit someone else's comment: %d", code)
	}
	if code := reviewer.do("PUT", "/api/v1/pages/"+pg.ID+"/comments/"+thread.ID, `{"body":`+doc(txt("Quarterly for admins?"))+`}`, nil); code != 200 {
		t.Fatalf("edit own: %d", code)
	}
	if code := writer.do("POST", "/api/v1/pages/"+pg.ID+"/comments/"+reply.ID+"/resolve", `{}`, nil); code != http.StatusBadRequest {
		t.Fatalf("resolve a reply: %d", code)
	}
	var resolved struct {
		ResolvedAt *string
		ResolvedBy *struct{ ID string }
	}
	if code := writer.do("POST", "/api/v1/pages/"+pg.ID+"/comments/"+thread.ID+"/resolve", `{"resolved":true}`, &resolved); code != 200 || resolved.ResolvedAt == nil || resolved.ResolvedBy.ID != ids["writer"] {
		t.Fatalf("resolve: %d %+v", code, resolved)
	}
	// A new reply reopens it.
	reviewer.do("POST", "/api/v1/pages/"+pg.ID+"/comments", `{"parentId":"`+thread.ID+`","body":`+doc(txt("Not done yet"))+`}`, nil)
	var list struct {
		Comments []struct {
			ID         string
			ParentID   *string
			ResolvedAt *string
		}
	}
	reviewer.do("GET", "/api/v1/pages/"+pg.ID+"/comments", "", &list)
	if len(list.Comments) != 4 || list.Comments[0].ID != thread.ID || list.Comments[0].ResolvedAt != nil {
		t.Fatalf("comments: %+v", list)
	}

	// Editing the page tells watchers, and mentions in the page body reach the
	// newly mentioned only.
	if code := writer.do("PUT", "/api/v1/pages/"+pg.ID, `{"title":"Access control policy","baseVersion":1,"body":`+doc(txt("Admin access is reviewed quarterly. Owner: "), mentionNode(ids["reviewer"]))+`}`, nil); code != 200 {
		t.Fatalf("edit page: %d", code)
	}
	reviewer.do("GET", "/api/v1/notifications", "", &in)
	if in.Notifications[0].Kind != "mention" || !strings.Contains(in.Notifications[0].Body, "in the page Access control policy") {
		t.Fatalf("reviewer mention: %+v", in.Notifications[0])
	}
	owner.do("GET", "/api/v1/notifications", "", &in)
	if in.Notifications[0].Kind != "updated" || !strings.Contains(in.Notifications[0].Body, "updated the page (version 2)") {
		t.Fatalf("owner update: %+v", in.Notifications[0])
	}

	// A restricted page: watchers who lose access are not told.
	if code := owner.do("PUT", "/api/v1/pages/"+pg.ID+"/restrictions", `{"view":[{"type":"user","id":"`+ids["owner"]+`"},{"type":"user","id":"`+ids["writer"]+`"}],"edit":[]}`, nil); code != 200 {
		t.Fatalf("restrict: %d", code)
	}
	reviewer.do("GET", "/api/v1/notifications", "", &in)
	before := len(in.Notifications)
	writer.do("POST", "/api/v1/pages/"+pg.ID+"/comments", `{"body":`+doc(txt("Restricted now"))+`}`, nil)
	reviewer.do("GET", "/api/v1/notifications", "", &in)
	if len(in.Notifications) != before {
		t.Fatalf("reviewer without access was notified: %+v", in.Notifications[0])
	}
	owner.do("GET", "/api/v1/notifications", "", &in)
	if !strings.Contains(in.Notifications[0].Body, "Restricted now") {
		t.Fatalf("owner should be notified: %+v", in.Notifications[0])
	}

	// Watch and unwatch; delete a thread with its replies (author or admin only).
	var ws struct {
		Watching bool
		Watchers int
	}
	if code := writer.do("DELETE", "/api/v1/pages/"+pg.ID+"/watch", "", &ws); code != 200 || ws.Watching {
		t.Fatalf("unwatch: %d %+v", code, ws)
	}
	if code := writer.do("DELETE", "/api/v1/pages/"+pg.ID+"/comments/"+thread.ID, "", nil); code != http.StatusForbidden {
		t.Fatalf("delete someone else's thread: %d", code)
	}
	if code := owner.do("DELETE", "/api/v1/pages/"+pg.ID+"/comments/"+thread.ID, "", nil); code != http.StatusNoContent {
		t.Fatalf("admin delete: %d", code)
	}
	owner.do("GET", "/api/v1/pages/"+pg.ID+"/comments", "", &list)
	if len(list.Comments) != 1 {
		t.Fatalf("after delete: %+v", list)
	}
}
