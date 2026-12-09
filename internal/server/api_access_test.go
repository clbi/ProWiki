package server

import (
	"net/http"
	"testing"
)

func TestAccessOverview(t *testing.T) {
	h := newAPI(t)
	admin := devLogin(t, h, "admin@example.com") // bootstrap superadmin
	owner := devLogin(t, h, "owner@example.com")
	ada := devLogin(t, h, "ada@example.com")
	bob := devLogin(t, h, "bob@example.com")
	id := func(c *apiClient) string {
		var me struct{ User struct{ ID string } }
		c.do("GET", "/api/v1/me", "", &me)
		return me.User.ID
	}
	ownerID, adaID, bobID := id(owner), id(ada), id(bob)

	owner.do("POST", "/api/v1/spaces", `{"key":"OPS","name":"Operations","type":"product"}`, nil)
	owner.do("POST", "/api/v1/spaces", `{"key":"HRX","name":"People","type":"general"}`, nil)
	var hr, contractors struct{ ID string }
	admin.do("POST", "/api/v1/groups", `{"name":"HR"}`, &hr)
	admin.do("POST", "/api/v1/groups", `{"name":"Contractors"}`, &contractors)
	admin.do("POST", "/api/v1/groups/"+hr.ID+"/members", `{"userId":"`+adaID+`"}`, nil)
	admin.do("POST", "/api/v1/groups/"+contractors.ID+"/members", `{"userId":"`+bobID+`"}`, nil)

	// Ada: editor directly in OPS, viewer through HR. Bob: viewer directly
	// in OPS and in HRX, but Contractors are denied HRX.
	owner.do("PUT", "/api/v1/spaces/OPS/members", `{"principalType":"user","principalId":"`+adaID+`","role":"editor"}`, nil)
	owner.do("PUT", "/api/v1/spaces/OPS/members", `{"principalType":"group","principalId":"`+hr.ID+`","role":"viewer"}`, nil)
	owner.do("PUT", "/api/v1/spaces/OPS/members", `{"principalType":"user","principalId":"`+bobID+`","role":"viewer"}`, nil)
	owner.do("PUT", "/api/v1/spaces/HRX/members", `{"principalType":"user","principalId":"`+bobID+`","role":"viewer"}`, nil)
	if code := owner.do("PUT", "/api/v1/spaces/HRX/denied-groups/"+contractors.ID, "", nil); code >= 300 {
		t.Fatalf("deny: %d", code)
	}

	// A page only the owner may view, an item only HR sees.
	var pg struct{ ID string }
	owner.do("POST", "/api/v1/spaces/OPS/pages", `{"title":"Salaries"}`, &pg)
	if code := owner.do("PUT", "/api/v1/pages/"+pg.ID+"/restrictions", `{"view":[{"type":"user","id":"`+ownerID+`"}],"edit":[]}`, nil); code != 200 {
		t.Fatalf("restrict page: %d", code)
	}
	var it itemResp
	owner.do("POST", "/api/v1/spaces/OPS/items", `{"type":"bug","title":"Payroll leak"}`, &it)
	if code := owner.do("PUT", "/api/v1/items/"+it.Key+"/restrictions", `{"view":[{"type":"group","id":"`+hr.ID+`"}]}`, nil); code != 200 {
		t.Fatalf("restrict item: %d", code)
	}

	// Only global admins see the overview.
	for _, c := range []*apiClient{owner, ada} {
		if code := c.do("GET", "/api/v1/admin/access/spaces", "", nil); code != http.StatusForbidden {
			t.Fatalf("non-admin overview: %d", code)
		}
		if code := c.do("GET", "/api/v1/admin/access/users/"+adaID, "", nil); code != http.StatusForbidden {
			t.Fatalf("non-admin user access: %d", code)
		}
	}

	var overview struct {
		Spaces []struct {
			Key    string
			Grants []struct {
				Type, Name, Role string
				Members          int
			}
			Denied                           []struct{ Name string }
			RestrictedPages, RestrictedItems int
		}
	}
	if code := admin.do("GET", "/api/v1/admin/access/spaces", "", &overview); code != 200 {
		t.Fatalf("overview: %d", code)
	}
	bySpace := map[string]int{}
	for i, s := range overview.Spaces {
		bySpace[s.Key] = i
	}
	ops, hrx := overview.Spaces[bySpace["OPS"]], overview.Spaces[bySpace["HRX"]]
	if len(ops.Grants) != 4 || ops.Grants[0].Role != "admin" || ops.RestrictedPages != 1 || ops.RestrictedItems != 1 {
		t.Fatalf("OPS: %+v", ops)
	}
	var group bool
	for _, g := range ops.Grants {
		if g.Type == "group" && g.Name == "HR" && g.Members == 1 && g.Role == "viewer" {
			group = true
		}
	}
	if !group || len(hrx.Denied) != 1 || hrx.Denied[0].Name != "Contractors" {
		t.Fatalf("grants/denied: %+v %+v", ops, hrx)
	}

	var restr struct {
		Pages []struct {
			Title string
			View  []struct{ ID string }
		}
		Items []struct {
			Key     string
			Allowed []struct{ Name string }
		}
	}
	if code := admin.do("GET", "/api/v1/admin/access/spaces/OPS", "", &restr); code != 200 || len(restr.Pages) != 1 || restr.Pages[0].View[0].ID != ownerID ||
		len(restr.Items) != 1 || restr.Items[0].Key != it.Key || restr.Items[0].Allowed[0].Name != "HR" {
		t.Fatalf("restrictions: %d %+v", code, restr)
	}

	type userSpace struct {
		Key, Role            string
		Grants               []struct{ Type, Role string }
		DeniedBy             []struct{ Name string }
		BypassesRestrictions bool
		Pages                []struct{ CanView, CanEdit bool }
		Items                []struct{ CanView bool }
	}
	var ua struct {
		GlobalAdmin bool
		Groups      []struct{ Name string }
		Spaces      []userSpace
	}
	if code := admin.do("GET", "/api/v1/admin/access/users/"+adaID, "", &ua); code != 200 || ua.GlobalAdmin || len(ua.Groups) != 1 || len(ua.Spaces) != 1 {
		t.Fatalf("ada: %d %+v", code, ua)
	}
	s := ua.Spaces[0]
	if s.Key != "OPS" || s.Role != "editor" || len(s.Grants) != 2 || s.BypassesRestrictions ||
		len(s.Pages) != 1 || s.Pages[0].CanView || len(s.Items) != 1 || !s.Items[0].CanView {
		t.Fatalf("ada OPS: %+v", s)
	}

	ua.Spaces = nil
	admin.do("GET", "/api/v1/admin/access/users/"+bobID, "", &ua)
	roles := map[string]userSpace{}
	for _, s := range ua.Spaces {
		roles[s.Key] = s
	}
	if roles["OPS"].Role != "viewer" || roles["OPS"].Items[0].CanView || roles["HRX"].Role != "none" || len(roles["HRX"].DeniedBy) != 1 {
		t.Fatalf("bob: %+v", ua.Spaces)
	}

	// The owner is space admin in both and passes every restriction.
	ua.Spaces = nil
	admin.do("GET", "/api/v1/admin/access/users/"+ownerID, "", &ua)
	for _, s := range ua.Spaces {
		if s.Role != "admin" || !s.BypassesRestrictions {
			t.Fatalf("owner: %+v", s)
		}
	}

	if code := admin.do("GET", "/api/v1/admin/access/users/not-a-uuid", "", nil); code != http.StatusNotFound {
		t.Fatalf("bad id: %d", code)
	}
	if code := admin.do("GET", "/api/v1/admin/access/users/00000000-0000-0000-0000-000000000000", "", nil); code != http.StatusNotFound {
		t.Fatalf("unknown user: %d", code)
	}
	if code := admin.do("GET", "/api/v1/admin/access/spaces/NOPE", "", nil); code != http.StatusNotFound {
		t.Fatalf("unknown space: %d", code)
	}
}
