package server

import (
	"errors"
	"io"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/gitlab"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/outbound"
	"github.com/clbi/prowiki/internal/webhooks"
)

func (a *api) webhookRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/spaces/{key}/integrations/webhooks", a.handleListInbound)
	mux.HandleFunc("POST /api/v1/spaces/{key}/integrations/webhooks", a.handleCreateInbound)
	mux.HandleFunc("PUT /api/v1/spaces/{key}/integrations/webhooks/{id}", a.handleUpdateInbound)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/integrations/webhooks/{id}", a.handleDeleteInbound)
	mux.HandleFunc("GET /api/v1/spaces/{key}/integrations/webhooks/{id}/deliveries", a.handleListInboundDeliveries)
	mux.HandleFunc("GET /api/v1/spaces/{key}/integrations/webhooks/{id}/deliveries/{delivery}", a.handleGetInboundDelivery)
	mux.HandleFunc("POST /api/v1/spaces/{key}/integrations/webhooks/{id}/deliveries/{delivery}/replay", a.handleReplayInbound)
	mux.HandleFunc("POST /hooks/in/{id}", a.handleInboundHook)

	mux.HandleFunc("GET /api/v1/spaces/{key}/webhooks", a.handleListSubscriptions)
	mux.HandleFunc("POST /api/v1/spaces/{key}/webhooks", a.handleCreateSubscription)
	mux.HandleFunc("PUT /api/v1/spaces/{key}/webhooks/{id}", a.handleUpdateSubscription)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/webhooks/{id}", a.handleDeleteSubscription)
	mux.HandleFunc("GET /api/v1/spaces/{key}/webhooks/{id}/sends", a.handleListSends)
	mux.HandleFunc("POST /api/v1/spaces/{key}/webhooks/{id}/ping", a.handlePingSubscription)
	mux.HandleFunc("POST /api/v1/spaces/{key}/webhooks/{id}/sends/{send}/retry", a.handleRetrySend)
}

// ---- inbound (space admins) ----

type inboundView struct {
	webhooks.Endpoint
	WebhookURL string `json:"webhookUrl"`
	Secret     string `json:"secret,omitempty"`
}

func (a *api) inboundView(e webhooks.Endpoint, secret string) inboundView {
	return inboundView{Endpoint: e, WebhookURL: a.baseURL + "/hooks/in/" + e.ID, Secret: secret}
}

func (a *api) handleListInbound(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	list, err := webhooks.List(r.Context(), a.pool, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]inboundView, len(list))
	for i, e := range list {
		out[i] = a.inboundView(e, "")
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"webhooks": out})
}

func (a *api) handleCreateInbound(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	var body webhooks.Input
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var e webhooks.Endpoint
	var secret string
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		e, secret, err = webhooks.CreateEndpoint(r.Context(), tx, s.ID, p.User.ID, body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, a.inboundView(e, secret))
}

func (a *api) loadInbound(w http.ResponseWriter, r *http.Request) (webhooks.Endpoint, bool) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return webhooks.Endpoint{}, false
	}
	e, err := webhooks.Get(r.Context(), a.pool, r.PathValue("id"))
	if err == nil && e.SpaceID != s.ID {
		err = authz.ErrForbidden
	}
	if err != nil {
		a.fail(w, r, err)
		return e, false
	}
	return e, true
}

func (a *api) handleUpdateInbound(w http.ResponseWriter, r *http.Request) {
	e, ok := a.loadInbound(w, r)
	if !ok {
		return
	}
	var body webhooks.Input
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var out webhooks.Endpoint
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		out, err = webhooks.UpdateEndpoint(r.Context(), tx, e, body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a.inboundView(out, ""))
}

func (a *api) handleDeleteInbound(w http.ResponseWriter, r *http.Request) {
	e, ok := a.loadInbound(w, r)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error { return webhooks.DeleteEndpoint(r.Context(), tx, e) }); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleListInboundDeliveries(w http.ResponseWriter, r *http.Request) {
	e, ok := a.loadInbound(w, r)
	if !ok {
		return
	}
	list, err := gitlab.Deliveries(r.Context(), a.pool, e.ID, 100)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deliveries": nonNil(list)})
}

func (a *api) handleGetInboundDelivery(w http.ResponseWriter, r *http.Request) {
	e, ok := a.loadInbound(w, r)
	if !ok {
		return
	}
	d, err := gitlab.GetDelivery(r.Context(), a.pool, e.ID, r.PathValue("delivery"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

func (a *api) handleReplayInbound(w http.ResponseWriter, r *http.Request) {
	e, ok := a.loadInbound(w, r)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return webhooks.Replay(r.Context(), tx, e.ID, r.PathValue("delivery"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// inboundToken reads the secret from X-ProWiki-Token, or from the token
// query parameter for senders that cannot set headers. (Authorization is
// taken by API tokens.)
func inboundToken(r *http.Request) string {
	if t := r.Header.Get("X-ProWiki-Token"); t != "" {
		return t
	}
	return r.URL.Query().Get("token")
}

// handleInboundHook receives a generic webhook call: it checks the secret,
// stores the delivery and returns; a background job processes it.
func (a *api) handleInboundHook(w http.ResponseWriter, r *http.Request) {
	ctx := audit.WithActor(r.Context(), audit.Actor{Type: audit.ActorWebhook, Source: audit.SourceWebhook})
	e, err := webhooks.Verify(ctx, a.pool, r.PathValue("id"), inboundToken(r))
	if errors.Is(err, webhooks.ErrBadToken) {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "invalid webhook token")
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBody))
	if err != nil {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "too_large", "payload too large")
		return
	}
	deliveryID := r.Header.Get("X-ProWiki-Delivery")
	if deliveryID == "" {
		deliveryID = r.Header.Get("Idempotency-Key")
	}
	var id string
	var dup bool
	if err := db.WithTx(ctx, a.pool, func(tx pgx.Tx) (err error) {
		id, dup, err = webhooks.Receive(ctx, tx, e, deliveryID, body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"deliveryId": id, "duplicate": dup})
}

// ---- outbound (space admins) ----

func (a *api) handleListSubscriptions(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	list, err := outbound.List(r.Context(), a.pool, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"webhooks": nonNil(list), "events": outbound.Events})
}

func (a *api) handleCreateSubscription(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	var body outbound.Input
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var out outbound.Subscription
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		out, err = outbound.Create(r.Context(), tx, s.ID, p.User.ID, body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (a *api) loadSubscription(w http.ResponseWriter, r *http.Request) (outbound.Subscription, bool) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return outbound.Subscription{}, false
	}
	sub, err := outbound.Get(r.Context(), a.pool, s.ID, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return sub, false
	}
	return sub, true
}

func (a *api) handleUpdateSubscription(w http.ResponseWriter, r *http.Request) {
	sub, ok := a.loadSubscription(w, r)
	if !ok {
		return
	}
	var body outbound.Input
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var out outbound.Subscription
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		out, err = outbound.Update(r.Context(), tx, sub.SpaceID, sub.ID, body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (a *api) handleDeleteSubscription(w http.ResponseWriter, r *http.Request) {
	sub, ok := a.loadSubscription(w, r)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return outbound.Delete(r.Context(), tx, sub.SpaceID, sub.ID)
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleListSends(w http.ResponseWriter, r *http.Request) {
	sub, ok := a.loadSubscription(w, r)
	if !ok {
		return
	}
	list, err := outbound.Sends(r.Context(), a.pool, sub.ID, 50)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"sends": nonNil(list)})
}

func (a *api) handlePingSubscription(w http.ResponseWriter, r *http.Request) {
	sub, ok := a.loadSubscription(w, r)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error { return outbound.Ping(r.Context(), tx, sub) }); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (a *api) handleRetrySend(w http.ResponseWriter, r *http.Request) {
	sub, ok := a.loadSubscription(w, r)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return outbound.Retry(r.Context(), tx, sub.ID, r.PathValue("send"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}
