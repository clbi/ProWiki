package server

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/clbi/prowiki/internal/jobs"
	"github.com/clbi/prowiki/internal/notify"
)

type fakeMailer struct {
	mu   sync.Mutex
	sent []string
}

func (f *fakeMailer) Send(_ context.Context, to, subject, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, to+"|"+subject+"|"+body)
	return nil
}

type inbox struct {
	Notifications []struct {
		ID, Kind, Title, Body, Link string
		ReadAt                      *string
	}
	Unread int
}

func TestNotificationsAPI(t *testing.T) {
	h, pool := newAPIWithPool(t)
	pm := devLogin(t, h, "pm@example.com")
	dev := devLogin(t, h, "dev@example.com")
	outsider := devLogin(t, h, "outsider@example.com")
	pm.do("POST", "/api/v1/spaces", `{"key":"SHOP","name":"Shop","type":"product"}`, nil)
	var dm, om struct{ User struct{ ID string } }
	dev.do("GET", "/api/v1/me", "", &dm)
	outsider.do("GET", "/api/v1/me", "", &om)
	pm.do("PUT", "/api/v1/spaces/SHOP/members", `{"principalType":"user","principalId":"`+dm.User.ID+`","role":"editor"}`, nil)

	// The reporter watches; assigning the developer tells them and makes them watch.
	pm.do("POST", "/api/v1/spaces/SHOP/items", `{"type":"story","title":"Pay with Swish"}`, nil)
	pm.do("PATCH", "/api/v1/items/SHOP-1", `{"assigneeId":"`+dm.User.ID+`"}`, nil)
	var in inbox
	if dev.do("GET", "/api/v1/notifications", "", &in); in.Unread != 1 || in.Notifications[0].Kind != "assigned" ||
		in.Notifications[0].Title != "SHOP-1 Pay with Swish" || in.Notifications[0].Link != "/spaces/SHOP/items/SHOP-1" ||
		!strings.HasSuffix(in.Notifications[0].Body, "assigned it to you") {
		t.Fatalf("dev inbox: %+v", in)
	}
	// The developer moves it: the PM (watcher) is told, the developer is not.
	dev.do("POST", "/api/v1/items/SHOP-1/transition", `{"status":"In progress"}`, nil)
	if pm.do("GET", "/api/v1/notifications", "", &in); in.Unread != 1 || !strings.Contains(in.Notifications[0].Body, "moved it from Backlog to In progress") {
		t.Fatalf("pm inbox: %+v", in)
	}
	// A comment mentioning an outsider: watchers are told; the outsider is
	// not a member, so gets nothing.
	comment := `{"body":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Done soon, "},` +
		`{"type":"mention","attrs":{"id":"` + om.User.ID + `","label":"outsider"}}]}]}}`
	dev.do("POST", "/api/v1/items/SHOP-1/comments", comment, nil)
	if pm.do("GET", "/api/v1/notifications", "", &in); in.Unread != 2 || in.Notifications[0].Kind != "comment" ||
		!strings.Contains(in.Notifications[0].Body, "commented: Done soon, @outsider") {
		t.Fatalf("pm after comment: %+v", in)
	}
	if outsider.do("GET", "/api/v1/notifications", "", &in); in.Unread != 0 {
		t.Fatalf("outsider inbox: %+v", in)
	}
	// A member mentioned gets a mention instead of a comment notification.
	var pmMe struct{ User struct{ ID string } }
	pm.do("GET", "/api/v1/me", "", &pmMe)
	dev.do("POST", "/api/v1/items/SHOP-1/comments", strings.Replace(comment, om.User.ID, pmMe.User.ID, 1), nil)
	if pm.do("GET", "/api/v1/notifications", "", &in); in.Unread != 3 || in.Notifications[0].Kind != "mention" {
		t.Fatalf("pm mention: %+v", in)
	}

	// Watch state on the item, unwatch stops notifications.
	var view struct {
		Watching bool
		Watchers int
	}
	if pm.do("GET", "/api/v1/items/SHOP-1", "", &view); !view.Watching || view.Watchers != 2 {
		t.Fatalf("watch state: %+v", view)
	}
	pm.do("DELETE", "/api/v1/items/SHOP-1/watch", "", &view)
	if view.Watching || view.Watchers != 1 {
		t.Fatalf("unwatch: %+v", view)
	}
	dev.do("POST", "/api/v1/items/SHOP-1/transition", `{"status":"Done"}`, nil)
	if pm.do("GET", "/api/v1/notifications", "", &in); in.Unread != 3 {
		t.Fatalf("pm after unwatch: %+v", in)
	}
	if code := outsider.do("PUT", "/api/v1/items/SHOP-1/watch", "", nil); code != 404 {
		t.Fatalf("outsider watch: %d", code)
	}

	// Mark one read, then all.
	pm.do("POST", "/api/v1/notifications/read", `{"ids":["`+in.Notifications[0].ID+`"]}`, nil)
	if pm.do("GET", "/api/v1/notifications?unread=true", "", &in); in.Unread != 2 || len(in.Notifications) != 2 {
		t.Fatalf("after read one: %+v", in)
	}
	pm.do("POST", "/api/v1/notifications/read", `{"all":true}`, nil)
	if pm.do("GET", "/api/v1/notifications", "", &in); in.Unread != 0 {
		t.Fatalf("after read all: %+v", in)
	}

	// Email: instant mails unread notifications once; settings change the mode.
	m := &fakeMailer{}
	send := notify.HandleEmail(pool, m, "https://prowiki.example.com")
	var ids []string
	rows, _ := pool.Query(context.Background(), `SELECT payload FROM jobs WHERE kind = 'notify.email' ORDER BY id`)
	for rows.Next() {
		var p json.RawMessage
		_ = rows.Scan(&p)
		ids = append(ids, string(p))
	}
	rows.Close()
	for _, p := range ids {
		if err := send(context.Background(), jobs.Job{Payload: json.RawMessage(p)}); err != nil {
			t.Fatal(err)
		}
	}
	// The developer's "assigned" is unread and goes out; the PM read everything.
	if len(m.sent) != 1 || !strings.HasPrefix(m.sent[0], "dev@example.com|[ProWiki] SHOP-1 Pay with Swish|") ||
		!strings.Contains(m.sent[0], "https://prowiki.example.com/spaces/SHOP/items/SHOP-1") {
		t.Fatalf("emails: %q", m.sent)
	}
	var settings struct {
		Email        string
		EmailEnabled bool
	}
	if code := dev.do("PUT", "/api/v1/me/notification-settings", `{"email":"daily"}`, &settings); code != 200 || settings.Email != "daily" {
		t.Fatalf("settings: %d %+v", code, settings)
	}
	if code := dev.do("PUT", "/api/v1/me/notification-settings", `{"email":"hourly"}`, nil); code != 400 {
		t.Fatalf("bad setting: %d", code)
	}
	pm.do("POST", "/api/v1/items/SHOP-1/comments", `{"body":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Thanks!"}]}]}}`, nil)
	m.sent = nil
	if err := notify.SendDigests(context.Background(), pool, m, "https://prowiki.example.com"); err != nil {
		t.Fatal(err)
	}
	if len(m.sent) != 1 || !strings.Contains(m.sent[0], "unread notifications") || !strings.Contains(m.sent[0], "commented: Thanks!") {
		t.Fatalf("digest: %q", m.sent)
	}
	m.sent = nil
	_ = notify.SendDigests(context.Background(), pool, m, "https://prowiki.example.com")
	if len(m.sent) != 0 {
		t.Fatalf("digest sent twice: %q", m.sent)
	}
}
