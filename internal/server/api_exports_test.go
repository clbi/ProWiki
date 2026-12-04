package server

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestExports(t *testing.T) {
	h := newAPI(t)
	admin := devLogin(t, h, "admin@example.com")
	pm := devLogin(t, h, "pm@example.com")
	viewer := devLogin(t, h, "viewer@example.com")
	outsider := devLogin(t, h, "outsider@example.com")
	var vme struct{ User struct{ ID string } }
	viewer.do("GET", "/api/v1/me", "", &vme)
	pm.do("POST", "/api/v1/spaces", `{"key":"PAY","name":"Payments","type":"product"}`, nil)
	pm.do("PUT", "/api/v1/spaces/PAY/members", `{"principalType":"user","principalId":"`+vme.User.ID+`","role":"viewer"}`, nil)
	pm.do("POST", "/api/v1/spaces/PAY/items", `{"type":"story","title":"Pay with Swish","dueDate":"2027-01-31","labels":["mobile","swish"]}`, nil)
	pm.do("POST", "/api/v1/spaces/PAY/items", `{"type":"risk","title":"=cmd|' /C calc'!A0"}`, nil)
	pm.do("PUT", "/api/v1/items/PAY-2/risk", `{"likelihood":4,"impact":3,"category":"security"}`, nil)
	var pg struct{ ID string }
	pm.do("POST", "/api/v1/spaces/PAY/pages", `{"title":"Checkout spec","body":{"type":"doc","content":[]}}`, &pg)
	pm.do("POST", "/api/v1/pages/"+pg.ID+"/comments", `{"body":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"LGTM"}]}]}}`, nil)
	if code, _ := pm.uploadFiles("/api/v1/pages/"+pg.ID+"/attachments", map[string]string{"flow.txt": "step 1"}); code != http.StatusCreated {
		t.Fatalf("upload: %d", code)
	}
	pm.do("POST", "/api/v1/spaces/PAY/controls", `{"ref":"C-01","title":"Log masking","status":"implemented"}`, nil)
	admin.do("POST", "/api/v1/framework-library/iso27001-2022", "", nil)

	readCSV := func(c *apiClient, path string) [][]string {
		t.Helper()
		rec := c.download(path)
		if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(rec.Body.String(), "\xef\xbb\xbf"))).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}

	// Items: dates and labels; the query narrows.
	rows := readCSV(viewer, "/api/v1/exports/items?space=PAY&q=type+%3D+story")
	if len(rows) != 2 || rows[0][0] != "Key" || rows[1][0] != "PAY-1" || rows[1][9] != "mobile, swish" || rows[1][11] != "2027-01-31 00:00" {
		t.Fatalf("items: %v", rows)
	}
	// Risks: scores, and formula-looking text is defused.
	rows = readCSV(viewer, "/api/v1/exports/risks?space=PAY")
	if len(rows) != 2 || rows[1][0] != "PAY-2" || !strings.HasPrefix(rows[1][1], "'=") || rows[1][11] != "12" {
		t.Fatalf("risks: %v", rows)
	}
	// Outsiders get an empty register, not someone else's risks.
	if rows = readCSV(outsider, "/api/v1/exports/risks"); len(rows) != 1 {
		t.Fatalf("outsider risks: %v", rows)
	}
	if rec := outsider.download("/api/v1/spaces/PAY/exports/controls"); rec.Code != http.StatusNotFound {
		t.Fatalf("outsider controls: %d", rec.Code)
	}
	if rows = readCSV(viewer, "/api/v1/spaces/PAY/exports/controls"); len(rows) != 2 || rows[1][0] != "C-01" {
		t.Fatalf("controls: %v", rows)
	}
	if rows = readCSV(viewer, "/api/v1/spaces/PAY/exports/pages"); len(rows) != 2 || rows[1][0] != "Checkout spec" || !strings.HasSuffix(rows[1][11], "/pages/"+pg.ID) {
		t.Fatalf("pages: %v", rows)
	}
	if rows = readCSV(viewer, "/api/v1/spaces/PAY/exports/soa?framework=iso27001-2022"); len(rows) != 94 {
		t.Fatalf("soa: %d rows", len(rows))
	}

	// XLSX is a zip workbook.
	rec := viewer.download("/api/v1/exports/risks?format=xlsx")
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Disposition"), ".xlsx") {
		t.Fatalf("xlsx: %d", rec.Code)
	}
	if _, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len())); err != nil {
		t.Fatalf("xlsx zip: %v", err)
	}
	if rec := viewer.download("/api/v1/exports/risks?format=pdf"); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad format: %d", rec.Code)
	}

	// Space export: space admins only.
	if rec := viewer.download("/api/v1/spaces/PAY/export"); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Fatalf("viewer export: %d", rec.Code)
	}
	rec = pm.download("/api/v1/spaces/PAY/export")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("export: %d %s", rec.Code, rec.Body)
	}
	z, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, f := range z.File {
		rc, _ := f.Open()
		files[f.Name], _ = io.ReadAll(rc)
		_ = rc.Close()
	}
	var manifest struct {
		Format                    string
		Pages, Items, Attachments int
		Problems                  []string
	}
	_ = json.Unmarshal(files["manifest.json"], &manifest)
	if manifest.Format != "prowiki-space-export" || manifest.Pages != 1 || manifest.Items != 2 || manifest.Attachments != 1 || len(manifest.Problems) != 0 {
		t.Fatalf("manifest: %+v", manifest)
	}
	for _, name := range []string{"space.json", "members.json", "item-types.json", "workflows.json", "controls.json", "risk-matrix.json", "items/PAY-1.json", "items/PAY-2.json", "pages/" + pg.ID + ".json"} {
		if len(files[name]) == 0 {
			t.Fatalf("missing %s", name)
		}
	}
	var page struct {
		Page     struct{ Title string }
		Comments struct{ Comments []any }
	}
	_ = json.Unmarshal(files["pages/"+pg.ID+".json"], &page)
	if page.Page.Title != "Checkout spec" || len(page.Comments.Comments) != 1 {
		t.Fatalf("page file: %s", files["pages/"+pg.ID+".json"])
	}
	found := false
	for name, data := range files {
		if strings.HasPrefix(name, "attachments/") && strings.HasSuffix(name, "/flow.txt") && string(data) == "step 1" {
			found = true
		}
	}
	if !found {
		t.Fatal("attachment missing from export")
	}
}
