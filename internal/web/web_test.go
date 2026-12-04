package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestHandler(t *testing.T) {
	files := fstest.MapFS{
		"index.html":    {Data: []byte("<html>app</html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	h := handler(files)

	cases := []struct {
		path      string
		status    int
		body      string
		immutable bool
	}{
		{"/", 200, "<html>app</html>", false},
		{"/spaces/PAY/pages/1", 200, "<html>app</html>", false},
		{"/assets/app.js", 200, "console.log(1)", true},
		{"/assets/missing.js", 404, "", false},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.path, nil))
		if rec.Code != c.status {
			t.Errorf("%s: status %d, want %d", c.path, rec.Code, c.status)
		}
		if c.body != "" && rec.Body.String() != c.body {
			t.Errorf("%s: body %q", c.path, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control") == "public, max-age=31536000, immutable"; got != c.immutable {
			t.Errorf("%s: immutable cache = %v", c.path, got)
		}
	}
}

func TestHandlerWithoutBuild(t *testing.T) {
	rec := httptest.NewRecorder()
	handler(fstest.MapFS{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d", rec.Code)
	}
}
