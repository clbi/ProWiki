package server

import (
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/notify"
)

// Notifications (spec 9, backlog P-15): inbox, read state, email settings
// and watching items.
func (a *api) notificationRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/notifications", a.handleListNotifications)
	mux.HandleFunc("POST /api/v1/notifications/read", a.handleReadNotifications)
	mux.HandleFunc("GET /api/v1/me/notification-settings", a.handleGetNotificationSettings)
	mux.HandleFunc("PUT /api/v1/me/notification-settings", a.handleSetNotificationSettings)
	mux.HandleFunc("PUT /api/v1/items/{item}/watch", a.handleWatchItem)
	mux.HandleFunc("DELETE /api/v1/items/{item}/watch", a.handleWatchItem)
}

func (a *api) handleListNotifications(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	limit := 30
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid", "limit must be a positive number")
			return
		}
		limit = min(n, 200)
	}
	list, unread, err := notify.List(r.Context(), a.pool, p.User.ID, r.URL.Query().Get("unread") == "true", limit)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for i := range list {
		list[i].Body = notify.Describe(list[i])
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"notifications": nonNil(list), "unread": unread})
}

// handleReadNotifications marks notifications read: {"ids": [...]} or {"all": true}.
func (a *api) handleReadNotifications(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		IDs []string `json:"ids"`
		All bool     `json:"all"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	ids := body.IDs
	if body.All {
		ids = nil
	} else if ids == nil {
		ids = []string{}
	}
	if err := notify.MarkRead(r.Context(), a.pool, p.User.ID, ids); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type notificationSettings struct {
	Email string `json:"email"`
	// EmailEnabled is false when the server has no SMTP settings.
	EmailEnabled bool `json:"emailEnabled"`
}

func (a *api) handleGetNotificationSettings(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	mode, err := notify.EmailMode(r.Context(), a.pool, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, notificationSettings{Email: mode, EmailEnabled: a.emailEnabled()})
}

func (a *api) handleSetNotificationSettings(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body notificationSettings
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	if err := notify.SetEmailMode(r.Context(), a.pool, p.User.ID, body.Email); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, notificationSettings{Email: body.Email, EmailEnabled: a.emailEnabled()})
}

// handleWatchItem starts (PUT) or stops (DELETE) watching an item.
func (a *api) handleWatchItem(w http.ResponseWriter, r *http.Request) {
	p, it, _, ok := a.loadItem(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if r.Method == http.MethodDelete {
			return items.Unwatch(r.Context(), tx, it, p.User.ID)
		}
		return items.Watch(r.Context(), tx, it, p.User.ID)
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	watching, n, err := items.Watching(r.Context(), a.pool, it, p.User.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"watching": watching, "watchers": n})
}
