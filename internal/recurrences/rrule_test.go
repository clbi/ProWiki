package recurrences

import (
	"strings"
	"testing"
	"time"
)

func d(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func dates(ts []time.Time) string {
	s := make([]string, len(ts))
	for i, t := range ts {
		s[i] = t.Format(time.DateOnly)
	}
	return strings.Join(s, " ")
}

func TestRules(t *testing.T) {
	cases := []struct {
		rule, start, from, to, want string
	}{
		{"FREQ=YEARLY;BYMONTH=3;BYDAY=1MO", "2026-01-01", "2026-01-01", "2028-12-31", "2026-03-02 2027-03-01 2028-03-06"},
		{"FREQ=MONTHLY;INTERVAL=3;BYDAY=1MO", "2026-01-01", "2026-01-01", "2026-12-31", "2026-01-05 2026-04-06 2026-07-06 2026-10-05"},
		{"FREQ=MONTHLY;BYMONTHDAY=-1", "2026-01-15", "2026-01-01", "2026-04-30", "2026-01-31 2026-02-28 2026-03-31 2026-04-30"},
		{"FREQ=MONTHLY;BYDAY=-1FR", "2026-01-01", "2026-01-01", "2026-03-31", "2026-01-30 2026-02-27 2026-03-27"},
		{"FREQ=WEEKLY;INTERVAL=2;BYDAY=TU,TH", "2026-01-05", "2026-01-05", "2026-01-31", "2026-01-06 2026-01-08 2026-01-20 2026-01-22"},
		{"FREQ=WEEKLY", "2026-01-07", "2026-01-01", "2026-01-21", "2026-01-07 2026-01-14 2026-01-21"},
		{"FREQ=YEARLY", "2024-02-29", "2024-01-01", "2029-01-01", "2024-02-29 2028-02-29"},
		{"FREQ=YEARLY;BYMONTH=6,12;BYMONTHDAY=15", "2026-01-01", "2026-01-01", "2026-12-31", "2026-06-15 2026-12-15"},
		{"FREQ=MONTHLY;INTERVAL=6", "2025-03-10", "2026-01-01", "2027-12-31", "2026-03-10 2026-09-10 2027-03-10 2027-09-10"},
		{"FREQ=DAILY;INTERVAL=10;COUNT=3", "2026-01-01", "2026-01-15", "2026-12-31", "2026-01-21"},
		{"FREQ=MONTHLY;UNTIL=20260320", "2026-01-20", "2026-01-01", "2026-12-31", "2026-01-20 2026-02-20 2026-03-20"},
		{"FREQ=YEARLY;BYDAY=-1MO", "2026-01-01", "2026-01-01", "2027-12-31", "2026-12-28 2027-12-27"},
		{"FREQ=YEARLY;BYMONTH=1", "2015-01-10", "2026-01-01", "2027-12-31", "2026-01-10 2027-01-10"},
	}
	for _, c := range cases {
		r, err := ParseRule(c.rule)
		if err != nil {
			t.Fatalf("%s: %v", c.rule, err)
		}
		if got := dates(r.Between(d(c.start), d(c.from), d(c.to), 100)); got != c.want {
			t.Errorf("%s from %s: got %s, want %s", c.rule, c.start, got, c.want)
		}
		if r2, err := ParseRule(r.String()); err != nil || r2.String() != r.String() {
			t.Errorf("round trip %s: %s %v", c.rule, r.String(), err)
		}
	}
	r, _ := ParseRule("RRULE:freq=yearly;bymonth=3")
	if n, ok := r.Next(d("2026-01-01"), d("2026-04-01")); !ok || n.Format(time.DateOnly) != "2027-03-01" {
		t.Errorf("next: %v %v", n, ok)
	}
	for _, bad := range []string{"", "FREQ=HOURLY", "BYMONTH=3", "FREQ=WEEKLY;BYDAY=1MO", "FREQ=MONTHLY;BYMONTH=13", "FREQ=DAILY;COUNT=2;UNTIL=20270101", "FREQ=DAILY;BYSETPOS=1", "FREQ=DAILY;INTERVAL=0"} {
		if _, err := ParseRule(bad); err == nil {
			t.Errorf("%q: want error", bad)
		}
	}
}

func TestAddMonthsClampsLikePostgres(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse(time.DateOnly, s); return v }
	for _, c := range []struct {
		from string
		n    int
		want string
	}{{"2026-01-31", 1, "2026-02-28"}, {"2028-01-31", 1, "2028-02-29"}, {"2026-03-15", 3, "2026-06-15"}, {"2026-11-30", 3, "2027-02-28"}, {"2026-05-31", 12, "2027-05-31"}} {
		if got := addMonths(d(c.from), c.n).Format(time.DateOnly); got != c.want {
			t.Errorf("addMonths(%s, %d) = %s, want %s", c.from, c.n, got, c.want)
		}
	}
}
