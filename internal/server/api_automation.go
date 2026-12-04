package server

import (
	"errors"
	"io"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/automation"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/gitlab"
	"github.com/clbi/prowiki/internal/httpx"

	"github.com/clbi/prowiki/internal/authz"
)

func (a *api) automationRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/spaces/{key}/automation/rules", a.handleListRules)
	mux.HandleFunc("POST /api/v1/spaces/{key}/automation/rules", a.handleCreateRule)
	mux.HandleFunc("PUT /api/v1/spaces/{key}/automation/rules/{id}", a.handleUpdateRule)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/automation/rules/{id}", a.handleDeleteRule)
	mux.HandleFunc("GET /api/v1/spaces/{key}/automation/runs", a.handleListRuns)
	mux.HandleFunc("GET /api/v1/spaces/{key}/integrations/gitlab", a.handleListGitLab)
	mux.HandleFunc("POST /api/v1/spaces/{key}/integrations/gitlab", a.handleCreateGitLab)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/integrations/gitlab/{id}", a.handleDeleteGitLab)
	mux.HandleFunc("GET /api/v1/spaces/{key}/integrations/gitlab/{id}/deliveries", a.handleListDeliveries)
	mux.HandleFunc("GET /api/v1/spaces/{key}/integrations/gitlab/{id}/deliveries/{delivery}", a.handleGetDelivery)
	mux.HandleFunc("POST /api/v1/spaces/{key}/integrations/gitlab/{id}/deliveries/{delivery}/replay", a.handleReplayDelivery)
	mux.HandleFunc("POST /hooks/gitlab/{id}", a.handleGitLabHook)
}

// ---- automation rules (space admins) ----

func (a *api) handleListRules(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	list, err := automation.List(r.Context(), a.pool, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"rules": nonNil(list), "triggers": automation.Triggers, "actionTypes": automation.ActionTypes,
	})
}

func (a *api) handleCreateRule(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	var body automation.Rule
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var out automation.Rule
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		out, err = automation.Create(r.Context(), tx, s.ID, p.User.ID, body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (a *api) handleUpdateRule(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	var body automation.Rule
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var out automation.Rule
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		out, err = automation.Update(r.Context(), tx, s.ID, r.PathValue("id"), body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (a *api) handleDeleteRule(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return automation.Delete(r.Context(), tx, s.ID, r.PathValue("id"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleListRuns(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	list, err := automation.Runs(r.Context(), a.pool, s.ID, 100)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"runs": nonNil(list)})
}

// ---- GitLab integrations (space admins) ----

type gitlabView struct {
	gitlab.Integration
	WebhookURL string `json:"webhookUrl"`
	Secret     string `json:"secret,omitempty"`
}

func (a *api) gitlabView(in gitlab.Integration, secret string) gitlabView {
	return gitlabView{Integration: in, WebhookURL: a.baseURL + "/hooks/gitlab/" + in.ID, Secret: secret}
}

func (a *api) handleListGitLab(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	list, err := gitlab.List(r.Context(), a.pool, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]gitlabView, len(list))
	for i, in := range list {
		out[i] = a.gitlabView(in, "")
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"integrations": out})
}

func (a *api) handleCreateGitLab(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	var body gitlab.New
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	var in gitlab.Integration
	var secret string
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		in, secret, err = gitlab.Create(r.Context(), tx, s.ID, p.User.ID, body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, a.gitlabView(in, secret))
}

// loadIntegration checks space admin rights and that the {id} integration
// belongs to the space.
func (a *api) loadIntegration(w http.ResponseWriter, r *http.Request) (gitlab.Integration, bool) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return gitlab.Integration{}, false
	}
	in, err := gitlab.Get(r.Context(), a.pool, r.PathValue("id"))
	if err == nil && in.SpaceID != s.ID {
		err = authz.ErrForbidden
	}
	if err != nil {
		a.fail(w, r, err)
		return in, false
	}
	return in, true
}

func (a *api) handleDeleteGitLab(w http.ResponseWriter, r *http.Request) {
	in, ok := a.loadIntegration(w, r)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error { return gitlab.Delete(r.Context(), tx, in) }); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleListDeliveries(w http.ResponseWriter, r *http.Request) {
	in, ok := a.loadIntegration(w, r)
	if !ok {
		return
	}
	list, err := gitlab.Deliveries(r.Context(), a.pool, in.ID, 100)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deliveries": nonNil(list)})
}

func (a *api) handleGetDelivery(w http.ResponseWriter, r *http.Request) {
	in, ok := a.loadIntegration(w, r)
	if !ok {
		return
	}
	d, err := gitlab.GetDelivery(r.Context(), a.pool, in.ID, r.PathValue("delivery"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

func (a *api) handleReplayDelivery(w http.ResponseWriter, r *http.Request) {
	in, ok := a.loadIntegration(w, r)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		return gitlab.Replay(r.Context(), tx, in.ID, r.PathValue("delivery"))
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// maxWebhookBody limits inbound webhook payloads.
const maxWebhookBody = 10 << 20

// handleGitLabHook receives a GitLab webhook. It checks X-Gitlab-Token,
// stores the delivery and returns; a background job processes it.
func (a *api) handleGitLabHook(w http.ResponseWriter, r *http.Request) {
	ctx := audit.WithActor(r.Context(), audit.Actor{Type: audit.ActorWebhook, Source: audit.SourceWebhook})
	in, err := gitlab.Verify(ctx, a.pool, r.PathValue("id"), r.Header.Get("X-Gitlab-Token"))
	if errors.Is(err, gitlab.ErrBadToken) {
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
	var id string
	var dup bool
	if err := db.WithTx(ctx, a.pool, func(tx pgx.Tx) (err error) {
		id, dup, err = gitlab.Receive(ctx, tx, in, r.Header.Get("X-Gitlab-Event-UUID"), r.Header.Get("X-Gitlab-Event"), body)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"deliveryId": id, "duplicate": dup})
}
