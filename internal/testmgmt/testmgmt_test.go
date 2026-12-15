package testmgmt

import (
	"testing"

	"github.com/clbi/prowiki/internal/query"
)

func TestDerive(t *testing.T) {
	r := func(statuses ...string) []StepResult {
		out := make([]StepResult, len(statuses))
		for i, s := range statuses {
			out[i] = StepResult{Status: s}
		}
		return out
	}
	for _, c := range []struct {
		steps []StepResult
		want  string
	}{
		{nil, NotExecuted},
		{r(NotExecuted, NotExecuted), NotExecuted},
		{r(Pass, NotExecuted), InProgress},
		{r(Pass, Pass), Pass},
		{r(Pass, Blocked, NotExecuted), Blocked},
		{r(Blocked, Fail), Fail},
		{r(InProgress), InProgress},
	} {
		if got := Derive(c.steps); got != c.want {
			t.Errorf("Derive(%v) = %s, want %s", c.steps, got, c.want)
		}
	}
}

// The start page's register macro is a valid query.
func TestStartPageQuery(t *testing.T) {
	if _, err := query.Compile("type = test-cycle AND statusCategory != done", query.Env{}); err != nil {
		t.Fatal(err)
	}
}
