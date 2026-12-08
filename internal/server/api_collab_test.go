package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/clbi/prowiki/internal/collab"
)

func TestPageCollab(t *testing.T) {
	h := newAPI(t)
	owner := devLogin(t, h, "owner@example.com")
	viewer := devLogin(t, h, "viewer@example.com")
	owner.do("POST", "/api/v1/spaces", `{"key":"RT","name":"Realtime"}`, nil)
	var vm struct{ User struct{ ID string } }
	viewer.do("GET", "/api/v1/me", "", &vm)
	owner.do("PUT", "/api/v1/spaces/RT/members", `{"principalType":"user","principalId":"`+vm.User.ID+`","role":"viewer"}`, nil)
	var page struct{ ID string }
	if code := owner.do("POST", "/api/v1/spaces/RT/pages", `{"title":"Live"}`, &page); code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}

	srv := httptest.NewServer(h)
	defer srv.Close()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/pages/" + page.ID + "/collab"
	dial := func(c *apiClient, origin string) (*websocket.Conn, *http.Response, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		hdr := http.Header{"Cookie": {c.cookie.String()}}
		if origin != "" {
			hdr.Set("Origin", origin)
		}
		return websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: hdr})
	}

	if _, resp, err := dial(viewer, ""); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer: %v %v", err, resp)
	}
	if _, resp, err := dial(owner, "https://evil.example"); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin: %v %v", err, resp)
	}
	ws, _, err := dial(owner, "http://prowiki.test")
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, msg, err := ws.Read(ctx)
	if err != nil || msg[0] != collab.MsgInit || !strings.Contains(string(msg[1:]), `"seed":true`) {
		t.Fatalf("init: %v %q", err, msg)
	}
}

// TestPageCollabEndsOnSignOut: an open co-editing connection closes once
// its session ends, as it does when the user signs out or is disabled.
func TestPageCollabEndsOnSignOut(t *testing.T) {
	defer func(d time.Duration) { collabRecheck = d }(collabRecheck)
	collabRecheck = 50 * time.Millisecond
	h := newAPI(t)
	owner := devLogin(t, h, "owner@example.com")
	owner.do("POST", "/api/v1/spaces", `{"key":"RT","name":"Realtime"}`, nil)
	var page struct{ ID string }
	if code := owner.do("POST", "/api/v1/spaces/RT/pages", `{"title":"Live"}`, &page); code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/pages/"+page.ID+"/collab",
		&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {owner.cookie.String()}, "Origin": {"http://prowiki.test"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	if _, _, err := ws.Read(ctx); err != nil {
		t.Fatalf("init: %v", err)
	}
	if code := owner.do("POST", "/auth/logout", "", nil); code >= 400 {
		t.Fatalf("logout: %d", code)
	}
	for {
		if _, _, err := ws.Read(ctx); err != nil {
			if ctx.Err() != nil {
				t.Fatal("the connection outlived the session")
			}
			return
		}
	}
}
