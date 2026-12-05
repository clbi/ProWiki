package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakeDB struct{ err error }

func (f fakeDB) Ping(context.Context) error { return f.err }

func newTestServer(dbErr error) http.Handler {
	return New(Deps{
		Log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		DB:      fakeDB{dbErr},
		Version: "test",
		Build:   Build{Commit: "abc123", BuiltAt: "2026-12-05T10:00:00Z", StartedAt: time.Date(2026, 12, 5, 10, 30, 0, 0, time.UTC)},
		Frontend: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "frontend")
		}),
	})
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestRoutes(t *testing.T) {
	h := newTestServer(nil)
	cases := []struct {
		path   string
		status int
		body   string
	}{
		{"/healthz", 200, `"ok"`},
		{"/readyz", 200, `"ok"`},
		{"/api/v1/meta", 200, `"version":"test"`},
		{"/api/v1/meta", 200, `"commit":"abc123"`},
		{"/api/v1/meta", 200, `"startedAt":"2026-12-05T10:30:00Z"`},
		{"/api/v1/nope", 404, `"not_found"`},
		{"/spaces/PAY", 200, "frontend"},
	}
	for _, c := range cases {
		rec := get(h, c.path)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.body) {
			t.Errorf("%s: %d %q", c.path, rec.Code, rec.Body.String())
		}
	}
}

func TestReadyzFailsWhenDBDown(t *testing.T) {
	rec := get(newTestServer(errors.New("down")), "/readyz")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestHeaders(t *testing.T) {
	rec := get(newTestServer(nil), "/healthz")
	if rec.Header().Get("X-Request-Id") == "" {
		t.Error("missing request id")
	}
	if rec.Header().Get("Content-Security-Policy") == "" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("missing security headers")
	}
}

func TestRecoverPanics(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := recoverPanics(log)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	rec := get(h, "/")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got %d", rec.Code)
	}
}
