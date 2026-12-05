package server

import (
	"context"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/ai"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/settings"
	"github.com/clbi/prowiki/internal/spaces"
	"github.com/clbi/prowiki/internal/support"
)

// Support spaces: mailboxes, the email conversation on tickets, FAQ
// suggestions and AI reply drafts.
func (a *api) supportRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/spaces/{key}/mailboxes", a.handleListMailboxes)
	mux.HandleFunc("POST /api/v1/spaces/{key}/mailboxes", a.handleCreateMailbox)
	mux.HandleFunc("PUT /api/v1/spaces/{key}/mailboxes/{id}", a.handleUpdateMailbox)
	mux.HandleFunc("DELETE /api/v1/spaces/{key}/mailboxes/{id}", a.handleDeleteMailbox)
	mux.HandleFunc("POST /api/v1/spaces/{key}/mailboxes/{id}/poll", a.handlePollMailbox)
	mux.HandleFunc("GET /api/v1/items/{item}/conversation", a.handleConversation)
	mux.HandleFunc("POST /api/v1/items/{item}/replies", a.handleReply)
	mux.HandleFunc("GET /api/v1/items/{item}/suggestions", a.handleSupportSuggestions)
	mux.HandleFunc("POST /api/v1/items/{item}/reply-draft", a.handleReplyDraft)
	mux.HandleFunc("GET /api/v1/items/{item}/faq", a.handleFAQDefaults)
	mux.HandleFunc("POST /api/v1/items/{item}/faq", a.handleSaveFAQ)
}

func (a *api) handleListMailboxes(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	list, err := support.List(r.Context(), a.pool, s.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"mailboxes": nonNil(list), "secretKeySet": a.support.Box.Enabled()})
}

func (a *api) handleCreateMailbox(w http.ResponseWriter, r *http.Request) {
	p, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	var in support.Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	m, err := a.support.Create(r.Context(), s.ID, p.User.ID, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, m)
}

func (a *api) handleUpdateMailbox(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	var in support.Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	m, err := a.support.Update(r.Context(), s.ID, r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

func (a *api) handleDeleteMailbox(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	if err := support.Delete(r.Context(), a.pool, s.ID, r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handlePollMailbox(w http.ResponseWriter, r *http.Request) {
	_, s, _, ok := a.loadSpace(w, r, authz.AdminSpace)
	if !ok {
		return
	}
	m, err := support.Get(r.Context(), a.pool, s.ID, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	n, err := a.support.PollMailbox(r.Context(), m.ID)
	if err != nil && strings.Contains(err.Error(), "being read") {
		httpx.WriteError(w, http.StatusConflict, "conflict", "the mailbox is being read right now; try again in a minute")
		return
	}
	// A mail server error is saved on the mailbox and shown there.
	m, gerr := support.Get(r.Context(), a.pool, s.ID, m.ID)
	if gerr != nil {
		a.fail(w, r, gerr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"received": n, "mailbox": m})
}

type mailboxOption struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
}

// aiReady reports whether AI may draft replies for a space's tickets.
func (a *api) aiReady(ctx context.Context, spaceID string) (bool, error) {
	cfg, err := settings.GetAI(ctx, a.pool)
	if err != nil || !cfg.AssistantReady() {
		return false, err
	}
	var on bool
	err = a.pool.QueryRow(ctx, `SELECT ai_enabled FROM spaces WHERE id = $1`, spaceID).Scan(&on)
	return on, err
}

func (a *api) handleConversation(w http.ResponseWriter, r *http.Request) {
	_, it, role, ok := a.loadItem(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	ctx := r.Context()
	msgs, err := support.Conversation(ctx, a.pool, it.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defaults, err := support.ReplyDefaults(ctx, a.pool, it)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	list, err := support.List(ctx, a.pool, it.SpaceID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	opts := []mailboxOption{}
	for _, m := range list {
		if m.Enabled {
			opts = append(opts, mailboxOption{ID: m.ID, Name: m.Name, Address: m.Address})
		}
	}
	aiOn, err := a.aiReady(ctx, it.SpaceID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"messages": nonNil(msgs), "defaults": defaults, "mailboxes": opts,
		"canReply": role.Allows(authz.EditContent), "aiDrafts": aiOn,
	})
}

func (a *api) handleReply(w http.ResponseWriter, r *http.Request) {
	p, it, role, ok := a.loadItem(w, r, authz.EditContent)
	if !ok {
		return
	}
	var in support.ReplyInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var msg support.Message
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) (err error) {
		msg, err = support.Reply(r.Context(), tx, it, p.User.ID, role, in)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, msg)
}

func (a *api) handleSupportSuggestions(w http.ResponseWriter, r *http.Request) {
	p, it, _, ok := a.loadItem(w, r, authz.ViewSpace)
	if !ok {
		return
	}
	s, err := support.Suggest(r.Context(), a.pool, p, it, 5)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, s)
}

func (a *api) handleReplyDraft(w http.ResponseWriter, r *http.Request) {
	p, it, _, ok := a.loadItem(w, r, authz.EditContent)
	if !ok {
		return
	}
	var req struct {
		Instructions string `json:"instructions"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	ctx := r.Context()
	cfg, err := settings.GetAI(ctx, a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	space, err := spaces.GetByKey(ctx, a.pool, it.SpaceKey)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !cfg.AssistantReady() || !space.AIEnabled {
		httpx.WriteError(w, http.StatusForbidden, "assistant_disabled", "AI is not turned on for this space")
		return
	}
	provider, err := a.aiProvider(ctx, cfg)
	if err != nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "provider_unavailable", "the AI model is not reachable: "+err.Error())
		return
	}
	p.AI = true
	system, prompt, sources, err := support.DraftPrompt(ctx, a.pool, p, it, space.Name, req.Instructions)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	runID, err := a.startAIRun(ctx, p.User.ID, provider, "Draft a reply to "+it.Key)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	res, err := provider.Converse(ctx, ai.Request{System: system, MaxTokens: 2000,
		Messages: []ai.Message{{Role: ai.RoleUser, Content: []ai.Block{{Text: prompt}}}}}, func(string) {})
	if err != nil {
		a.finishAIRun(context.WithoutCancel(ctx), runID, "failed", ai.Result{}, err.Error())
		a.log.WarnContext(ctx, "reply draft failed", "error", err, "item", it.Key)
		httpx.WriteError(w, http.StatusBadGateway, "provider_failed", "the AI model call failed")
		return
	}
	a.finishAIRun(context.WithoutCancel(ctx), runID, "completed", ai.Result{Usage: res.Usage}, "")
	var b strings.Builder
	for _, blk := range res.Message.Content {
		b.WriteString(blk.Text)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"draft": strings.TrimSpace(b.String()), "sources": sources})
}

func (a *api) handleFAQDefaults(w http.ResponseWriter, r *http.Request) {
	_, it, _, ok := a.loadItem(w, r, authz.EditContent)
	if !ok {
		return
	}
	in, err := support.FAQDefaults(r.Context(), a.pool, it)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, in)
}

func (a *api) handleSaveFAQ(w http.ResponseWriter, r *http.Request) {
	p, it, _, ok := a.loadItem(w, r, authz.EditContent)
	if !ok {
		return
	}
	var in support.FAQInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var id string
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		pg, err := support.SaveFAQ(r.Context(), tx, it, p.User.ID, in)
		id = pg.ID
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"pageId": id, "spaceKey": it.SpaceKey})
}
