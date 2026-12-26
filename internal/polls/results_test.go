package polls

import (
	"errors"
	"testing"

	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
)

func TestMedian(t *testing.T) {
	for _, c := range []struct {
		in   []int
		want int
	}{{[]int{3}, 3}, {[]int{5, 1, 2}, 2}, {[]int{2, 3}, 3}, {[]int{2, 4}, 3}, {[]int{1, 1, 5, 5}, 3}} {
		if got := median(c.in); got != c.want {
			t.Errorf("median(%v) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestClean(t *testing.T) {
	ab := []Option{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	choice := Question{Type: Choice, Options: ab, MaxChoices: 2}
	rating := Question{Type: Rating, Options: ab, ScaleMax: 5}
	for name, c := range map[string]struct {
		q  Question
		a  Answer
		ok bool
	}{
		"one option":           {choice, Answer{Options: []string{"b"}}, true},
		"too many options":     {choice, Answer{Options: []string{"a", "b", "c"}}, false},
		"same option twice":    {choice, Answer{Options: []string{"a", "a"}}, false},
		"unknown option":       {choice, Answer{Options: []string{"x"}}, false},
		"nothing picked":       {choice, Answer{}, false},
		"some rated":           {rating, Answer{Ratings: map[string]int{"a": 5}}, true},
		"rating off the scale": {rating, Answer{Ratings: map[string]int{"a": 6}}, false},
		"unknown rated":        {rating, Answer{Ratings: map[string]int{"x": 1}}, false},
		"risk":                 {Question{Type: Risk}, Answer{Likelihood: 5, Impact: 1}, true},
		"risk off the matrix":  {Question{Type: Risk}, Answer{Likelihood: 6, Impact: 1}, false},
		"text":                 {Question{Type: Text}, Answer{Text: " hi "}, true},
		"blank text":           {Question{Type: Text}, Answer{Text: "  "}, false},
	} {
		_, err := c.q.clean(c.a, 5)
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, identity.ErrInvalid)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTally(t *testing.T) {
	user := func(n string) items.UserRef { return items.UserRef{ID: n, DisplayName: n} }
	q := Question{Type: Risk}
	votes := []vote{
		{user: user("b"), answer: Answer{Likelihood: 2, Impact: 4}},
		{user: user("a"), answer: Answer{Likelihood: 4, Impact: 4}},
		{user: user("c"), answer: Answer{Likelihood: 6, Impact: 6}}, // from a larger matrix
	}
	r := q.tally(votes, 5, true)
	if r.Risk.Likelihood != 3 || r.Risk.Impact != 4 || r.Risk.AverageLikelihood != 3 || r.Risk.Cells[1][3] != 1 || r.Risk.Cells[3][3] != 1 {
		t.Fatalf("risk %+v", r.Risk)
	}
	if len(r.Voters) != 3 || r.Voters[0].User.ID != "a" {
		t.Fatalf("voters %+v", r.Voters)
	}
	if r := q.tally(nil, 5, false); r.Risk != nil || len(r.Voters) != 0 {
		t.Fatalf("no votes: %+v", r)
	}
	r = Question{Type: Rating, ScaleMax: 5, Options: []Option{{ID: "x"}, {ID: "y"}}}.tally(
		[]vote{{answer: Answer{Ratings: map[string]int{"x": 5}}}, {answer: Answer{Ratings: map[string]int{"x": 2}}}}, 5, false)
	if *r.Options[0].Average != 3.5 || r.Options[0].Counts[4] != 1 || r.Options[1].Average != nil {
		t.Fatalf("rating %+v", r.Options)
	}
}
