package server

import (
	"context"
	"net/http"
	"net/url"
	"testing"
)

func TestArchiveSpace(t *testing.T) {
	h := newAPI(t)
	owner := devLogin(t, h, "owner@example.com")
	editor := devLogin(t, h, "editor@example.com")
	root := devLogin(t, h, "admin@example.com") // bootstrap superadmin

	var me struct{ User struct{ ID string } }
	editor.do("GET", "/api/v1/me", "", &me)
	owner.do("POST", "/api/v1/spaces", `{"key":"OLD","name":"Old project"}`, nil)
	owner.do("PUT", "/api/v1/spaces/OLD/members", `{"principalType":"user","principalId":"`+me.User.ID+`","role":"editor"}`, nil)
	var pg struct{ ID string }
	owner.do("POST", "/api/v1/spaces/OLD/pages", `{"title":"Zebrafish notes"}`, &pg)
	owner.do("POST", "/api/v1/spaces/OLD/items", `{"type":"task","title":"Zebrafish task"}`, nil)

	// Editors cannot archive.
	if code := editor.do("POST", "/api/v1/spaces/OLD/archive", "", nil); code != http.StatusForbidden {
		t.Fatalf("editor archive: %d", code)
	}
	var sv struct {
		ArchivedAt *string
		MyRole     string
		CanArchive bool
		CanDelete  bool
	}
	if code := owner.do("POST", "/api/v1/spaces/OLD/archive", "", &sv); code != 200 || sv.ArchivedAt == nil || sv.MyRole != "viewer" || !sv.CanArchive || sv.CanDelete {
		t.Fatalf("archive: %d %+v", code, sv)
	}
	if code := owner.do("POST", "/api/v1/spaces/OLD/archive", "", nil); code != http.StatusBadRequest {
		t.Fatalf("archive twice: %d", code)
	}

	// Hidden from the space list and from search across spaces.
	var list struct{ Spaces []struct{ Key string } }
	editor.do("GET", "/api/v1/spaces", "", &list)
	if len(list.Spaces) != 0 {
		t.Fatalf("list: %+v", list)
	}
	var archived struct {
		Spaces []struct {
			Key        string
			CanArchive bool
		}
	}
	if code := editor.do("GET", "/api/v1/archived-spaces", "", &archived); code != 200 || len(archived.Spaces) != 1 || archived.Spaces[0].CanArchive {
		t.Fatalf("archived list: %d %+v", code, archived)
	}
	var found searchResp
	editor.do("GET", "/api/v1/search?q="+url.QueryEscape("zebrafish"), "", &found)
	if got := found.titles(); got != "" {
		t.Fatalf("search across spaces: %q", got)
	}
	editor.do("GET", "/api/v1/search?space=OLD&q=zebrafish", "", &found)
	if got := found.titles(); got == "" {
		t.Fatal("search in the archived space finds nothing")
	}
	var items struct{ Items []struct{ Key string } }
	editor.do("GET", "/api/v1/items", "", &items)
	if len(items.Items) != 0 {
		t.Fatalf("items across spaces: %+v", items)
	}

	// Still readable directly, but read-only for everyone.
	if code := editor.do("GET", "/api/v1/items/OLD-1", "", nil); code != 200 {
		t.Fatalf("read item: %d", code)
	}
	if code := editor.do("GET", "/api/v1/pages/"+pg.ID, "", nil); code != 200 {
		t.Fatalf("read page: %d", code)
	}
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/api/v1/spaces/OLD/items", `{"type":"task","title":"New"}`},
		{"PATCH", "/api/v1/items/OLD-1", `{"title":"Changed"}`},
		{"POST", "/api/v1/items/OLD-1/comments", `{"body":"hi"}`},
		{"POST", "/api/v1/spaces/OLD/pages", `{"title":"New"}`},
		{"POST", "/api/v1/pages/" + pg.ID + "/comments", `{"body":` + doc(`{"type":"paragraph","content":[`+txt("hi")+`]}`) + `}`},
		{"PATCH", "/api/v1/spaces/OLD", `{"name":"Renamed"}`},
	} {
		for _, who := range []*apiClient{editor, owner, root} {
			if code := who.do(c.method, c.path, c.body, nil); code != http.StatusForbidden {
				t.Fatalf("%s %s on archived space: %d", c.method, c.path, code)
			}
		}
	}

	// Space admins restore it.
	sv.ArchivedAt = nil
	if code := owner.do("POST", "/api/v1/spaces/OLD/unarchive", "", &sv); code != 200 || sv.ArchivedAt != nil || sv.MyRole != "admin" {
		t.Fatalf("unarchive: %d %+v", code, sv)
	}
	if code := editor.do("PATCH", "/api/v1/items/OLD-1", `{"title":"Changed"}`, nil); code != 200 {
		t.Fatalf("edit after restore: %d", code)
	}
	editor.do("GET", "/api/v1/spaces", "", &list)
	if len(list.Spaces) != 1 {
		t.Fatalf("list after restore: %+v", list)
	}
}

func TestDeleteSpace(t *testing.T) {
	h, pool := newAPIWithPool(t)
	owner := devLogin(t, h, "owner@example.com")
	root := devLogin(t, h, "admin@example.com") // bootstrap superadmin
	ctx := context.Background()

	owner.do("POST", "/api/v1/spaces", `{"key":"GONE","name":"Gone","type":"product"}`, nil)
	owner.do("POST", "/api/v1/spaces", `{"key":"KEEP","name":"Keep"}`, nil)
	var pg struct{ ID string }
	owner.do("POST", "/api/v1/spaces/GONE/pages", `{"title":"Plan"}`, &pg)
	owner.do("POST", "/api/v1/spaces/GONE/items", `{"type":"task","title":"One"}`, nil)
	owner.do("POST", "/api/v1/spaces/KEEP/items", `{"type":"task","title":"Linked"}`, nil)
	if code := owner.do("POST", "/api/v1/items/KEEP-1/links", `{"type":"blocks","target":"GONE-1"}`, nil); code != 200 {
		t.Fatalf("link: %d", code)
	}
	owner.uploadFiles("/api/v1/pages/"+pg.ID+"/attachments", map[string]string{"a.txt": "hello"})

	// Space admins cannot delete; only superadmins.
	if code := owner.do("DELETE", "/api/v1/spaces/GONE", `{"confirm":"GONE"}`, nil); code != http.StatusForbidden {
		t.Fatalf("space admin delete: %d", code)
	}
	var counts struct{ Pages, Items, Attachments int }
	if code := root.do("GET", "/api/v1/spaces/GONE/contents", "", &counts); code != 200 || counts.Pages != 1 || counts.Items != 1 || counts.Attachments != 1 {
		t.Fatalf("contents: %d %+v", code, counts)
	}
	if code := root.do("DELETE", "/api/v1/spaces/GONE", `{"confirm":"gone?"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("wrong confirmation: %d", code)
	}
	if code := root.do("DELETE", "/api/v1/spaces/GONE", `{"confirm":"GONE"}`, nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	if code := root.do("GET", "/api/v1/spaces/GONE", "", nil); code != http.StatusNotFound {
		t.Fatalf("get after delete: %d", code)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM items i JOIN spaces s ON s.id = i.space_id WHERE s.key = 'GONE')
		+ (SELECT count(*) FROM attachments a WHERE NOT EXISTS (SELECT 1 FROM spaces s WHERE s.id = a.space_id))
		+ (SELECT count(*) FROM item_links l WHERE NOT EXISTS (SELECT 1 FROM items i WHERE i.id = l.target_id))`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("left behind: %d %v", left, err)
	}
	var logged int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'space.delete'
		AND metadata->'contents'->>'items' = '1'`).Scan(&logged); err != nil || logged != 1 {
		t.Fatalf("audit: %d %v", logged, err)
	}
	// The other space and its item are untouched, and the key can be reused.
	if code := owner.do("GET", "/api/v1/items/KEEP-1", "", nil); code != 200 {
		t.Fatalf("other space: %d", code)
	}
	if code := owner.do("POST", "/api/v1/spaces", `{"key":"GONE","name":"Again"}`, nil); code != http.StatusCreated {
		t.Fatalf("reuse key: %d", code)
	}
}
