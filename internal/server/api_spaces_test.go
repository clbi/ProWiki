package server

import (
	"net/http"
	"testing"
)

func TestSpacesAPI(t *testing.T) {
	h := newAPI(t)
	owner := devLogin(t, h, "owner@example.com")
	other := devLogin(t, h, "other@example.com")
	admin := devLogin(t, h, "admin@example.com")

	var created struct {
		Key    string
		MyRole string
	}
	if code := owner.do("POST", "/api/v1/spaces", `{"key":"pay","name":"Payments","type":"product"}`, &created); code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}
	if created.Key != "PAY" || created.MyRole != "admin" {
		t.Fatalf("created: %+v", created)
	}

	// Without a grant the space is invisible: listed nowhere and 404 on read.
	var list struct {
		Spaces    []struct{ Key string }
		CanCreate bool
	}
	if code := other.do("GET", "/api/v1/spaces", "", &list); code != 200 || len(list.Spaces) != 0 || !list.CanCreate {
		t.Fatalf("other list: %d %+v", code, list)
	}
	if code := other.do("GET", "/api/v1/spaces/PAY", "", nil); code != http.StatusNotFound {
		t.Fatalf("other get: %d", code)
	}
	if code := other.do("PATCH", "/api/v1/spaces/PAY", `{"name":"x"}`, nil); code != http.StatusNotFound {
		t.Fatalf("other patch: %d", code)
	}

	// Global admins see every space.
	if code := admin.do("GET", "/api/v1/spaces/PAY", "", nil); code != 200 {
		t.Fatalf("admin get: %d", code)
	}

	// Grant viewer to other: can read, cannot administer.
	var me struct{ User struct{ ID string } }
	other.do("GET", "/api/v1/me", "", &me)
	grant := `{"principalType":"user","principalId":"` + me.User.ID + `","role":"viewer"}`
	if code := owner.do("PUT", "/api/v1/spaces/PAY/members", grant, nil); code != http.StatusNoContent {
		t.Fatalf("grant: %d", code)
	}
	var view struct{ MyRole string }
	if code := other.do("GET", "/api/v1/spaces/pay", "", &view); code != 200 || view.MyRole != "viewer" {
		t.Fatalf("viewer get: %d %+v", code, view)
	}
	if code := other.do("PATCH", "/api/v1/spaces/PAY", `{"name":"x"}`, nil); code != http.StatusForbidden {
		t.Fatalf("viewer patch: %d", code)
	}
	if code := other.do("PUT", "/api/v1/spaces/PAY/members", grant, nil); code != http.StatusForbidden {
		t.Fatalf("viewer grant: %d", code)
	}
	var members struct{ Members []struct{ Name, Role string } }
	if code := other.do("GET", "/api/v1/spaces/PAY/members", "", &members); code != 200 || len(members.Members) != 2 {
		t.Fatalf("members: %d %+v", code, members)
	}

	// The last admin cannot be removed.
	var ownerMe struct{ User struct{ ID string } }
	owner.do("GET", "/api/v1/me", "", &ownerMe)
	if code := owner.do("DELETE", "/api/v1/spaces/PAY/members/user/"+ownerMe.User.ID, "", nil); code != http.StatusBadRequest {
		t.Fatalf("remove last admin: %d", code)
	}
	if code := owner.do("PATCH", "/api/v1/spaces/PAY", `{"name":"Payments Platform"}`, &view); code != 200 {
		t.Fatalf("owner patch: %d", code)
	}
	if code := owner.do("DELETE", "/api/v1/spaces/PAY/members/user/"+me.User.ID, "", nil); code != http.StatusNoContent {
		t.Fatalf("remove viewer: %d", code)
	}
	if code := other.do("GET", "/api/v1/spaces/PAY", "", nil); code != http.StatusNotFound {
		t.Fatalf("after removal: %d", code)
	}
}
