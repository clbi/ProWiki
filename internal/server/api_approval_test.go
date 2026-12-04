package server

import (
	"net/http"
	"testing"
)

type approvalPage struct {
	ID         string
	Title      string
	Version    int
	Properties struct{ Status string }
	Approval   struct {
		Required   bool
		CanApprove bool
		CanManage  bool
		Approvers  []struct{ Type, ID, Name string }
		Draft      *struct {
			Title, State, AuthorName, DecisionComment string
			BaseVersion                               int
		}
	}
}

func TestPageApproval(t *testing.T) {
	h := newAPI(t)
	ciso := devLogin(t, h, "ciso@example.com")
	writer := devLogin(t, h, "writer@example.com")
	approver := devLogin(t, h, "approver@example.com")
	reader := devLogin(t, h, "reader@example.com")
	ids := map[string]string{}
	for name, c := range map[string]*apiClient{"writer": writer, "approver": approver, "reader": reader} {
		var me struct{ User struct{ ID string } }
		c.do("GET", "/api/v1/me", "", &me)
		ids[name] = me.User.ID
	}
	ciso.do("POST", "/api/v1/spaces", `{"key":"ISMS","name":"ISMS","type":"management-system"}`, nil)
	for name, role := range map[string]string{"writer": "editor", "approver": "editor", "reader": "viewer"} {
		ciso.do("PUT", "/api/v1/spaces/ISMS/members", `{"principalType":"user","principalId":"`+ids[name]+`","role":"`+role+`"}`, nil)
	}
	var pg approvalPage
	ciso.do("POST", "/api/v1/spaces/ISMS/pages", `{"title":"Access control policy","body":{"type":"doc","content":[]}}`, &pg)
	doc := func(text string) string {
		return `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + text + `"}]}]}`
	}

	// Only space admins manage approval.
	if code := writer.do("PUT", "/api/v1/pages/"+pg.ID+"/approval", `{"required":true,"approvers":[]}`, nil); code != http.StatusForbidden {
		t.Fatalf("editor manages approval: %d", code)
	}
	if code := ciso.do("PUT", "/api/v1/pages/"+pg.ID+"/approval", `{"required":true,"approvers":[{"type":"user","id":"`+ids["approver"]+`"}]}`, &pg); code != 200 ||
		!pg.Approval.Required || len(pg.Approval.Approvers) != 1 || pg.Approval.Approvers[0].Name != "approver@example.com" {
		t.Fatalf("set approval: %d %+v", code, pg.Approval)
	}

	// Saving creates a draft; readers still see version 1 and no draft.
	if code := writer.do("PUT", "/api/v1/pages/"+pg.ID, `{"title":"Access control policy","body":`+doc("MFA everywhere")+`,"baseVersion":1}`, &pg); code != 200 ||
		pg.Version != 1 || pg.Approval.Draft == nil || pg.Approval.Draft.State != "pending" || pg.Approval.CanApprove || pg.Properties.Status != "in_review" {
		t.Fatalf("submit: %d %+v", code, pg)
	}
	var seen approvalPage
	if reader.do("GET", "/api/v1/pages/"+pg.ID, "", &seen); seen.Version != 1 || seen.Approval.Draft != nil {
		t.Fatalf("reader: %+v", seen)
	}
	if code := reader.do("GET", "/api/v1/pages/"+pg.ID+"/draft", "", nil); code != http.StatusNotFound {
		t.Fatalf("reader draft: %d", code)
	}
	var draft struct{ Body map[string]any }
	if code := approver.do("GET", "/api/v1/pages/"+pg.ID+"/draft", "", &draft); code != 200 || draft.Body == nil {
		t.Fatalf("approver draft: %d", code)
	}
	var mine struct {
		Approvals []struct{ PageID, AuthorName string }
	}
	if approver.do("GET", "/api/v1/approvals", "", &mine); len(mine.Approvals) != 1 || mine.Approvals[0].AuthorName != "writer@example.com" {
		t.Fatalf("my approvals: %+v", mine)
	}
	if writer.do("GET", "/api/v1/approvals", "", &mine); len(mine.Approvals) != 0 {
		t.Fatalf("author sees own: %+v", mine)
	}

	// The space admin is not a listed approver; the writer cannot approve.
	if code := ciso.do("POST", "/api/v1/pages/"+pg.ID+"/draft/approve", `{}`, nil); code != http.StatusForbidden {
		t.Fatalf("non-approver: %d", code)
	}
	if code := approver.do("POST", "/api/v1/pages/"+pg.ID+"/draft/reject", `{"comment":""}`, nil); code != http.StatusBadRequest {
		t.Fatalf("reject without comment: %d", code)
	}
	if code := approver.do("POST", "/api/v1/pages/"+pg.ID+"/draft/reject", `{"comment":"Name the MFA methods."}`, &pg); code != 200 ||
		pg.Approval.Draft.State != "rejected" || pg.Approval.Draft.DecisionComment != "Name the MFA methods." {
		t.Fatalf("reject: %d %+v", code, pg.Approval)
	}
	if code := approver.do("POST", "/api/v1/pages/"+pg.ID+"/draft/approve", `{}`, nil); code != http.StatusConflict {
		t.Fatalf("approve rejected: %d", code)
	}

	// Revise and approve: version 2 is published, authored by the writer.
	writer.do("PUT", "/api/v1/pages/"+pg.ID, `{"title":"Access control policy","body":`+doc("MFA with passkeys or TOTP")+`,"baseVersion":1}`, &pg)
	if code := approver.do("POST", "/api/v1/pages/"+pg.ID+"/draft/approve", `{"comment":"Good"}`, &pg); code != 200 ||
		pg.Version != 2 || pg.Approval.Draft != nil || pg.Properties.Status != "approved" {
		t.Fatalf("approve: %d %+v", code, pg)
	}
	var versions struct {
		Versions []struct {
			Version                    int
			AuthorName, ApprovedByName string
		}
	}
	if reader.do("GET", "/api/v1/pages/"+pg.ID+"/versions", "", &versions); versions.Versions[0].AuthorName != "writer@example.com" ||
		versions.Versions[0].ApprovedByName != "approver@example.com" {
		t.Fatalf("versions: %+v", versions)
	}

	// The author cannot approve their own changes, even as an approver.
	approver.do("PUT", "/api/v1/pages/"+pg.ID, `{"title":"Access control policy v3","body":`+doc("x")+`,"baseVersion":2}`, nil)
	if code := approver.do("POST", "/api/v1/pages/"+pg.ID+"/draft/approve", `{}`, nil); code != http.StatusBadRequest {
		t.Fatalf("self approval: %d", code)
	}
	// Restoring goes through approval too; the newer edit replaces the draft.
	if code := writer.do("POST", "/api/v1/pages/"+pg.ID+"/versions/1/restore", "", &pg); code != 200 || pg.Version != 2 || pg.Approval.Draft.AuthorName != "writer@example.com" {
		t.Fatalf("restore: %d %+v", code, pg)
	}
	// Discarding: the author can, a reader cannot.
	if code := reader.do("DELETE", "/api/v1/pages/"+pg.ID+"/draft", "", nil); code != http.StatusForbidden {
		t.Fatalf("reader discard: %d", code)
	}
	if code := writer.do("DELETE", "/api/v1/pages/"+pg.ID+"/draft", "", &pg); code != 200 || pg.Approval.Draft != nil {
		t.Fatalf("discard: %d %+v", code, pg)
	}
	// With no approvers listed, space admins approve; turning approval off publishes directly.
	ciso.do("PUT", "/api/v1/pages/"+pg.ID+"/approval", `{"required":true,"approvers":[]}`, nil)
	writer.do("PUT", "/api/v1/pages/"+pg.ID, `{"title":"Access control policy","body":`+doc("v3")+`,"baseVersion":2}`, nil)
	if code := ciso.do("POST", "/api/v1/pages/"+pg.ID+"/draft/approve", `{}`, &pg); code != 200 || pg.Version != 3 {
		t.Fatalf("admin approves: %d %+v", code, pg)
	}
	ciso.do("PUT", "/api/v1/pages/"+pg.ID+"/approval", `{"required":false,"approvers":[]}`, nil)
	if writer.do("PUT", "/api/v1/pages/"+pg.ID, `{"title":"Access control policy","body":`+doc("v4")+`,"baseVersion":3}`, &pg); pg.Version != 4 {
		t.Fatalf("no approval: %+v", pg)
	}
}
