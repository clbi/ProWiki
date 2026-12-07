package server

import (
	"net/http"
	"testing"
)

func TestCRMAccess(t *testing.T) {
	h := newAPI(t)
	root := devLogin(t, h, "admin@example.com") // bootstrap superadmin
	sales := devLogin(t, h, "sales@example.com")
	viewer := devLogin(t, h, "viewer@example.com")
	var me struct {
		User    struct{ ID string }
		CRMRole string `json:"crmRole"`
	}
	sales.do("GET", "/api/v1/me", "", &me)
	salesID := me.User.ID
	if me.CRMRole != "" {
		t.Fatalf("new user has CRM role %q", me.CRMRole)
	}
	var vme struct{ User struct{ ID string } }
	viewer.do("GET", "/api/v1/me", "", &vme)
	var rme struct{ User struct{ ID string } }
	root.do("GET", "/api/v1/me", "", &rme)

	// Off by default, even for the superadmin.
	for _, c := range []*apiClient{root, sales} {
		if code := c.do("GET", "/api/v1/crm/deals", "", nil); code != http.StatusForbidden {
			t.Fatalf("deals without access: %d", code)
		}
	}
	// Only superadmins grant it.
	if code := sales.do("PUT", "/api/v1/crm/access/"+salesID, `{"role":"manager"}`, nil); code != http.StatusForbidden {
		t.Fatalf("self grant: %d", code)
	}
	if code := root.do("PUT", "/api/v1/crm/access/"+salesID, `{"role":"owner"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bad role: %d", code)
	}
	if code := root.do("PUT", "/api/v1/crm/access/00000000-0000-0000-0000-000000000000", `{"role":"editor"}`, nil); code != http.StatusNotFound {
		t.Fatalf("unknown user: %d", code)
	}
	for id, role := range map[string]string{salesID: "editor", vme.User.ID: "viewer", rme.User.ID: "manager"} {
		if code := root.do("PUT", "/api/v1/crm/access/"+id, `{"role":"`+role+`"}`, nil); code != http.StatusNoContent {
			t.Fatalf("grant %s: %d", role, code)
		}
	}
	sales.do("GET", "/api/v1/me", "", &me)
	if me.CRMRole != "editor" {
		t.Fatalf("crmRole after grant: %q", me.CRMRole)
	}
	var access struct{ Access []struct{ Role string } }
	if root.do("GET", "/api/v1/crm/access", "", &access); len(access.Access) != 3 {
		t.Fatalf("access list: %+v", access)
	}

	// The pipeline starts with default stages.
	var stages struct{ Stages []struct{ ID, Name string } }
	if sales.do("GET", "/api/v1/crm/stages", "", &stages); len(stages.Stages) != 5 || stages.Stages[0].Name != "New lead" {
		t.Fatalf("stages: %+v", stages)
	}
	if code := sales.do("POST", "/api/v1/crm/stages", `{"name":"Extra"}`, nil); code != http.StatusForbidden {
		t.Fatalf("editor creates stage: %d", code)
	}

	// Organization, contact, deal.
	var org struct{ ID, Name string }
	if code := sales.do("POST", "/api/v1/crm/organizations", `{"name":"Nordic Freight AB","website":"nordicfreight.example"}`, &org); code != http.StatusCreated {
		t.Fatalf("create org: %d", code)
	}
	if code := sales.do("POST", "/api/v1/crm/organizations", `{"name":"  "}`, nil); code != http.StatusBadRequest {
		t.Fatalf("org without name: %d", code)
	}
	var contact struct {
		ID           string
		Organization struct{ Name string }
	}
	if code := sales.do("POST", "/api/v1/crm/contacts", `{"name":"Lena Ek","email":"lena@nordicfreight.example","organizationId":"`+org.ID+`"}`, &contact); code != http.StatusCreated || contact.Organization.Name != "Nordic Freight AB" {
		t.Fatalf("create contact: %d %+v", code, contact)
	}
	if code := sales.do("POST", "/api/v1/crm/contacts", `{"name":"X","email":"nope"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bad email: %d", code)
	}
	if code := sales.do("POST", "/api/v1/crm/contacts", `{"name":"X","organizationId":"00000000-0000-0000-0000-000000000000"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("unknown org: %d", code)
	}
	type deal struct {
		ID, Title, Status string
		Value             float64
		Stage             struct{ ID, Name string }
		Organization      *struct{ Name string }
		Owner             *struct{ ID string }
		ClosedAt          *string
		NextActivity      *struct{ Subject string }
	}
	var d deal
	if code := sales.do("POST", "/api/v1/crm/deals", `{"title":"Fleet tracking","value":120000,"contactId":"`+contact.ID+`"}`, &d); code != http.StatusCreated {
		t.Fatalf("create deal: %d %+v", code, d)
	}
	if d.Stage.Name != "New lead" || d.Organization == nil || d.Organization.Name != "Nordic Freight AB" || d.Owner == nil || d.Owner.ID != salesID {
		t.Fatalf("deal defaults: %+v", d)
	}
	if code := viewer.do("PATCH", "/api/v1/crm/deals/"+d.ID, `{"value":1}`, nil); code != http.StatusForbidden {
		t.Fatalf("viewer edits: %d", code)
	}
	if code := sales.do("PATCH", "/api/v1/crm/deals/"+d.ID, `{"stageId":"`+stages.Stages[2].ID+`"}`, &d); code != 200 || d.Stage.Name != stages.Stages[2].Name {
		t.Fatalf("move deal: %d %+v", code, d)
	}
	if code := sales.do("PATCH", "/api/v1/crm/deals/"+d.ID, `{"currency":"kronor"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bad currency: %d", code)
	}

	// Activities show on the deal card and on the contact and organization.
	var act struct{ ID string }
	if code := sales.do("POST", "/api/v1/crm/activities", `{"kind":"call","subject":"Follow up demo","dealId":"`+d.ID+`","dueAt":"2030-01-02T09:00:00Z"}`, &act); code != http.StatusCreated {
		t.Fatalf("create activity: %d", code)
	}
	if code := sales.do("POST", "/api/v1/crm/activities", `{"kind":"note","subject":"Orphan"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("activity without record: %d", code)
	}
	if code := sales.do("POST", "/api/v1/crm/activities", `{"kind":"note","subject":"Met at fair","organizationId":"`+org.ID+`"}`, nil); code != http.StatusCreated {
		t.Fatalf("note: %d", code)
	}
	sales.do("GET", "/api/v1/crm/deals/"+d.ID, "", &d)
	if d.NextActivity == nil || d.NextActivity.Subject != "Follow up demo" {
		t.Fatalf("next activity: %+v", d.NextActivity)
	}
	var acts struct {
		Activities []struct {
			Subject string
			Done    bool
		}
	}
	if viewer.do("GET", "/api/v1/crm/activities?organization="+org.ID, "", &acts); len(acts.Activities) != 2 || acts.Activities[0].Subject != "Follow up demo" || !acts.Activities[1].Done {
		t.Fatalf("org activities: %+v", acts)
	}
	if sales.do("GET", "/api/v1/crm/activities?owner=me&open=true", "", &acts); len(acts.Activities) != 1 {
		t.Fatalf("my open activities: %+v", acts)
	}
	if code := sales.do("PATCH", "/api/v1/crm/activities/"+act.ID, `{"done":true}`, nil); code != 200 {
		t.Fatalf("complete activity: %d", code)
	}

	// Won and reopened.
	if code := sales.do("PATCH", "/api/v1/crm/deals/"+d.ID, `{"status":"won"}`, &d); code != 200 || d.Status != "won" || d.ClosedAt == nil {
		t.Fatalf("win: %d %+v", code, d)
	}
	var list struct{ Deals []deal }
	if sales.do("GET", "/api/v1/crm/deals?status=open", "", &list); len(list.Deals) != 0 {
		t.Fatalf("open deals after win: %+v", list)
	}
	if sales.do("GET", "/api/v1/crm/deals?status=won&q=fleet", "", &list); len(list.Deals) != 1 {
		t.Fatalf("won deals: %+v", list)
	}
	if code := sales.do("PATCH", "/api/v1/crm/deals/"+d.ID, `{"status":"open"}`, &d); code != 200 || d.ClosedAt != nil {
		t.Fatalf("reopen: %d %+v", code, d)
	}

	// Stages with deals cannot be deleted; deleting is for managers.
	if code := root.do("DELETE", "/api/v1/crm/stages/"+stages.Stages[2].ID, "", nil); code != http.StatusBadRequest {
		t.Fatalf("delete stage with deals: %d", code)
	}
	if code := root.do("DELETE", "/api/v1/crm/stages/"+stages.Stages[4].ID, "", nil); code != http.StatusNoContent {
		t.Fatalf("delete empty stage: %d", code)
	}
	if code := sales.do("DELETE", "/api/v1/crm/deals/"+d.ID, "", nil); code != http.StatusForbidden {
		t.Fatalf("editor deletes deal: %d", code)
	}
	if code := root.do("DELETE", "/api/v1/crm/organizations/"+org.ID, "", nil); code != http.StatusNoContent {
		t.Fatalf("delete org: %d", code)
	}
	sales.do("GET", "/api/v1/crm/deals/"+d.ID, "", &d)
	if d.Organization != nil {
		t.Fatalf("deal keeps deleted org: %+v", d)
	}
	if code := root.do("DELETE", "/api/v1/crm/deals/"+d.ID, "", nil); code != http.StatusNoContent {
		t.Fatalf("delete deal: %d", code)
	}
	if code := root.do("GET", "/api/v1/crm/deals/"+d.ID, "", nil); code != http.StatusNotFound {
		t.Fatalf("deleted deal: %d", code)
	}

	// Revoking closes the CRM again.
	if code := root.do("DELETE", "/api/v1/crm/access/"+salesID, "", nil); code != http.StatusNoContent {
		t.Fatalf("revoke: %d", code)
	}
	if code := sales.do("GET", "/api/v1/crm/organizations", "", nil); code != http.StatusForbidden {
		t.Fatalf("after revoke: %d", code)
	}
}
