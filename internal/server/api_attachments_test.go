package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clbi/prowiki/internal/auth"
)

type attachmentJSON struct {
	ID          string
	Filename    string
	ContentType string
	Size        int64
	URL         string
	PageID      *string
	ItemID      *string
}

// uploadFiles posts files (name → content) as multipart/form-data.
func (c *apiClient) uploadFiles(path string, files map[string]string) (int, []attachmentJSON) {
	c.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for name, content := range files {
		fw, _ := mw.CreateFormFile("file", name)
		_, _ = fw.Write([]byte(content))
	}
	_ = mw.Close()
	r := httptest.NewRequest("POST", path, &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.AddCookie(c.cookie)
	r.Header.Set(auth.CSRFHeader, "1")
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, r)
	var out struct{ Attachments []attachmentJSON }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out.Attachments
}

func (c *apiClient) download(path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	r.AddCookie(c.cookie)
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, r)
	return rec
}

func TestAttachments(t *testing.T) {
	h := newAPI(t)
	owner := devLogin(t, h, "pm@example.com")
	viewer := devLogin(t, h, "viewer@example.com")
	outsider := devLogin(t, h, "outsider@example.com")
	var me struct{ User struct{ ID string } }
	viewer.do("GET", "/api/v1/me", "", &me)
	owner.do("POST", "/api/v1/spaces", `{"key":"DOC","name":"Docs"}`, nil)
	owner.do("PUT", "/api/v1/spaces/DOC/members", `{"principalType":"user","principalId":"`+me.User.ID+`","role":"viewer"}`, nil)
	var pg struct{ ID string }
	owner.do("POST", "/api/v1/spaces/DOC/pages", `{"title":"Architecture"}`, &pg)
	owner.do("POST", "/api/v1/spaces/DOC/items", `{"type":"task","title":"Collect evidence"}`, nil)

	png := "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	code, list := owner.uploadFiles("/api/v1/pages/"+pg.ID+"/attachments", map[string]string{"diagram.png": png})
	if code != http.StatusCreated || len(list) != 1 || list[0].ContentType != "image/png" || list[0].Size != int64(len(png)) || list[0].PageID == nil {
		t.Fatalf("upload: %d %+v", code, list)
	}
	img := list[0]
	if code, _ := viewer.uploadFiles("/api/v1/pages/"+pg.ID+"/attachments", map[string]string{"x.txt": "x"}); code != http.StatusForbidden {
		t.Fatalf("viewer upload: %d", code)
	}

	// Viewers download; images are shown inline, HTML is forced to download.
	rec := viewer.download(img.URL)
	if rec.Code != http.StatusOK || rec.Body.String() != png || rec.Header().Get("Content-Type") != "image/png" ||
		!strings.HasPrefix(rec.Header().Get("Content-Disposition"), "inline") || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("download: %d %v", rec.Code, rec.Header())
	}
	if rec := outsider.download(img.URL); rec.Code != http.StatusNotFound {
		t.Fatalf("outsider download: %d", rec.Code)
	}
	_, list = owner.uploadFiles("/api/v1/items/DOC-1/attachments", map[string]string{"evil.png": "<html><script>alert(1)</script></html>", "notes.txt": "plain notes"})
	if len(list) != 2 {
		t.Fatalf("item upload: %+v", list)
	}
	for _, a := range list {
		rec := viewer.download(a.URL)
		disp := rec.Header().Get("Content-Disposition")
		switch a.Filename {
		case "evil.png":
			if !strings.HasPrefix(a.ContentType, "text/html") || !strings.HasPrefix(disp, "attachment") {
				t.Fatalf("html upload served as %q %q", a.ContentType, disp)
			}
		case "notes.txt":
			if !strings.HasPrefix(disp, "inline") || rec.Body.String() != "plain notes" {
				t.Fatalf("text download: %q %q", disp, rec.Body)
			}
		}
	}
	var items struct{ Attachments []attachmentJSON }
	viewer.do("GET", "/api/v1/items/DOC-1/attachments", "", &items)
	if len(items.Attachments) != 2 || items.Attachments[0].ItemID == nil {
		t.Fatalf("item list: %+v", items)
	}

	// Only editors delete.
	if code := viewer.do("DELETE", img.URL, "", nil); code != http.StatusForbidden {
		t.Fatalf("viewer delete: %d", code)
	}
	if code := owner.do("DELETE", img.URL, "", nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	var pageList struct{ Attachments []attachmentJSON }
	owner.do("GET", "/api/v1/pages/"+pg.ID+"/attachments", "", &pageList)
	if len(pageList.Attachments) != 0 {
		t.Fatalf("after delete: %+v", pageList)
	}
	if code, _ := owner.uploadFiles("/api/v1/pages/"+pg.ID+"/attachments", nil); code != http.StatusBadRequest {
		t.Fatalf("empty upload: %d", code)
	}
}
