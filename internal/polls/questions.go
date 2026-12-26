package polls

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/risks"
)

// QuestionInput sets a question.
type QuestionInput struct {
	Type        string `json:"type"`
	Prompt      string `json:"prompt"`
	Description string `json:"description"`
	// Options of choice and rating questions. An option keeps its id when it
	// is given; new ones get an id.
	Options    []Option `json:"options"`
	MaxChoices int      `json:"maxChoices"`
	ScaleMax   int      `json:"scaleMax"`
	// Risk is the key of the risk that a risk question scores. Its title is
	// the prompt when that is empty.
	Risk     string `json:"risk"`
	Residual bool   `json:"residual"`
}

// question checks the input and returns the question it describes.
func (c *Caller) question(ctx context.Context, db identity.DB, in QuestionInput) (Question, error) {
	q := Question{Type: in.Type, Prompt: strings.TrimSpace(in.Prompt), Description: strings.TrimSpace(in.Description), Options: []Option{}, MaxChoices: 1, ScaleMax: 5}
	switch in.Type {
	case Choice, Rating:
		used := map[string]bool{}
		for _, o := range in.Options {
			used[o.ID] = true
		}
		seen := map[string]bool{}
		next := 1
		for _, o := range in.Options {
			o.Text = strings.TrimSpace(o.Text)
			if o.Text == "" {
				continue
			}
			if utf8.RuneCountInString(o.Text) > 200 || len(o.ID) > 40 {
				return q, invalid("options are at most 200 characters")
			}
			if o.ID == "" {
				for used[fmt.Sprintf("o%d", next)] {
					next++
				}
				o.ID = fmt.Sprintf("o%d", next)
				used[o.ID] = true
			}
			if seen[o.ID] {
				return q, invalid("two options have the same id")
			}
			seen[o.ID] = true
			q.Options = append(q.Options, o)
		}
		least := 2
		if in.Type == Rating {
			least = 1
		}
		if len(q.Options) < least || len(q.Options) > MaxOptions {
			return q, invalid("give %d to %d options", least, MaxOptions)
		}
		if in.Type == Choice && in.MaxChoices != 0 {
			q.MaxChoices = in.MaxChoices
			if q.MaxChoices < 1 || q.MaxChoices > len(q.Options) {
				return q, invalid("participants can pick 1 to %d options", len(q.Options))
			}
		}
		if in.Type == Rating && in.ScaleMax != 0 {
			q.ScaleMax = in.ScaleMax
			if q.ScaleMax < 2 || q.ScaleMax > 10 {
				return q, invalid("the scale goes to 2 up to 10")
			}
		}
	case Risk:
		r, err := risks.Open(ctx, db, c.p, strings.TrimSpace(in.Risk))
		if errors.Is(err, identity.ErrNotFound) {
			return q, invalid("risk %q not found", in.Risk)
		}
		if err != nil {
			return q, err
		}
		q.riskItemID, q.Residual = &r.Item.ID, in.Residual
		if q.Prompt == "" {
			q.Prompt = r.Item.Title
		}
	case Text:
	default:
		return q, invalid("type must be choice, rating, risk or text")
	}
	if n := utf8.RuneCountInString(q.Prompt); n == 0 || n > 500 {
		return q, invalid("the question must be 1 to 500 characters")
	}
	if utf8.RuneCountInString(q.Description) > 2000 {
		return q, invalid("description is at most 2000 characters")
	}
	return q, nil
}

func questionAudit(q Question) map[string]any {
	return map[string]any{"question": q.ID, "type": q.Type, "prompt": q.Prompt, "options": q.Options, "residual": q.Residual}
}

// AddQuestions adds questions at the end of the poll.
func (o Opened) AddQuestions(ctx context.Context, tx pgx.Tx, list []QuestionInput) error {
	o, err := o.lockEdit(ctx, tx)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return invalid("give at least one question")
	}
	if o.QuestionCount+len(list) > MaxQuestions {
		return invalid("a poll has at most %d questions", MaxQuestions)
	}
	var added []map[string]any
	for _, in := range list {
		q, err := o.c.question(ctx, tx, in)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO poll_questions (poll_id, position, type, prompt, description, options, max_choices, scale_max, risk_item_id, residual)
			VALUES ($1, (SELECT coalesce(max(position) + 1, 0) FROM poll_questions WHERE poll_id = $1), $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
			o.ID, q.Type, q.Prompt, q.Description, q.Options, q.MaxChoices, q.ScaleMax, q.riskItemID, q.Residual).Scan(&q.ID); err != nil {
			return err
		}
		added = append(added, questionAudit(q))
	}
	if o.State == Open && o.Pace == Live {
		if err := o.ensureCurrent(ctx, tx); err != nil {
			return err
		}
	}
	return o.record(ctx, tx, "poll.questions.add", nil, added)
}

// lockQuestion locks the poll for a change and finds one of its questions.
func (o Opened) lockQuestion(ctx context.Context, tx pgx.Tx, id string) (Opened, Question, error) {
	o, err := o.lockEdit(ctx, tx)
	if err != nil {
		return o, Question{}, err
	}
	q, err := o.find(ctx, tx, id)
	return o, q, err
}

func (o Opened) find(ctx context.Context, db identity.DB, id string) (Question, error) {
	list, err := o.questions(ctx, db)
	if err != nil {
		return Question{}, err
	}
	i := slices.IndexFunc(list, func(q Question) bool { return q.ID == id })
	if i < 0 {
		return Question{}, identity.ErrNotFound
	}
	q := list[i]
	return q, db.QueryRow(ctx, `SELECT count(*) FROM poll_votes WHERE question_id = $1`, q.ID).Scan(&q.Votes)
}

// UpdateQuestion replaces a question. Once someone has answered it, only
// its text and description can change: the answers would no longer fit.
func (o Opened) UpdateQuestion(ctx context.Context, tx pgx.Tx, id string, in QuestionInput) error {
	o, before, err := o.lockQuestion(ctx, tx, id)
	if err != nil {
		return err
	}
	if in.Type != before.Type {
		return invalid("the type of a question cannot change")
	}
	q := before
	if before.Votes > 0 || (before.Type == Risk && in.Risk == "") {
		// Keep what the answers build on. A risk question without a risk key
		// is one whose risk the caller cannot see; it keeps its risk too.
		q.Prompt, q.Description = strings.TrimSpace(in.Prompt), strings.TrimSpace(in.Description)
		if n := utf8.RuneCountInString(q.Prompt); n == 0 || n > 500 || utf8.RuneCountInString(q.Description) > 2000 {
			return invalid("the question must be 1 to 500 characters, its description at most 2000")
		}
		if before.Votes == 0 {
			q.Residual = in.Residual
		} else if !sameShape(before, in) {
			return invalid("people have already answered; clear the answers before changing more than the text")
		}
	} else {
		if q, err = o.c.question(ctx, tx, in); err != nil {
			return err
		}
		q.ID = id
	}
	if _, err := tx.Exec(ctx, `UPDATE poll_questions SET prompt = $2, description = $3, options = $4, max_choices = $5, scale_max = $6, risk_item_id = $7, residual = $8 WHERE id = $1`,
		id, q.Prompt, q.Description, q.Options, q.MaxChoices, q.ScaleMax, q.riskItemID, q.Residual); err != nil {
		return err
	}
	return o.record(ctx, tx, "poll.question.update", questionAudit(before), questionAudit(q))
}

// sameShape reports whether in leaves everything but the text of q alone.
func sameShape(q Question, in QuestionInput) bool {
	switch q.Type {
	case Choice:
		return slices.Equal(q.Options, in.Options) && in.MaxChoices == q.MaxChoices
	case Rating:
		return slices.Equal(q.Options, in.Options) && in.ScaleMax == q.ScaleMax
	case Risk:
		return in.Residual == q.Residual && (in.Risk == "" || in.Risk == q.Risk.Key)
	}
	return true
}

// DeleteQuestion removes a question with its answers. A live poll that was
// on it moves to the first question.
func (o Opened) DeleteQuestion(ctx context.Context, tx pgx.Tx, id string) error {
	o, q, err := o.lockQuestion(ctx, tx, id)
	if err != nil {
		return err
	}
	if o.State == Open && o.QuestionCount == 1 {
		return invalid("close the poll before removing its last question")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM poll_questions WHERE id = $1`, id); err != nil {
		return err
	}
	if o.State == Open {
		if err := o.ensureCurrent(ctx, tx); err != nil {
			return err
		}
	}
	return o.record(ctx, tx, "poll.question.delete", questionAudit(q), nil)
}

// Reorder puts the questions in the order of ids, which must name them all.
func (o Opened) Reorder(ctx context.Context, tx pgx.Tx, ids []string) error {
	o, err := o.lockEdit(ctx, tx)
	if err != nil {
		return err
	}
	list, err := o.questions(ctx, tx)
	if err != nil {
		return err
	}
	have := make([]string, len(list))
	for i, q := range list {
		have[i] = q.ID
	}
	if !slices.Equal(slices.Sorted(slices.Values(have)), slices.Sorted(slices.Values(ids))) {
		return invalid("give every question of the poll once")
	}
	for i, id := range ids {
		if _, err := tx.Exec(ctx, `UPDATE poll_questions SET position = $2 WHERE id = $1`, id, i); err != nil {
			return err
		}
	}
	return o.record(ctx, tx, "poll.questions.reorder", have, ids)
}

// Show moves a live poll to a question.
func (o Opened) Show(ctx context.Context, tx pgx.Tx, id string) error {
	o, q, err := o.lockQuestion(ctx, tx, id)
	if err != nil {
		return err
	}
	// Two statements: the unique index allows one current question at a time.
	if _, err := tx.Exec(ctx, `UPDATE poll_questions SET is_current = false WHERE poll_id = $1 AND is_current`, o.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE poll_questions SET is_current = true WHERE id = $1`, id); err != nil {
		return err
	}
	return o.record(ctx, tx, "poll.question.show", nil, map[string]any{"question": q.ID, "prompt": q.Prompt})
}

// Reveal shows a question's results to participants and stops the voting on
// it, or hides them again and reopens the voting.
func (o Opened) Reveal(ctx context.Context, tx pgx.Tx, id string, revealed bool) error {
	o, q, err := o.lockQuestion(ctx, tx, id)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE poll_questions SET revealed = $2 WHERE id = $1`, id, revealed); err != nil {
		return err
	}
	return o.record(ctx, tx, "poll.question.reveal", map[string]any{"question": q.ID, "revealed": q.Revealed}, map[string]any{"question": q.ID, "revealed": revealed})
}

// Reset clears the answers to a question and reopens the voting on it.
func (o Opened) Reset(ctx context.Context, tx pgx.Tx, id string) error {
	o, q, err := o.lockQuestion(ctx, tx, id)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM poll_votes WHERE question_id = $1`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE poll_questions SET revealed = false WHERE id = $1`, id); err != nil {
		return err
	}
	return o.record(ctx, tx, "poll.question.reset", map[string]any{"question": q.ID, "votes": q.Votes}, nil)
}

// Apply saves a score the group agreed on to the risk of a risk question,
// as its inherent or residual risk. The rules of the risk register hold:
// the caller must be allowed to edit the risk, and rescoring an accepted
// risk asks for a new approval.
func (o Opened) Apply(ctx context.Context, tx pgx.Tx, id string, likelihood, impact int) error {
	o, q, err := o.lockQuestion(ctx, tx, id)
	if err != nil {
		return err
	}
	if q.Type != Risk {
		return invalid("only risk questions have a risk to score")
	}
	if q.Risk.Key == "" {
		return invalid("the risk no longer exists, or you do not have access to it")
	}
	r, err := risks.Open(ctx, tx, o.c.p, q.Risk.Key)
	if err != nil {
		return err
	}
	cur, err := r.Get(ctx, tx)
	if err != nil {
		return err
	}
	in := risks.InputOf(cur.Risk)
	if q.Residual {
		in.ResidualLikelihood, in.ResidualImpact = &likelihood, &impact
	} else {
		in.Likelihood, in.Impact = &likelihood, &impact
	}
	if _, err := r.Assess(ctx, tx, in); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE poll_questions SET applied_likelihood = $2, applied_impact = $3, applied_at = now() WHERE id = $1`, id, likelihood, impact); err != nil {
		return err
	}
	return o.record(ctx, tx, "poll.question.apply", nil, map[string]any{"question": q.ID, "risk": q.Risk.Key, "residual": q.Residual, "likelihood": likelihood, "impact": impact})
}

// Vote saves the caller's answer to a question, replacing an earlier one.
func (o Opened) Vote(ctx context.Context, tx pgx.Tx, questionID string, a Answer) error {
	// Shared, so that votes do not wait for each other but closing the poll
	// or showing the results waits for the votes under way.
	o, err := o.lock(ctx, tx, "SHARE")
	if err != nil {
		return err
	}
	q, err := o.find(ctx, tx, questionID)
	if err != nil {
		return err
	}
	if !o.voting(q) {
		return fmt.Errorf("%w: voting on this question is closed", identity.ErrConflict)
	}
	m, err := risks.GetMatrix(ctx, tx)
	if err != nil {
		return err
	}
	if a, err = q.clean(a, m.Size()); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO poll_votes (question_id, user_id, answer) VALUES ($1, $2, $3)
		ON CONFLICT (question_id, user_id) DO UPDATE SET answer = $3, updated_at = now()`, q.ID, o.c.p.User.ID, a)
	return err
}
