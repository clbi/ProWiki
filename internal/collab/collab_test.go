package collab

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func newServer(t *testing.T) (*Hub, string) {
	t.Helper()
	h := &Hub{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		h.Serve(r.Context(), ws, r.URL.Query().Get("page"), Peer{UserID: r.URL.Query().Get("u"), Name: r.URL.Query().Get("u")})
	}))
	t.Cleanup(srv.Close)
	return h, "ws" + strings.TrimPrefix(srv.URL, "http")
}

type client struct {
	t  *testing.T
	ws *websocket.Conn
}

func dial(t *testing.T, url, page, user string) *client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, url+"/?page="+page+"&u="+user, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	return &client{t: t, ws: ws}
}

func (c *client) send(typ byte, body []byte) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.ws.Write(ctx, websocket.MessageBinary, append([]byte{typ}, body...)); err != nil {
		c.t.Fatal(err)
	}
}

func (c *client) read() (byte, []byte) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, msg, err := c.ws.Read(ctx)
	if err != nil {
		c.t.Fatal(err)
	}
	return msg[0], msg[1:]
}

func (c *client) expect(typ byte) []byte {
	c.t.Helper()
	got, body := c.read()
	if got != typ {
		c.t.Fatalf("got message 0x%02x %q, want 0x%02x", got, body, typ)
	}
	return body
}

// flush waits until the server has handled everything c sent so far. A
// write returns before the server reads it, so a client that joins right
// after might otherwise miss it. Messages from one connection are handled
// in order, so once watcher, another editor in the room, gets c's Saved
// message, all of c's earlier messages have been handled. Messages watcher
// gets before it are skipped.
func (c *client) flush(watcher *client) {
	c.t.Helper()
	c.send(MsgSaved, []byte(`{"version":1}`))
	for {
		if t, _ := watcher.read(); t == MsgSaved {
			return
		}
	}
}

func (c *client) init() (seed bool, peers []Peer) {
	c.t.Helper()
	var v struct {
		Seed  bool   `json:"seed"`
		Peers []Peer `json:"peers"`
	}
	if err := json.Unmarshal(c.expect(MsgInit), &v); err != nil {
		c.t.Fatal(err)
	}
	return v.Seed, v.Peers
}

func TestRelayReplayAndSeed(t *testing.T) {
	h, url := newServer(t)
	a := dial(t, url, "p1", "ann")
	if seed, peers := a.init(); !seed || len(peers) != 0 {
		t.Fatalf("first editor: seed=%v peers=%v", seed, peers)
	}
	a.expect(MsgSynced)

	// A second editor joins before anything is written: it must not seed too.
	b := dial(t, url, "p1", "bob")
	if seed, peers := b.init(); seed || len(peers) != 1 || peers[0].Name != "ann" {
		t.Fatalf("second editor: seed=%v peers=%v", seed, peers)
	}
	b.expect(MsgSynced)

	a.send(MsgUpdate, []byte("u1"))
	if got := b.expect(MsgUpdate); string(got) != "u1" {
		t.Fatalf("relayed %q", got)
	}
	b.send(MsgAwareness, []byte("bob-cursor"))
	if got := a.expect(MsgAwareness); string(got) != "bob-cursor" {
		t.Fatalf("awareness %q", got)
	}
	a.send(MsgSaved, []byte(`{"version":3}`))
	var saved struct {
		Version int    `json:"version"`
		By      string `json:"by"`
	}
	_ = json.Unmarshal(b.expect(MsgSaved), &saved)
	if saved.Version != 3 || saved.By != "ann" {
		t.Fatalf("saved %+v", saved)
	}

	// A late joiner gets the log and the others' awareness.
	c := dial(t, url, "p1", "cy")
	if seed, _ := c.init(); seed {
		t.Fatal("late joiner should not seed")
	}
	if got := c.expect(MsgUpdate); string(got) != "u1" {
		t.Fatalf("replayed %q", got)
	}
	if got := c.expect(MsgAwareness); string(got) != "bob-cursor" {
		t.Fatalf("replayed awareness %q", got)
	}
	c.expect(MsgSynced)

	// Other pages are separate rooms.
	d := dial(t, url, "p2", "dan")
	if seed, _ := d.init(); !seed {
		t.Fatal("other page should seed")
	}
	d.expect(MsgSynced)
	if h.Rooms() != 2 {
		t.Fatalf("rooms = %d", h.Rooms())
	}
}

func TestSeederLeavesBeforeSeeding(t *testing.T) {
	_, url := newServer(t)
	a := dial(t, url, "p", "ann")
	a.init()
	a.expect(MsgSynced)
	b := dial(t, url, "p", "bob")
	b.init()
	b.expect(MsgSynced)
	_ = a.ws.Close(websocket.StatusNormalClosure, "")
	b.expect(MsgSeed)
}

func TestLeftAndRoomClosed(t *testing.T) {
	h, url := newServer(t)
	a := dial(t, url, "p", "ann")
	a.init()
	a.expect(MsgSynced)
	w := dial(t, url, "p", "wes")
	w.init()
	w.expect(MsgSynced)
	a.send(MsgHello, []byte(`{"clientId":42}`))
	a.send(MsgUpdate, []byte("x"))
	a.flush(w)
	_ = w.ws.Close(websocket.StatusNormalClosure, "")
	b := dial(t, url, "p", "bob")
	b.init()
	b.expect(MsgUpdate)
	b.expect(MsgSynced)
	_ = a.ws.Close(websocket.StatusNormalClosure, "")
	if got := b.expect(MsgLeft); !strings.Contains(string(got), "42") {
		t.Fatalf("left %q", got)
	}
	_ = b.ws.Close(websocket.StatusNormalClosure, "")
	deadline := time.Now().Add(2 * time.Second)
	for h.Rooms() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("room not closed after everyone left")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestCompact(t *testing.T) {
	_, url := newServer(t)
	a := dial(t, url, "p", "ann")
	a.init()
	a.expect(MsgSynced)
	w := dial(t, url, "p", "wes")
	w.init()
	w.expect(MsgSynced)
	for i := 0; i <= compactAfter; i++ {
		a.send(MsgUpdate, []byte{byte(i)})
	}
	body := a.expect(MsgCompact)
	upTo := binary.BigEndian.Uint32(body)
	if upTo != compactAfter+1 {
		t.Fatalf("upTo = %d", upTo)
	}
	a.send(MsgUpdate, []byte("after"))
	a.send(MsgSnapshot, append(body, []byte("snap")...))
	a.flush(w)
	b := dial(t, url, "p", "bob")
	b.init()
	if got := b.expect(MsgUpdate); string(got) != "snap" {
		t.Fatalf("first = %q", got)
	}
	if got := b.expect(MsgUpdate); string(got) != "after" {
		t.Fatalf("second = %q", got)
	}
	b.expect(MsgSynced)
}
