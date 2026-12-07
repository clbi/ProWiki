package trackers_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/jobs"
	"github.com/clbi/prowiki/internal/secretbox"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/spacetypes"
	"github.com/clbi/prowiki/internal/testdb"
	"github.com/clbi/prowiki/internal/trackers"
)

var ctx = audit.WithActor(context.Background(), audit.SystemActor)

// fakeGitLab keeps issues in memory.
type fakeGitLab struct {
	mu     sync.Mutex
	issues map[int]map[string]any
	calls  []string
}

func (f *fakeGitLab) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, r.Method+" "+r.URL.EscapedPath())
		if r.Header.Get("PRIVATE-TOKEN") != "glpat" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		const base = "/api/v4/projects/acme%2Fshop"
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		path := r.URL.EscapedPath()
		switch {
		case r.Method == "GET" && path == base:
			_, _ = io.WriteString(w, `{"id":1}`)
		case r.Method == "POST" && path == base+"/issues":
			iid := len(f.issues) + 1
			body["iid"], body["state"], body["web_url"] = iid, "opened", "https://gl.example/acme/shop/-/issues/"+strconv.Itoa(iid)
			body["updated_at"] = "2026-01-01T00:00:00Z"
			f.issues[iid] = body
			_ = json.NewEncoder(w).Encode(body)
		case r.Method == "PUT" && strings.HasPrefix(path, base+"/issues/"):
			iid, _ := strconv.Atoi(strings.TrimPrefix(path, base+"/issues/"))
			is := f.issues[iid]
			for k, v := range body {
				is[k] = v
			}
			if body["state_event"] == "close" {
				is["state"] = "closed"
			} else {
				is["state"] = "opened"
			}
			_ = json.NewEncoder(w).Encode(is)
		case r.Method == "GET" && path == base+"/issues":
			var out []any
			for _, id := range r.URL.Query()["iids[]"] {
				n, _ := strconv.Atoi(id)
				if is, ok := f.issues[n]; ok {
					out = append(out, is)
				}
			}
			_ = json.NewEncoder(w).Encode(out)
		default:
			t.Errorf("unexpected %s %s", r.Method, path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

func runJobs(t *testing.T, w *jobs.Worker) {
	t.Helper()
	for {
		err := w.Work(context.Background()) // jobs run without an actor
		if errors.Is(err, jobs.ErrNoJob) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestGitLabSync(t *testing.T) {
	pool := testdb.New(t)
	u, err := identity.UpsertLogin(ctx, pool, identity.Login{EmailVerified: true, Provider: "t", Subject: "a", Email: "a@x.se"}, identity.LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sp, err := spaces.Create(ctx, pool, u.ID, spaces.New{Key: "SHOP", Name: "Shop", Type: "product"})
	if err != nil {
		t.Fatal(err)
	}
	if err := spacetypes.SeedItems(ctx, pool, sp); err != nil {
		t.Fatal(err)
	}
	fake := &fakeGitLab{issues: map[int]map[string]any{}}
	srv := httptest.NewServer(fake.handler(t))
	defer srv.Close()
	svc := &trackers.Service{Pool: pool, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Box: secretbox.New("k"),
		BaseURL: "https://wiki.example", AllowPrivate: true, HTTP: srv.Client()}
	w := jobs.NewWorker(pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	w.Handle(trackers.JobPush, svc.HandlePush())

	in := trackers.Input{Provider: "gitlab", BaseURL: srv.URL, Project: "acme/shop", Token: "nope", AutoTypes: []string{"story"}}
	if _, err := svc.Create(ctx, sp.ID, u.ID, in); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("bad token: %v", err)
	}
	noKey := *svc
	noKey.Box = secretbox.New("")
	in.Token = "glpat"
	if _, err := noKey.Create(ctx, sp.ID, u.ID, in); err == nil || !strings.Contains(err.Error(), "PROWIKI_SECRET_KEY") {
		t.Fatalf("no key: %v", err)
	}
	conn, err := svc.Create(ctx, sp.ID, u.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if conn.Name != "acme/shop" || conn.BaseURL != srv.URL {
		t.Fatalf("conn %+v", conn)
	}
	var stored []byte
	_ = pool.QueryRow(ctx, `SELECT token_enc FROM tracker_connections`).Scan(&stored)
	if strings.Contains(string(stored), "glpat") {
		t.Fatal("token stored in clear")
	}

	// A new story is sent automatically; a task is not.
	desc := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Pay with card","marks":[{"type":"bold"}]}]}]}`)
	var story, task items.Item
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if story, err = items.Create(ctx, tx, sp.ID, u.ID, items.New{Type: "story", Title: "Checkout", Description: desc, Labels: []string{"web"}}); err != nil {
			return err
		}
		task, err = items.Create(ctx, tx, sp.ID, u.ID, items.New{Type: "task", Title: "Internal"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	runJobs(t, w)
	link, err := trackers.GetLink(ctx, pool, story.ID)
	if err != nil || link == nil || link.ExternalKey != "#1" || link.State != "open" {
		t.Fatalf("link %+v %v", link, err)
	}
	if got := fake.issues[1]["description"].(string); !strings.Contains(got, "**Pay with card**") || !strings.Contains(got, "https://wiki.example/spaces/SHOP/items/SHOP-1") {
		t.Errorf("description %q", got)
	}
	if fake.issues[1]["labels"] != "web" {
		t.Errorf("labels %v", fake.issues[1]["labels"])
	}
	if l, _ := trackers.GetLink(ctx, pool, task.ID); l != nil {
		t.Fatal("task was sent")
	}

	// Send the task by hand.
	if l, err := svc.Send(ctx, task, conn.ID); err != nil || l.ExternalKey != "#2" {
		t.Fatalf("send %+v %v", l, err)
	}

	// Title change and done status are pushed.
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := items.Update(ctx, tx, story.ID, items.Patch{"title": json.RawMessage(`"Checkout v2"`)}); err != nil {
			return err
		}
		_, err := items.Move(ctx, tx, story.ID, "Done", 3)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	runJobs(t, w)
	if fake.issues[1]["title"] != "Checkout v2" || fake.issues[1]["state"] != "closed" {
		t.Errorf("issue %v", fake.issues[1])
	}

	// Reopening in GitLab moves the item back; closing the task moves it to done.
	fake.issues[1]["state"] = "opened"
	fake.issues[2]["state"] = "closed"
	before := len(fake.calls)
	svc.Poll(context.Background())
	runJobs(t, w)
	s1, _ := items.Get(ctx, pool, story.ID)
	t1, _ := items.Get(ctx, pool, task.ID)
	if s1.StatusCategory == items.CategoryDone || t1.StatusCategory != items.CategoryDone {
		t.Errorf("after poll: story %s, task %s", s1.StatusName, t1.StatusName)
	}
	for _, c := range fake.calls[before:] {
		if strings.HasPrefix(c, "PUT") {
			t.Errorf("poll caused a push: %s", c)
		}
	}
	conns, _ := trackers.List(ctx, pool, sp.ID)
	if len(conns) != 1 || conns[0].LastPolledAt == nil || conns[0].LastError != "" || conns[0].Linked != 2 {
		t.Errorf("conn %+v", conns)
	}

	// Unlinked items are no longer pushed.
	if err := trackers.Unlink(ctx, pool, t1); err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := items.Update(ctx, tx, task.ID, items.Patch{"title": json.RawMessage(`"Renamed"`)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	runJobs(t, w)
	if fake.issues[2]["title"] == "Renamed" {
		t.Error("unlinked item was pushed")
	}
}
