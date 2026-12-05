package support

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestGraph(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		if r.URL.Path != "/tenant/oauth2/v2.0/token" && r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /tenant/oauth2/v2.0/token":
			_, _ = io.WriteString(w, `{"access_token":"tok"}`)
		case "GET /users/support@acme.se/mailFolders/inbox":
			_, _ = io.WriteString(w, `{"id":"inbox"}`)
		case "GET /users/support@acme.se/mailFolders/inbox/messages":
			if !strings.Contains(r.URL.Query().Get("$filter"), "receivedDateTime ge 2026-12-01T10:00:00Z") {
				t.Errorf("filter %s", r.URL.Query().Get("$filter"))
			}
			_, _ = io.WriteString(w, `{"value":[{"id":"m1","receivedDateTime":"2026-12-01T10:00:00Z"},{"id":"m2","receivedDateTime":"2026-12-01T11:00:00Z"}]}`)
		case "GET /users/support@acme.se/messages/m2/$value":
			_, _ = w.Write(crlf("From: anna@example.com\nSubject: Help\nMessage-ID: <m2@example.com>\n\nPlease help\n"))
		case "PATCH /users/support@acme.se/messages/m2":
			w.WriteHeader(http.StatusOK)
		case "POST /users/support@acme.se/messages/m2/createReply":
			_, _ = io.WriteString(w, `{"id":"d1","internetMessageId":"<d1@acme.onmicrosoft.com>"}`)
		case "POST /users/support@acme.se/messages":
			_, _ = io.WriteString(w, `{"id":"d2","internetMessageId":"<d2@acme.onmicrosoft.com>"}`)
		case "POST /users/support@acme.se/messages/d1/send", "POST /users/support@acme.se/messages/d2/send":
			w.WriteHeader(http.StatusAccepted)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"ErrorItemNotFound","message":"not found"}}`)
		}
	}))
	t.Cleanup(srv.Close)
	svc := &Service{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), HTTP: srv.Client(), LoginURL: srv.URL, GraphURL: srv.URL}
	c := &graphConn{svc: svc, m: Mailbox{Kind: KindGraph, Address: "support@acme.se", Config: Config{TenantID: "tenant", ClientID: "app"}}, secret: "s"}
	ctx := context.Background()
	if err := c.Check(ctx); err != nil {
		t.Fatal(err)
	}
	// m1 was read before at the same time; only m2 is new.
	state, _ := json.Marshal(graphState{Since: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), IDs: []string{"m1"}})
	var got []Inbound
	next, err := c.Fetch(ctx, state, func(in Inbound) error { got = append(got, in); return nil })
	if err != nil || len(got) != 1 || got[0].ExternalID != "m2" || got[0].Body != "Please help" {
		t.Fatalf("%+v %v", got, err)
	}
	var st graphState
	_ = json.Unmarshal(next, &st)
	if !st.Since.Equal(time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC)) || len(st.IDs) != 1 || st.IDs[0] != "m2" {
		t.Fatalf("state %s", next)
	}
	id, err := c.Send(ctx, Outgoing{Subject: "Re: Help [SUP-1]", Body: "Hi", To: []string{"anna@example.com"}, ReplyToExternal: "m2"})
	if err != nil || id != "d1@acme.onmicrosoft.com" {
		t.Fatalf("%s %v", id, err)
	}
	// Without a message to answer it sends a new one.
	id, err = c.Send(ctx, Outgoing{Subject: "Hello", Body: "Hi", To: []string{"bob@example.com"}})
	if err != nil || id != "d2@acme.onmicrosoft.com" {
		t.Fatalf("%s %v", id, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(calls, "\n") != strings.Join([]string{
		"POST /tenant/oauth2/v2.0/token",
		"GET /users/support@acme.se/mailFolders/inbox",
		"GET /users/support@acme.se/mailFolders/inbox/messages",
		"GET /users/support@acme.se/messages/m2/$value",
		"PATCH /users/support@acme.se/messages/m2",
		"POST /users/support@acme.se/messages/m2/createReply",
		"POST /users/support@acme.se/messages/d1/send",
		"POST /users/support@acme.se/messages",
		"POST /users/support@acme.se/messages/d2/send",
	}, "\n") {
		t.Fatalf("calls:\n%s", strings.Join(calls, "\n"))
	}
	reply := bodies[5]["message"].(map[string]any)
	if reply["subject"] != "Re: Help [SUP-1]" || reply["body"].(map[string]any)["content"] != "Hi" {
		t.Fatalf("reply body %v", reply)
	}
}
