package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/collab"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/views"
)

func (a *api) collabRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/pages/{id}/collab", a.handlePageCollab)
}

// handlePageCollab upgrades to a WebSocket that relays live edits between
// the people editing a page.
func (a *api) handlePageCollab(w http.ResponseWriter, r *http.Request) {
	p, _, ok := a.loadPage(w, r, true)
	if !ok {
		return
	}
	opts := &websocket.AcceptOptions{}
	if u, err := url.Parse(a.baseURL); err == nil && u.Host != "" {
		opts.OriginPatterns = []string{u.Host}
	}
	ws, err := websocket.Accept(w, r, opts)
	if err != nil {
		return // Accept has written the response
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go a.watchCollab(ctx, cancel, r, p)
	a.collab.Serve(ctx, ws, r.PathValue("id"), collab.Peer{UserID: p.User.ID, Name: p.User.DisplayName})
}

// collabRecheck is how often, in nanoseconds, an open co-editing
// connection checks that its user may still edit the page. It is atomic
// because tests shorten it while connections from earlier tests may still
// be starting.
var collabRecheck atomic.Int64

func init() { collabRecheck.Store(int64(30 * time.Second)) }

// watchCollab ends a co-editing connection (by cancelling it) once its
// session or token ends, the user is disabled, or they lose edit access
// to the page.
func (a *api) watchCollab(ctx context.Context, cancel context.CancelFunc, r *http.Request, p auth.Principal) {
	t := time.NewTicker(time.Duration(collabRecheck.Load()))
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if !a.mayStillCoEdit(ctx, r, p) {
			cancel()
			return
		}
	}
}

func (a *api) mayStillCoEdit(ctx context.Context, r *http.Request, p auth.Principal) bool {
	u, err := auth.StillValid(ctx, a.pool, r, p)
	if err != nil {
		return ctx.Err() == nil && !errors.Is(err, auth.ErrUnauthenticated) // keep going through a database hiccup
	}
	groups, err := identity.GroupIDs(ctx, a.pool, u.ID)
	if err != nil {
		return true
	}
	p.User, p.GroupIDs = u, groups
	acc, err := views.OpenPage(ctx, a.pool, p, r.PathValue("id"))
	if err != nil {
		return ctx.Err() == nil && !errors.Is(err, authz.ErrForbidden) && !errors.Is(err, identity.ErrNotFound)
	}
	return acc.CanEdit
}
