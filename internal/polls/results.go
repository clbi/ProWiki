package polls

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
)

// Answer is one participant's answer to a question. Which fields are set
// follows from the type of the question.
type Answer struct {
	Options    []string       `json:"options,omitempty"`
	Ratings    map[string]int `json:"ratings,omitempty"`
	Likelihood int            `json:"likelihood,omitempty"`
	Impact     int            `json:"impact,omitempty"`
	Text       string         `json:"text,omitempty"`
}

// clean checks an answer against its question and drops fields that do not
// belong to its type. size is the size of the risk matrix.
func (q Question) clean(a Answer, size int) (Answer, error) {
	bad := func(msg string) (Answer, error) { return Answer{}, fmt.Errorf("%w: %s", identity.ErrInvalid, msg) }
	switch q.Type {
	case Choice:
		var picked []string
		for _, o := range q.Options {
			if slices.Contains(a.Options, o.ID) {
				picked = append(picked, o.ID)
			}
		}
		if len(picked) == 0 || len(picked) != len(a.Options) {
			return bad("pick from the options of the question")
		}
		if len(picked) > q.MaxChoices {
			return bad(fmt.Sprintf("pick at most %d", q.MaxChoices))
		}
		return Answer{Options: picked}, nil
	case Rating:
		if len(a.Ratings) == 0 {
			return bad("rate at least one option")
		}
		for id, n := range a.Ratings {
			if !slices.ContainsFunc(q.Options, func(o Option) bool { return o.ID == id }) {
				return bad("rate the options of the question")
			}
			if n < 1 || n > q.ScaleMax {
				return bad(fmt.Sprintf("ratings are 1 to %d", q.ScaleMax))
			}
		}
		return Answer{Ratings: a.Ratings}, nil
	case Risk:
		if a.Likelihood < 1 || a.Likelihood > size || a.Impact < 1 || a.Impact > size {
			return bad(fmt.Sprintf("likelihood and impact are 1 to %d", size))
		}
		return Answer{Likelihood: a.Likelihood, Impact: a.Impact}, nil
	default:
		t := strings.TrimSpace(a.Text)
		if t == "" || utf8.RuneCountInString(t) > MaxText {
			return bad(fmt.Sprintf("write 1 to %d characters", MaxText))
		}
		return Answer{Text: t}, nil
	}
}

// Results sums up the answers to a question.
type Results struct {
	// Options has the result per option of choice and rating questions, in
	// the order of the question.
	Options []OptionResult `json:"options"`
	// Risk is set for risk questions with at least one answer.
	Risk *RiskResult `json:"risk"`
	// Texts are the free text answers, in alphabetical order so that they
	// do not tell who answered when.
	Texts []string `json:"texts"`
	// Voters says who answered what. It is only filled in for editors, and
	// never in anonymous polls.
	Voters []Voter `json:"voters"`
}

// OptionResult is how one option did.
type OptionResult struct {
	ID string `json:"id"`
	// Votes is how many picked or rated the option.
	Votes int `json:"votes"`
	// Average and Counts (per rating, from 1) are for rating questions.
	Average *float64 `json:"average"`
	Counts  []int    `json:"counts"`
}

// RiskResult is where participants placed a risk on the matrix.
type RiskResult struct {
	// Cells counts answers per [likelihood-1][impact-1].
	Cells             [][]int `json:"cells"`
	AverageLikelihood float64 `json:"averageLikelihood"`
	AverageImpact     float64 `json:"averageImpact"`
	// Likelihood and Impact are the medians, the score suggested for the
	// risk. Between two steps the higher one is taken.
	Likelihood int `json:"likelihood"`
	Impact     int `json:"impact"`
}

// Voter is a participant and their answer.
type Voter struct {
	User   items.UserRef `json:"user"`
	Answer Answer        `json:"answer"`
}

type vote struct {
	questionID string
	user       items.UserRef
	raw        json.RawMessage
	answer     Answer
}

// median returns the middle value; of two middle values, their mean
// rounded up.
func median(v []int) int {
	v = slices.Sorted(slices.Values(v))
	n := len(v)
	if n%2 == 1 {
		return v[n/2]
	}
	return (v[n/2-1] + v[n/2] + 1) / 2
}

func average(v []int) float64 {
	sum := 0
	for _, x := range v {
		sum += x
	}
	return float64(sum) / float64(len(v))
}

// tally sums up votes on q. size is the size of the risk matrix.
func (q Question) tally(votes []vote, size int, names bool) *Results {
	r := &Results{Options: []OptionResult{}, Texts: []string{}, Voters: []Voter{}}
	if names {
		for _, v := range votes {
			r.Voters = append(r.Voters, Voter{User: v.user, Answer: v.answer})
		}
		slices.SortFunc(r.Voters, func(a, b Voter) int { return cmp.Compare(a.User.DisplayName, b.User.DisplayName) })
	}
	switch q.Type {
	case Choice, Rating:
		for _, o := range q.Options {
			x := OptionResult{ID: o.ID, Counts: []int{}}
			var rated []int
			if q.Type == Rating {
				x.Counts = make([]int, q.ScaleMax)
			}
			for _, v := range votes {
				if q.Type == Choice && slices.Contains(v.answer.Options, o.ID) {
					x.Votes++
				}
				if n := v.answer.Ratings[o.ID]; q.Type == Rating && n >= 1 && n <= q.ScaleMax {
					x.Votes++
					x.Counts[n-1]++
					rated = append(rated, n)
				}
			}
			if len(rated) > 0 {
				avg := average(rated)
				x.Average = &avg
			}
			r.Options = append(r.Options, x)
		}
	case Risk:
		cells := make([][]int, size)
		for i := range cells {
			cells[i] = make([]int, size)
		}
		var ls, is []int
		for _, v := range votes {
			l, i := v.answer.Likelihood, v.answer.Impact
			// The matrix may have shrunk since the vote.
			if l < 1 || l > size || i < 1 || i > size {
				continue
			}
			cells[l-1][i-1]++
			ls, is = append(ls, l), append(is, i)
		}
		if len(ls) > 0 {
			r.Risk = &RiskResult{Cells: cells, AverageLikelihood: average(ls), AverageImpact: average(is), Likelihood: median(ls), Impact: median(is)}
		}
	case Text:
		for _, v := range votes {
			r.Texts = append(r.Texts, v.answer.Text)
		}
		slices.SortFunc(r.Texts, func(a, b string) int { return cmp.Compare(strings.ToLower(a), strings.ToLower(b)) })
	}
	return r
}
