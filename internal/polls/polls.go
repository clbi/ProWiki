// Package polls runs polls that people join with a code: live, where
// everyone answers the question the presenter is on, or at their own pace.
// Questions choose between options, rate them, score a risk on the risk
// matrix, or take free text.
//
// Editors of the space make and run polls and always see the results.
// Participants see the results of a question once an editor shows them,
// which also stops the voting on it, and of every question once the poll is
// closed. In anonymous polls nobody is told who answered what; the database
// keeps it so that people can change their answer but not vote twice.
//
// Votes are not written to the audit log, which would name the voters.
// Everything else is.
package polls

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/risks"
	"github.com/clbi/prowiki/internal/spaces"
)

// SpaceType is the key of the poll space type.
const SpaceType = "polls"

// States of a poll.
const (
	Draft  = "draft"
	Open   = "open"
	Closed = "closed"
)

// Paces of a poll.
const (
	Live = "live"
	Self = "self"
)

// Who may answer a poll.
const (
	// AccessSpace is everyone who can see the space.
	AccessSpace = "space"
	// AccessSignedIn is any signed-in user who has the code.
	AccessSignedIn = "signed_in"
)

// Question types.
const (
	Choice = "choice"
	Rating = "rating"
	Risk   = "risk"
	Text   = "text"
)

// Limits.
const (
	MaxQuestions = 100
	MaxOptions   = 20
	MaxText      = 500
)

// Poll is a poll without its questions.
type Poll struct {
	ID          string         `json:"id"`
	SpaceKey    string         `json:"spaceKey"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Code        string         `json:"code"`
	State       string         `json:"state"`
	Pace        string         `json:"pace"`
	Access      string         `json:"access"`
	Anonymous   bool           `json:"anonymous"`
	CreatedBy   *items.UserRef `json:"createdBy"`
	CreatedAt   time.Time      `json:"createdAt"`
	OpenedAt    *time.Time     `json:"openedAt"`
	ClosedAt    *time.Time     `json:"closedAt"`
	// QuestionCount and Participants (who answered something) are totals.
	QuestionCount int `json:"questionCount"`
	Participants  int `json:"participants"`
	spaceID       string
}

// Option is an option of a choice or rating question.
type Option struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// RiskRef is the risk a question scores. Key is empty when the caller may
// not see the risk.
type RiskRef struct {
	Key string `json:"key"`
	// Applied is the score last saved to the risk from the question.
	Likelihood *int       `json:"appliedLikelihood"`
	Impact     *int       `json:"appliedImpact"`
	AppliedAt  *time.Time `json:"appliedAt"`
}

// Question is a question as one person sees it.
type Question struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Prompt      string   `json:"prompt"`
	Description string   `json:"description"`
	Options     []Option `json:"options"`
	MaxChoices  int      `json:"maxChoices"`
	ScaleMax    int      `json:"scaleMax"`
	// Residual scores the residual instead of the inherent risk.
	Residual bool     `json:"residual"`
	Risk     *RiskRef `json:"risk"`
	Current  bool     `json:"current"`
	Revealed bool     `json:"revealed"`
	// Voting is true while participants may answer.
	Voting bool `json:"voting"`
	// Votes is how many have answered.
	Votes    int     `json:"votes"`
	MyAnswer *Answer `json:"myAnswer"`
	// Results is nil when they are not shown to the caller yet.
	Results *Results `json:"results"`

	riskItemID *string
}

// View is a poll with its questions as one person sees it.
type View struct {
	Poll
	// CanEdit is true for those who may change and run the poll.
	CanEdit   bool       `json:"canEdit"`
	Questions []Question `json:"questions"`
}

// Caller works with polls as a person.
type Caller struct {
	p     auth.Principal
	items *items.Caller
}

// As returns the Caller for a principal.
func As(p auth.Principal) *Caller { return &Caller{p: p, items: items.As(p)} }

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", identity.ErrInvalid, fmt.Sprintf(format, args...))
}

const pollSQL = `
	SELECT p.id, p.space_id, s.key, p.title, p.description, p.code, p.state, p.pace, p.access, p.anonymous, p.created_at, p.opened_at, p.closed_at,
		u.id, u.display_name, u.email,
		(SELECT count(*) FROM poll_questions q WHERE q.poll_id = p.id),
		(SELECT count(DISTINCT v.user_id) FROM poll_votes v JOIN poll_questions q ON q.id = v.question_id WHERE q.poll_id = p.id)
	FROM polls p JOIN spaces s ON s.id = p.space_id LEFT JOIN users u ON u.id = p.created_by
	WHERE `

func scanPoll(row pgx.CollectableRow) (Poll, error) {
	var p Poll
	var uid, name, email *string
	err := row.Scan(&p.ID, &p.spaceID, &p.SpaceKey, &p.Title, &p.Description, &p.Code, &p.State, &p.Pace, &p.Access, &p.Anonymous,
		&p.CreatedAt, &p.OpenedAt, &p.ClosedAt, &uid, &name, &email, &p.QuestionCount, &p.Participants)
	if uid != nil {
		p.CreatedBy = &items.UserRef{ID: *uid, DisplayName: *name, Email: *email}
	}
	return p, err
}

// List returns the polls of a space the caller has opened, newest first.
// Drafts are for editors only.
func (c *Caller) List(ctx context.Context, db identity.DB, s spaces.Opened) ([]Poll, error) {
	rows, err := db.Query(ctx, pollSQL+`p.space_id = $1 AND (p.state <> 'draft' OR $2) ORDER BY p.created_at DESC, p.id`, s.ID, s.Role.Allows(authz.EditContent))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanPoll)
}

// Opened is a poll the caller may see.
type Opened struct {
	Poll
	c *Caller
	// space is nil when the caller joined with the code without being able
	// to see the space.
	space    *spaces.Opened
	archived bool
}

// Open finds a poll in a space the caller can see.
func (c *Caller) Open(ctx context.Context, db identity.DB, id string) (Opened, error) {
	if !uuidPattern.MatchString(id) {
		return Opened{}, identity.ErrNotFound
	}
	o, err := c.open(ctx, db, `p.id = $1`, id)
	if err != nil {
		return o, err
	}
	if o.space == nil || (o.State == Draft && !o.canEdit()) {
		return Opened{}, identity.ErrNotFound
	}
	return o, nil
}

// Join finds a poll by its code for someone who wants to answer it.
func (c *Caller) Join(ctx context.Context, db identity.DB, code string) (Opened, error) {
	code = strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return r
	}, code)
	o, err := c.open(ctx, db, `p.code = $1`, code)
	if err != nil {
		return o, err
	}
	if o.space == nil && o.Access != AccessSignedIn {
		return Opened{}, identity.ErrNotFound
	}
	return o, nil
}

func (c *Caller) open(ctx context.Context, db identity.DB, cond string, arg any) (Opened, error) {
	rows, err := db.Query(ctx, pollSQL+cond, arg)
	if err != nil {
		return Opened{}, err
	}
	p, err := pgx.CollectExactlyOneRow(rows, scanPoll)
	if errors.Is(err, pgx.ErrNoRows) {
		return Opened{}, identity.ErrNotFound
	}
	if err != nil {
		return Opened{}, err
	}
	o := Opened{Poll: p, c: c}
	s, err := spaces.As(c.p).OpenID(ctx, db, p.spaceID)
	switch {
	case err == nil:
		o.space, o.archived = &s, s.ArchivedAt != nil
	case errors.Is(err, authz.ErrForbidden):
		if err := db.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM spaces WHERE id = $1`, p.spaceID).Scan(&o.archived); err != nil {
			return Opened{}, err
		}
	default:
		return Opened{}, err
	}
	return o, nil
}

func (o Opened) canEdit() bool { return o.space != nil && o.space.Role.Allows(authz.EditContent) }

func (o Opened) requireEdit() error {
	if o.space == nil {
		return identity.ErrNotFound
	}
	return o.space.Require(authz.EditContent)
}

func (o Opened) voting(q Question) bool {
	return o.State == Open && !o.archived && !q.Revealed && (o.Pace == Self || q.Current)
}

// View returns the poll with its questions and results, for those who can
// see its space.
func (o Opened) View(ctx context.Context, db identity.DB) (View, error) {
	return o.view(ctx, db, o.canEdit())
}

// Participate returns the poll as a participant sees it, also for editors:
// nothing before it starts, then the current question of a live poll or
// every question of a self-paced one, and every question once it is closed.
func (o Opened) Participate(ctx context.Context, db identity.DB) (View, error) {
	v, err := o.view(ctx, db, false)
	if err != nil {
		return v, err
	}
	if o.space == nil {
		// Someone from outside the space learns nothing about it.
		v.SpaceKey, v.CreatedBy = "", nil
	}
	v.Questions = slices.DeleteFunc(v.Questions, func(q Question) bool {
		return o.State == Draft || (o.State == Open && o.Pace == Live && !q.Current)
	})
	return v, nil
}

func (o Opened) view(ctx context.Context, db identity.DB, editor bool) (View, error) {
	m, err := risks.GetMatrix(ctx, db)
	if err != nil {
		return View{}, err
	}
	qs, err := o.questions(ctx, db)
	if err != nil {
		return View{}, err
	}
	rows, err := db.Query(ctx, `SELECT v.question_id, u.id, u.display_name, u.email, v.answer
		FROM poll_votes v JOIN poll_questions q ON q.id = v.question_id JOIN users u ON u.id = v.user_id WHERE q.poll_id = $1`, o.ID)
	if err != nil {
		return View{}, err
	}
	votes, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (vote, error) {
		var v vote
		if err := r.Scan(&v.questionID, &v.user.ID, &v.user.DisplayName, &v.user.Email, &v.raw); err != nil {
			return v, err
		}
		return v, json.Unmarshal(v.raw, &v.answer)
	})
	if err != nil {
		return View{}, err
	}
	by := map[string][]vote{}
	for _, v := range votes {
		by[v.questionID] = append(by[v.questionID], v)
	}
	for i := range qs {
		q := &qs[i]
		mine := by[q.ID]
		q.Votes = len(mine)
		q.Voting = o.voting(*q)
		for _, v := range mine {
			if v.user.ID == o.c.p.User.ID {
				q.MyAnswer = &v.answer
			}
		}
		if editor || q.Revealed || o.State == Closed {
			q.Results = q.tally(mine, m.Size(), editor && !o.Anonymous)
		}
	}
	return View{Poll: o.Poll, CanEdit: o.canEdit(), Questions: qs}, nil
}

// questions loads the poll's questions, without votes. Risk keys are left
// out for callers who may not see the risk.
func (o Opened) questions(ctx context.Context, db identity.DB) ([]Question, error) {
	vis, args := o.c.items.Visible(items.Scope{ArgOffset: 1, IncludeArchived: true})
	rows, err := db.Query(ctx, `
		SELECT q.id, q.type, q.prompt, q.description, q.options, q.max_choices, q.scale_max, q.risk_item_id, q.residual, q.is_current, q.revealed,
			q.applied_likelihood, q.applied_impact, q.applied_at,
			coalesce((SELECT s.key || '-' || i.number FROM items i JOIN spaces s ON s.id = i.space_id WHERE i.id = q.risk_item_id AND `+vis+`), '')
		FROM poll_questions q WHERE q.poll_id = $1 ORDER BY q.position, q.id`, append([]any{o.ID}, args...)...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Question, error) {
		var q Question
		var ref RiskRef
		err := r.Scan(&q.ID, &q.Type, &q.Prompt, &q.Description, &q.Options, &q.MaxChoices, &q.ScaleMax, &q.riskItemID, &q.Residual, &q.Current, &q.Revealed,
			&ref.Likelihood, &ref.Impact, &ref.AppliedAt, &ref.Key)
		if q.Type == Risk {
			q.Risk = &ref
		}
		return q, err
	})
	if list == nil {
		list = []Question{}
	}
	return list, err
}

// Input sets a poll's attributes. Nil fields stay as they are.
type Input struct {
	Title       *string `json:"title"`
	Description *string `json:"description"`
	Pace        *string `json:"pace"`
	Access      *string `json:"access"`
	Anonymous   *bool   `json:"anonymous"`
}

func (in Input) apply(p *Poll) error {
	if in.Title != nil {
		p.Title = strings.TrimSpace(*in.Title)
	}
	if n := utf8.RuneCountInString(p.Title); n == 0 || n > 200 {
		return invalid("title must be 1 to 200 characters")
	}
	if in.Description != nil {
		p.Description = strings.TrimSpace(*in.Description)
	}
	if utf8.RuneCountInString(p.Description) > 2000 {
		return invalid("description is at most 2000 characters")
	}
	if in.Pace != nil {
		p.Pace = *in.Pace
	}
	if p.Pace != Live && p.Pace != Self {
		return invalid("pace must be live or self")
	}
	if in.Access != nil {
		p.Access = *in.Access
	}
	if p.Access != AccessSpace && p.Access != AccessSignedIn {
		return invalid("access must be space or signed_in")
	}
	if in.Anonymous != nil {
		p.Anonymous = *in.Anonymous
	}
	return nil
}

func auditView(p Poll) map[string]any {
	return map[string]any{"title": p.Title, "description": p.Description, "state": p.State, "pace": p.Pace, "access": p.Access, "anonymous": p.Anonymous}
}

func (o Opened) record(ctx context.Context, db identity.DB, action string, before, after any) error {
	return audit.Record(ctx, db, audit.Entry{Action: action, ObjectType: "poll", ObjectID: o.ID, SpaceID: &o.spaceID, Before: before, After: after})
}

// newCode returns eight random digits, easy to type on a phone.
func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(90_000_000))
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(n.Int64()+10_000_000, 10), nil
}

// Create makes a draft poll in a space the caller may edit.
func (c *Caller) Create(ctx context.Context, tx pgx.Tx, s spaces.Opened, in Input) (Opened, error) {
	if err := s.Require(authz.EditContent); err != nil {
		return Opened{}, err
	}
	p := Poll{Pace: Live, Access: AccessSpace, Anonymous: true}
	if err := in.apply(&p); err != nil {
		return Opened{}, err
	}
	var id string
	for try := 0; ; try++ {
		code, err := newCode()
		if err != nil {
			return Opened{}, err
		}
		err = tx.QueryRow(ctx, `INSERT INTO polls (space_id, title, description, code, pace, access, anonymous, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (code) DO NOTHING RETURNING id`,
			s.ID, p.Title, p.Description, code, p.Pace, p.Access, p.Anonymous, c.p.User.ID).Scan(&id)
		if err == nil {
			break
		}
		if !errors.Is(err, pgx.ErrNoRows) || try == 5 {
			return Opened{}, err
		}
	}
	o, err := c.Open(ctx, tx, id)
	if err != nil {
		return Opened{}, err
	}
	return o, o.record(ctx, tx, "poll.create", nil, auditView(o.Poll))
}

// lock takes the poll's row, so that changes to it and its questions and
// votes on it wait for each other, and returns it as it is now.
func (o Opened) lock(ctx context.Context, tx pgx.Tx, mode string) (Opened, error) {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM polls WHERE id = $1 FOR `+mode, o.ID); err != nil {
		return o, err
	}
	return o.c.open(ctx, tx, `p.id = $1`, o.ID)
}

func (o Opened) lockEdit(ctx context.Context, tx pgx.Tx) (Opened, error) {
	if err := o.requireEdit(); err != nil {
		return o, err
	}
	o, err := o.lock(ctx, tx, "UPDATE")
	if err != nil {
		return o, err
	}
	return o, o.requireEdit()
}

// Update changes the poll. Whether it is anonymous is fixed once someone
// has answered, because they were told so when they did.
func (o Opened) Update(ctx context.Context, tx pgx.Tx, in Input) error {
	o, err := o.lockEdit(ctx, tx)
	if err != nil {
		return err
	}
	p := o.Poll
	if err := in.apply(&p); err != nil {
		return err
	}
	if p.Anonymous != o.Anonymous && o.Participants > 0 {
		return invalid("people have already answered; clear their answers before changing whether the poll is anonymous")
	}
	if _, err := tx.Exec(ctx, `UPDATE polls SET title = $2, description = $3, pace = $4, access = $5, anonymous = $6, updated_at = now() WHERE id = $1`,
		o.ID, p.Title, p.Description, p.Pace, p.Access, p.Anonymous); err != nil {
		return err
	}
	if p.Pace == Live && o.State == Open {
		if err := o.ensureCurrent(ctx, tx); err != nil {
			return err
		}
	}
	return o.record(ctx, tx, "poll.update", auditView(o.Poll), auditView(p))
}

// ensureCurrent puts the poll on its first question if it is on none.
func (o Opened) ensureCurrent(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `UPDATE poll_questions SET is_current = true
		WHERE id = (SELECT id FROM poll_questions WHERE poll_id = $1 ORDER BY position, id LIMIT 1)
			AND NOT EXISTS (SELECT 1 FROM poll_questions WHERE poll_id = $1 AND is_current)`, o.ID)
	return err
}

// SetState opens the poll for answers, or closes it.
func (o Opened) SetState(ctx context.Context, tx pgx.Tx, state string) error {
	o, err := o.lockEdit(ctx, tx)
	if err != nil {
		return err
	}
	if state != Open && state != Closed {
		return invalid("state must be open or closed")
	}
	if state == o.State {
		return nil
	}
	if state == Closed && o.State == Draft {
		return invalid("the poll has not started")
	}
	if state == Open {
		if o.QuestionCount == 0 {
			return invalid("add a question before starting the poll")
		}
		if err := o.ensureCurrent(ctx, tx); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE polls SET state = $2, updated_at = now(),
			opened_at = CASE WHEN $2 = 'open' THEN coalesce(opened_at, now()) ELSE opened_at END,
			closed_at = CASE WHEN $2 = 'closed' THEN now() END WHERE id = $1`, o.ID, state); err != nil {
		return err
	}
	after := o.Poll
	after.State = state
	return o.record(ctx, tx, "poll."+map[string]string{Open: "open", Closed: "close"}[state], auditView(o.Poll), auditView(after))
}

// Delete removes the poll with its questions and answers.
func (o Opened) Delete(ctx context.Context, tx pgx.Tx) error {
	o, err := o.lockEdit(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM polls WHERE id = $1`, o.ID); err != nil {
		return err
	}
	return o.record(ctx, tx, "poll.delete", auditView(o.Poll), nil)
}
