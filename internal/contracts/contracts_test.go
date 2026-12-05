package contracts

import (
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/query"
)

func d(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestTerms(t *testing.T) {
	terms := TermsOf(map[string]any{"end_date": "2027-06-30", "notice_months": 3.0, "auto_renew": true, "renewal_months": 12.0})
	if got := terms.NoticeDeadline().Format(time.DateOnly); got != "2027-03-30" {
		t.Fatalf("deadline %s", got)
	}
	if got := terms.RemindFrom().Format(time.DateOnly); got != "2027-01-29" {
		t.Fatalf("remind from %s", got)
	}
	if _, ok := terms.Renewed(d("2027-06-30")); ok {
		t.Fatal("renewed on the last day")
	}
	if end, ok := terms.Renewed(d("2028-08-01")); !ok || end.Format(time.DateOnly) != "2029-06-30" {
		t.Fatalf("renewed to %s %v", end, ok)
	}
	if TermsOf(map[string]any{}).NoticeDeadline() != nil {
		t.Fatal("deadline without end date")
	}
	if r := TermsOf(map[string]any{"end_date": "2027-06-30", "reminder_days": 0.0}); r.RemindDays != 0 || !r.NoticeDeadline().Equal(d("2027-06-30")) {
		t.Fatalf("terms %+v", r)
	}
}

// The start page lists active contracts with this query.
func TestStartPageQuery(t *testing.T) {
	if _, err := query.Compile("type = contract AND status in (Active, Expiring)", query.Env{Now: time.Now()}); err != nil {
		t.Fatal(err)
	}
}
