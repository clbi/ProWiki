package server

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/polls"
)

// Polls: making and running them (editors), and joining with a code.
func (a *api) pollRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/spaces/{key}/polls", a.handlePolls)
	mux.HandleFunc("POST /api/v1/spaces/{key}/polls", a.handleCreatePoll)
	mux.HandleFunc("GET /api/v1/polls/{id}", a.handlePoll)
	mux.HandleFunc("PATCH /api/v1/polls/{id}", a.handleUpdatePoll)
	mux.HandleFunc("DELETE /api/v1/polls/{id}", a.handleDeletePoll)
	mux.HandleFunc("PUT /api/v1/polls/{id}/state", a.handlePollState)
	mux.HandleFunc("POST /api/v1/polls/{id}/questions", a.handleAddPollQuestions)
	mux.HandleFunc("PUT /api/v1/polls/{id}/question-order", a.handlePollOrder)
	mux.HandleFunc("PUT /api/v1/polls/{id}/questions/{question}", a.handleUpdatePollQuestion)
	mux.HandleFunc("DELETE /api/v1/polls/{id}/questions/{question}", a.handleDeletePollQuestion)
	mux.HandleFunc("POST /api/v1/polls/{id}/questions/{question}/show", a.handleShowPollQuestion)
	mux.HandleFunc("PUT /api/v1/polls/{id}/questions/{question}/revealed", a.handleRevealPollQuestion)
	mux.HandleFunc("DELETE /api/v1/polls/{id}/questions/{question}/votes", a.handleResetPollQuestion)
	mux.HandleFunc("POST /api/v1/polls/{id}/questions/{question}/apply", a.handleApplyPollQuestion)
	mux.HandleFunc("GET /api/v1/poll-codes/{code}", a.handleJoinPoll)
	mux.HandleFunc("PUT /api/v1/poll-codes/{code}/votes/{question}", a.handlePollVote)
}

func (a *api) handlePolls(w http.ResponseWriter, r *http.Request) {
	p, s, ok := a.openSpace(w, r)
	if !ok {
		return
	}
	list, err := polls.As(p).List(r.Context(), a.pool, s)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"polls": nonNil(list)})
}

func (a *api) handleCreatePoll(w http.ResponseWriter, r *http.Request) {
	p, s, ok := a.openSpace(w, r)
	if !ok {
		return
	}
	var in polls.Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	var v polls.View
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		o, err := polls.As(p).Create(r.Context(), tx, s, in)
		if err != nil {
			return err
		}
		v, err = o.View(r.Context(), tx)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, v)
}

// openPoll opens the poll in the {id} path value for the caller.
func (a *api) openPoll(w http.ResponseWriter, r *http.Request) (polls.Opened, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return polls.Opened{}, false
	}
	o, err := polls.As(p).Open(r.Context(), a.pool, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return o, false
	}
	return o, true
}

func (a *api) handlePoll(w http.ResponseWriter, r *http.Request) {
	o, ok := a.openPoll(w, r)
	if !ok {
		return
	}
	v, err := o.View(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// changePoll runs change on the poll in the path and answers with the poll
// as it is afterwards.
func (a *api) changePoll(w http.ResponseWriter, r *http.Request, body any, change func(tx pgx.Tx, o polls.Opened) error) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	o, ok := a.openPoll(w, r)
	if !ok {
		return
	}
	if body != nil && !httpx.DecodeJSON(w, r, body) {
		return
	}
	var v polls.View
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := change(tx, o); err != nil {
			return err
		}
		o, err := polls.As(p).Open(r.Context(), tx, o.ID)
		if err != nil {
			return err
		}
		v, err = o.View(r.Context(), tx)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (a *api) handleUpdatePoll(w http.ResponseWriter, r *http.Request) {
	var in polls.Input
	a.changePoll(w, r, &in, func(tx pgx.Tx, o polls.Opened) error { return o.Update(r.Context(), tx, in) })
}

func (a *api) handleDeletePoll(w http.ResponseWriter, r *http.Request) {
	o, ok := a.openPoll(w, r)
	if !ok {
		return
	}
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error { return o.Delete(r.Context(), tx) }); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handlePollState(w http.ResponseWriter, r *http.Request) {
	var body struct {
		State string `json:"state"`
	}
	a.changePoll(w, r, &body, func(tx pgx.Tx, o polls.Opened) error { return o.SetState(r.Context(), tx, body.State) })
}

func (a *api) handleAddPollQuestions(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Questions []polls.QuestionInput `json:"questions"`
	}
	a.changePoll(w, r, &body, func(tx pgx.Tx, o polls.Opened) error { return o.AddQuestions(r.Context(), tx, body.Questions) })
}

func (a *api) handlePollOrder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Questions []string `json:"questions"`
	}
	a.changePoll(w, r, &body, func(tx pgx.Tx, o polls.Opened) error { return o.Reorder(r.Context(), tx, body.Questions) })
}

func (a *api) handleUpdatePollQuestion(w http.ResponseWriter, r *http.Request) {
	var in polls.QuestionInput
	a.changePoll(w, r, &in, func(tx pgx.Tx, o polls.Opened) error {
		return o.UpdateQuestion(r.Context(), tx, r.PathValue("question"), in)
	})
}

func (a *api) handleDeletePollQuestion(w http.ResponseWriter, r *http.Request) {
	a.changePoll(w, r, nil, func(tx pgx.Tx, o polls.Opened) error {
		return o.DeleteQuestion(r.Context(), tx, r.PathValue("question"))
	})
}

func (a *api) handleShowPollQuestion(w http.ResponseWriter, r *http.Request) {
	a.changePoll(w, r, nil, func(tx pgx.Tx, o polls.Opened) error { return o.Show(r.Context(), tx, r.PathValue("question")) })
}

func (a *api) handleRevealPollQuestion(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Revealed bool `json:"revealed"`
	}
	a.changePoll(w, r, &body, func(tx pgx.Tx, o polls.Opened) error {
		return o.Reveal(r.Context(), tx, r.PathValue("question"), body.Revealed)
	})
}

func (a *api) handleResetPollQuestion(w http.ResponseWriter, r *http.Request) {
	a.changePoll(w, r, nil, func(tx pgx.Tx, o polls.Opened) error { return o.Reset(r.Context(), tx, r.PathValue("question")) })
}

func (a *api) handleApplyPollQuestion(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Likelihood int `json:"likelihood"`
		Impact     int `json:"impact"`
	}
	a.changePoll(w, r, &body, func(tx pgx.Tx, o polls.Opened) error {
		return o.Apply(r.Context(), tx, r.PathValue("question"), body.Likelihood, body.Impact)
	})
}

// joinPoll opens the poll with the {code} path value for a participant.
func (a *api) joinPoll(w http.ResponseWriter, r *http.Request) (polls.Opened, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return polls.Opened{}, false
	}
	o, err := polls.As(p).Join(r.Context(), a.pool, r.PathValue("code"))
	if err != nil {
		a.fail(w, r, err)
		return o, false
	}
	return o, true
}

func (a *api) handleJoinPoll(w http.ResponseWriter, r *http.Request) {
	o, ok := a.joinPoll(w, r)
	if !ok {
		return
	}
	v, err := o.Participate(r.Context(), a.pool)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (a *api) handlePollVote(w http.ResponseWriter, r *http.Request) {
	o, ok := a.joinPoll(w, r)
	if !ok {
		return
	}
	var answer polls.Answer
	if !httpx.DecodeJSON(w, r, &answer) {
		return
	}
	var v polls.View
	if err := db.WithTx(r.Context(), a.pool, func(tx pgx.Tx) error {
		if err := o.Vote(r.Context(), tx, r.PathValue("question"), answer); err != nil {
			return err
		}
		var err error
		v, err = o.Participate(r.Context(), tx)
		return err
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}
