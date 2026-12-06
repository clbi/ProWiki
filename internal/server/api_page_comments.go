package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/pages"
)

// Page comments (P-05). Anyone who can read a page can comment on it, so
// reviewers with the viewer role can take part. Authors edit their own
// comments; authors and space admins delete them; the thread's author and
// page editors resolve threads.
func (a *api) pageCommentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/pages/{id}/comments", a.handleListPageComments)
	mux.HandleFunc("POST /api/v1/pages/{id}/comments", a.handleAddPageComment)
	mux.HandleFunc("PUT /api/v1/pages/{id}/comments/{comment}", a.handleUpdatePageComment)
	mux.HandleFunc("DELETE /api/v1/pages/{id}/comments/{comment}", a.handleDeletePageComment)
	mux.HandleFunc("POST /api/v1/pages/{id}/comments/{comment}/resolve", a.handleResolvePageComment)
	mux.HandleFunc("PUT /api/v1/pages/{id}/watch", a.handleWatchPage)
	mux.HandleFunc("DELETE /api/v1/pages/{id}/watch", a.handleWatchPage)
}

func (a *api) loadPageForComments(w http.ResponseWriter, r *http.Request) (auth.Principal, authz.PageAccess, pages.Page, bool) {
	p, acc, ok := a.loadPage(w, r, false)
	if !ok {
		return p, acc, pages.Page{}, false
	}
	if acc.Archived && r.Method != http.MethodGet && !strings.HasSuffix(r.URL.Path, "/watch") {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "this space is archived and read-only")
		return p, acc, pages.Page{}, false
	}
	pg, err := pages.Get(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return p, acc, pg, false
	}
	return p, acc, pg, true
}

func (a *api) handleListPageComments(w http.ResponseWriter, r *http.Request) {
	_, _, pg, ok := a.loadPageForComments(w, r)
	if !ok {
		return
	}
	list, err := pages.Comments(r.Context(), a.pool, pg.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"comments": nonNil(list)})
}

func (a *api) handleAddPageComment(w http.ResponseWriter, r *http.Request) {
	p, _, pg, ok := a.loadPageForComments(w, r)
	if !ok {
		return
	}
	var body pages.NewComment
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var c pages.Comment
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		c, err = pages.AddComment(r.Context(), tx, pg, p.User.ID, body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, c)
}

func (a *api) pageCommentAuthor(w http.ResponseWriter, r *http.Request, pg pages.Page) (string, bool) {
	author, err := pages.CommentAuthorID(r.Context(), a.pool, pg.ID, r.PathValue("comment"))
	if err != nil {
		a.fail(w, r, err)
		return "", false
	}
	return author, true
}

func (a *api) handleUpdatePageComment(w http.ResponseWriter, r *http.Request) {
	p, _, pg, ok := a.loadPageForComments(w, r)
	if !ok {
		return
	}
	var body struct {
		Body json.RawMessage `json:"body"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	author, ok := a.pageCommentAuthor(w, r, pg)
	if !ok {
		return
	}
	if author != p.User.ID {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "only the author can edit this comment")
		return
	}
	var c pages.Comment
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		c, err = pages.UpdateComment(r.Context(), tx, pg, r.PathValue("comment"), body.Body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (a *api) handleDeletePageComment(w http.ResponseWriter, r *http.Request) {
	p, acc, pg, ok := a.loadPageForComments(w, r)
	if !ok {
		return
	}
	author, ok := a.pageCommentAuthor(w, r, pg)
	if !ok {
		return
	}
	if author != p.User.ID && !acc.SpaceRole.Allows(authz.AdminSpace) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "only the author or a space admin can delete this comment")
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return pages.DeleteComment(r.Context(), tx, pg, r.PathValue("comment"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleResolvePageComment(w http.ResponseWriter, r *http.Request) {
	p, acc, pg, ok := a.loadPageForComments(w, r)
	if !ok {
		return
	}
	var body struct {
		Resolved *bool `json:"resolved"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	author, ok := a.pageCommentAuthor(w, r, pg)
	if !ok {
		return
	}
	if author != p.User.ID && !acc.CanEdit {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "only the thread's author or page editors can resolve it")
		return
	}
	resolved := body.Resolved == nil || *body.Resolved
	var c pages.Comment
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		c, err = pages.ResolveComment(r.Context(), tx, pg, r.PathValue("comment"), p.User.ID, resolved)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (a *api) handleWatchPage(w http.ResponseWriter, r *http.Request) {
	p, _, pg, ok := a.loadPageForComments(w, r)
	if !ok {
		return
	}
	var watching bool
	var count int
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		if r.Method == http.MethodPut {
			err = pages.Watch(r.Context(), tx, pg, p.User.ID)
		} else {
			err = pages.Unwatch(r.Context(), tx, pg, p.User.ID)
		}
		if err != nil {
			return err
		}
		watching, count, err = pages.Watching(r.Context(), tx, pg, p.User.ID)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"watching": watching, "watchers": count})
}
