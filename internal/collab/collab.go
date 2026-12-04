// Package collab relays real-time editing between people who edit the same
// page. Editors keep a Yjs document; the server does not understand it. It
// keeps the room's updates in order, replays them to people who join, and
// asks an editor for a merged snapshot when the log grows. Saving still goes
// through the normal page API, so versions, approval and history work as
// before. Rooms live in one server process.
package collab

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Message types; the first byte of each binary message.
const (
	MsgUpdate    byte = 0x01 // both ways: a Yjs update
	MsgAwareness byte = 0x02 // both ways: a y-protocols awareness update
	MsgSnapshot  byte = 0x03 // client: uint32 upTo + full Yjs state
	MsgSaved     byte = 0x04 // both ways: JSON {version, by}
	MsgHello     byte = 0x05 // client: JSON {clientId}
	MsgInit      byte = 0x10 // server: JSON {seed, peers}; the log follows as updates
	MsgSynced    byte = 0x11 // server: the log has been sent
	MsgCompact   byte = 0x12 // server: uint32 upTo; reply with a snapshot
	MsgLeft      byte = 0x13 // server: JSON {clientId}
	MsgSeed      byte = 0x14 // server: the seeding editor left; you seed now
)

// Limits.
const (
	MaxMessage    = 4 << 20
	compactAfter  = 200
	maxLogBytes   = 64 << 20
	sendQueue     = 512
	writeDeadline = 10 * time.Second
)

// Peer is who is connected.
type Peer struct {
	UserID string `json:"userId"`
	Name   string `json:"name"`
}

// Hub holds the rooms.
type Hub struct {
	Log   *slog.Logger
	mu    sync.Mutex
	rooms map[string]*room
}

type room struct {
	mu         sync.Mutex
	log        [][]byte
	logBytes   int
	conns      map[*conn]bool
	compacting *conn
	seeder     *conn // fills an empty room from the saved page
}

type conn struct {
	peer      Peer
	clientID  uint64
	send      chan []byte
	awareness []byte
	closeOnce sync.Once
	done      chan struct{}
}

func (c *conn) close() { c.closeOnce.Do(func() { close(c.done) }) }

// queue sends a message, dropping a connection that can't keep up.
func (c *conn) queue(msg []byte) {
	select {
	case c.send <- msg:
	case <-c.done:
	default:
		c.close()
	}
}

func frame(t byte, payload []byte) []byte {
	return append([]byte{t}, payload...)
}

func frameJSON(t byte, v any) []byte {
	b, _ := json.Marshal(v)
	return frame(t, b)
}

func (h *Hub) join(key string, c *conn) (*room, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rooms == nil {
		h.rooms = map[string]*room{}
	}
	r := h.rooms[key]
	if r == nil {
		r = &room{conns: map[*conn]bool{}}
		h.rooms[key] = r
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	// Only one editor fills an empty room, so the page isn't doubled.
	seed := len(r.log) == 0 && r.seeder == nil
	if seed {
		r.seeder = c
	}
	peers := []Peer{}
	for o := range r.conns {
		peers = append(peers, o.peer)
	}
	r.conns[c] = true
	c.queue(frameJSON(MsgInit, map[string]any{"seed": seed, "peers": peers}))
	for _, u := range r.log {
		c.queue(frame(MsgUpdate, u))
	}
	for o := range r.conns {
		if o != c && o.awareness != nil {
			c.queue(frame(MsgAwareness, o.awareness))
		}
	}
	c.queue([]byte{MsgSynced})
	return r, seed
}

func (h *Hub) leave(key string, r *room, c *conn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.conns, c)
	if r.compacting == c {
		r.compacting = nil
	}
	if r.seeder == c {
		r.seeder = nil
		if len(r.log) == 0 {
			for o := range r.conns {
				r.seeder = o
				o.queue([]byte{MsgSeed})
				break
			}
		}
	}
	if len(r.conns) == 0 {
		// The last editor left; what was not saved is gone, as before.
		delete(h.rooms, key)
		return
	}
	if c.clientID != 0 {
		left := frameJSON(MsgLeft, map[string]any{"clientId": c.clientID})
		for o := range r.conns {
			o.queue(left)
		}
	}
}

// Rooms returns the number of open rooms (tests).
func (h *Hub) Rooms() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.rooms)
}

func (r *room) broadcast(from *conn, msg []byte) {
	for o := range r.conns {
		if o != from {
			o.queue(msg)
		}
	}
}

var errTooBig = errors.New("the page has too many unsaved changes; save and reopen it")

func (r *room) handle(c *conn, msg []byte) error {
	if len(msg) == 0 {
		return nil
	}
	t, body := msg[0], msg[1:]
	r.mu.Lock()
	defer r.mu.Unlock()
	switch t {
	case MsgUpdate:
		if r.logBytes+len(body) > maxLogBytes {
			return errTooBig
		}
		u := append([]byte(nil), body...)
		r.log = append(r.log, u)
		r.logBytes += len(u)
		r.broadcast(c, frame(MsgUpdate, u))
		if len(r.log) > compactAfter && r.compacting == nil {
			r.compacting = c
			up := make([]byte, 4)
			binary.BigEndian.PutUint32(up, uint32(len(r.log)))
			c.queue(frame(MsgCompact, up))
		}
	case MsgAwareness:
		c.awareness = append([]byte(nil), body...)
		r.broadcast(c, frame(MsgAwareness, c.awareness))
	case MsgSnapshot:
		if r.compacting != c || len(body) < 4 {
			return nil
		}
		r.compacting = nil
		upTo := int(binary.BigEndian.Uint32(body[:4]))
		if upTo > len(r.log) {
			return nil
		}
		rest := r.log[upTo:]
		snap := append([]byte(nil), body[4:]...)
		r.log = append([][]byte{snap}, rest...)
		r.logBytes = len(snap)
		for _, u := range rest {
			r.logBytes += len(u)
		}
	case MsgSaved:
		var s struct {
			Version int `json:"version"`
		}
		if json.Unmarshal(body, &s) == nil && s.Version > 0 {
			r.broadcast(c, frameJSON(MsgSaved, map[string]any{"version": s.Version, "by": c.peer.Name}))
		}
	case MsgHello:
		var h struct {
			ClientID uint64 `json:"clientId"`
		}
		if json.Unmarshal(body, &h) == nil {
			c.clientID = h.ClientID
		}
	}
	return nil
}

// Serve runs one editor's connection to a page's room until it closes.
func (h *Hub) Serve(ctx context.Context, ws *websocket.Conn, key string, peer Peer) {
	ws.SetReadLimit(MaxMessage)
	c := &conn{peer: peer, send: make(chan []byte, sendQueue), done: make(chan struct{})}
	r, _ := h.join(key, c)
	defer h.leave(key, r, c)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	go func() {
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case <-c.done:
				return
			case msg := <-c.send:
				wctx, wcancel := context.WithTimeout(ctx, writeDeadline)
				err := ws.Write(wctx, websocket.MessageBinary, msg)
				wcancel()
				if err != nil {
					c.close()
					return
				}
			}
		}
	}()
	for {
		typ, msg, err := ws.Read(ctx)
		if err != nil {
			break
		}
		if typ != websocket.MessageBinary {
			continue
		}
		if err := r.handle(c, msg); err != nil {
			_ = ws.Close(websocket.StatusMessageTooBig, err.Error())
			break
		}
	}
	c.close()
	_ = ws.CloseNow()
}
