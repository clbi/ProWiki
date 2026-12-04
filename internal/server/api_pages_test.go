package server

import (
	"net/http"
	"testing"
)

const docJSON = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hello"}]}]}`

func TestPagesAPI(t *testing.T) {
	h := newAPI(t)
	owner := devLogin(t, h, "owner@example.com")
	editor := devLogin(t, h, "editor@example.com")
	outsider := devLogin(t, h, "outsider@example.com")

	owner.do("POST", "/api/v1/spaces", `{"key":"DOC","name":"Docs"}`, nil)
	var em struct{ User struct{ ID string } }
	editor.do("GET", "/api/v1/me", "", &em)
	owner.do("PUT", "/api/v1/spaces/DOC/members", `{"principalType":"user","principalId":"`+em.User.ID+`","role":"editor"}`, nil)

	var root struct {
		ID      string
		Version int
	}
	if code := editor.do("POST", "/api/v1/spaces/DOC/pages", `{"title":"Handbook","body":`+docJSON+`}`, &root); code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}
	var child struct{ ID string }
	if code := editor.do("POST", "/api/v1/spaces/DOC/pages", `{"title":"Onboarding","parentId":"`+root.ID+`"}`, &child); code != http.StatusCreated {
		t.Fatalf("create child: %d", code)
	}

	var view struct {
		Title     string
		Version   int
		SpaceKey  string
		Ancestors []struct{ Title string }
		CanEdit   bool
	}
	if code := editor.do("GET", "/api/v1/pages/"+child.ID, "", &view); code != 200 || view.SpaceKey != "DOC" || len(view.Ancestors) != 1 || !view.CanEdit {
		t.Fatalf("get child: %d %+v", code, view)
	}
	if code := outsider.do("GET", "/api/v1/pages/"+child.ID, "", nil); code != http.StatusNotFound {
		t.Fatalf("outsider get: %d", code)
	}

	// Edit with conflict detection.
	if code := editor.do("PUT", "/api/v1/pages/"+root.ID, `{"title":"Handbook 2","body":`+docJSON+`,"baseVersion":1}`, &view); code != 200 || view.Version != 2 {
		t.Fatalf("update: %d %+v", code, view)
	}
	if code := owner.do("PUT", "/api/v1/pages/"+root.ID, `{"title":"Stale","baseVersion":1}`, nil); code != http.StatusConflict {
		t.Fatalf("stale update: %d", code)
	}
	var versions struct{ Versions []struct{ Version int } }
	if code := editor.do("GET", "/api/v1/pages/"+root.ID+"/versions", "", &versions); code != 200 || len(versions.Versions) != 2 {
		t.Fatalf("versions: %d %+v", code, versions)
	}
	if code := editor.do("POST", "/api/v1/pages/"+root.ID+"/versions/1/restore", "", &view); code != 200 || view.Title != "Handbook" || view.Version != 3 {
		t.Fatalf("restore: %d %+v", code, view)
	}

	// Restrictions: an editor must keep themselves in the list.
	var om struct{ User struct{ ID string } }
	owner.do("GET", "/api/v1/me", "", &om)
	onlyOwner := `{"view":[{"type":"user","id":"` + om.User.ID + `"}],"edit":[]}`
	if code := editor.do("PUT", "/api/v1/pages/"+root.ID+"/restrictions", onlyOwner, nil); code != http.StatusBadRequest {
		t.Fatalf("editor locking self out: %d", code)
	}
	// The space admin may restrict the page to themselves; the editor loses the page and its child.
	if code := owner.do("PUT", "/api/v1/pages/"+root.ID+"/restrictions", onlyOwner, nil); code != 200 {
		t.Fatalf("owner restrict: %d", code)
	}
	if code := editor.do("GET", "/api/v1/pages/"+child.ID, "", nil); code != http.StatusNotFound {
		t.Fatalf("editor on restricted child: %d", code)
	}
	var tree struct{ Pages []struct{ Title string } }
	if code := editor.do("GET", "/api/v1/spaces/DOC/pages", "", &tree); code != 200 || len(tree.Pages) != 0 {
		t.Fatalf("editor tree: %d %+v", code, tree)
	}
	owner.do("PUT", "/api/v1/pages/"+root.ID+"/restrictions", `{"view":[],"edit":[]}`, nil)

	// Move the child to the root and delete it.
	if code := editor.do("POST", "/api/v1/pages/"+child.ID+"/move", `{"parentId":null,"index":0}`, nil); code != http.StatusNoContent {
		t.Fatalf("move: %d", code)
	}
	if code := editor.do("POST", "/api/v1/pages/"+root.ID+"/move", `{"parentId":"`+root.ID+`","index":0}`, nil); code != http.StatusBadRequest {
		t.Fatalf("move under self: %d", code)
	}
	if code := editor.do("DELETE", "/api/v1/pages/"+child.ID, "", nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	if code := editor.do("GET", "/api/v1/pages/"+child.ID, "", nil); code != http.StatusNotFound {
		t.Fatalf("deleted page: %d", code)
	}
}
