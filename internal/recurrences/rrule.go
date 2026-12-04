// Package recurrences creates items on a schedule (spec 5.4): recurring
// templates with an iCalendar RRULE, a lead time and an owner. Control
// tests and the annual wheel build on it.
package recurrences

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Rule is the subset of an RFC 5545 RRULE that recurring work needs:
// FREQ (DAILY, WEEKLY, MONTHLY, YEARLY), INTERVAL, BYMONTH, BYMONTHDAY
// (negative counts from the month end), BYDAY (with an ordinal such as 1MO
// or -1FR for MONTHLY and YEARLY), COUNT and UNTIL. Dates are whole days.
type Rule struct {
	Freq       string
	Interval   int
	ByMonth    []int
	ByMonthDay []int
	ByDay      []WeekdayNum
	Count      int
	Until      *time.Time
}

// WeekdayNum is a BYDAY entry: a weekday with an optional ordinal (0 = every).
type WeekdayNum struct {
	N   int
	Day time.Weekday
}

var dayCodes = map[string]time.Weekday{"MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday, "TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday, "SU": time.Sunday}

func intList(v string, lo, hi int, allowNeg bool) ([]int, error) {
	var out []int
	for _, p := range strings.Split(v, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n == 0 || n > hi || (!allowNeg && n < lo) || (allowNeg && n < -hi) {
			return nil, fmt.Errorf("bad value %q", p)
		}
		out = append(out, n)
	}
	return out, nil
}

// ParseRule reads an RRULE such as "FREQ=YEARLY;BYMONTH=3;BYDAY=1MO".
// A leading "RRULE:" is allowed.
func ParseRule(s string) (Rule, error) {
	r := Rule{Interval: 1}
	s = strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(s)), "RRULE:")
	if s == "" {
		return r, fmt.Errorf("the schedule is empty")
	}
	for _, part := range strings.Split(s, ";") {
		k, v, ok := strings.Cut(part, "=")
		if !ok || v == "" {
			return r, fmt.Errorf("bad rule part %q", part)
		}
		var err error
		switch k {
		case "FREQ":
			switch v {
			case "DAILY", "WEEKLY", "MONTHLY", "YEARLY":
				r.Freq = v
			default:
				return r, fmt.Errorf("FREQ must be DAILY, WEEKLY, MONTHLY or YEARLY")
			}
		case "INTERVAL":
			r.Interval, err = strconv.Atoi(v)
			if err != nil || r.Interval < 1 || r.Interval > 1000 {
				return r, fmt.Errorf("INTERVAL must be 1 to 1000")
			}
		case "BYMONTH":
			if r.ByMonth, err = intList(v, 1, 12, false); err != nil {
				return r, fmt.Errorf("BYMONTH: %w", err)
			}
		case "BYMONTHDAY":
			if r.ByMonthDay, err = intList(v, 1, 31, true); err != nil {
				return r, fmt.Errorf("BYMONTHDAY: %w", err)
			}
		case "BYDAY":
			for _, d := range strings.Split(v, ",") {
				d = strings.TrimSpace(d)
				if len(d) < 2 {
					return r, fmt.Errorf("BYDAY: bad value %q", d)
				}
				wd, ok := dayCodes[d[len(d)-2:]]
				if !ok {
					return r, fmt.Errorf("BYDAY: bad weekday %q", d)
				}
				n := 0
				if num := d[:len(d)-2]; num != "" {
					n, err = strconv.Atoi(num)
					if err != nil || n == 0 || n > 53 || n < -53 {
						return r, fmt.Errorf("BYDAY: bad ordinal %q", d)
					}
				}
				r.ByDay = append(r.ByDay, WeekdayNum{N: n, Day: wd})
			}
		case "COUNT":
			r.Count, err = strconv.Atoi(v)
			if err != nil || r.Count < 1 {
				return r, fmt.Errorf("COUNT must be a positive number")
			}
		case "UNTIL":
			t, err := time.Parse("20060102", v[:min(8, len(v))])
			if err != nil {
				return r, fmt.Errorf("UNTIL must be a date like 20271231")
			}
			r.Until = &t
		case "WKST":
			// Weeks start on Monday; other values are accepted and ignored.
		default:
			return r, fmt.Errorf("%s is not supported", k)
		}
	}
	if r.Freq == "" {
		return r, fmt.Errorf("FREQ is required")
	}
	if r.Count > 0 && r.Until != nil {
		return r, fmt.Errorf("use COUNT or UNTIL, not both")
	}
	for _, d := range r.ByDay {
		if d.N != 0 && r.Freq != "MONTHLY" && r.Freq != "YEARLY" {
			return r, fmt.Errorf("numbered BYDAY such as 1MO needs FREQ=MONTHLY or YEARLY")
		}
	}
	return r, nil
}

// String writes the rule back in canonical form.
func (r Rule) String() string {
	parts := []string{"FREQ=" + r.Freq}
	if r.Interval > 1 {
		parts = append(parts, "INTERVAL="+strconv.Itoa(r.Interval))
	}
	join := func(ns []int) string {
		s := make([]string, len(ns))
		for i, n := range ns {
			s[i] = strconv.Itoa(n)
		}
		return strings.Join(s, ",")
	}
	if len(r.ByMonth) > 0 {
		parts = append(parts, "BYMONTH="+join(r.ByMonth))
	}
	if len(r.ByMonthDay) > 0 {
		parts = append(parts, "BYMONTHDAY="+join(r.ByMonthDay))
	}
	if len(r.ByDay) > 0 {
		codes := map[time.Weekday]string{}
		for k, v := range dayCodes {
			codes[v] = k
		}
		s := make([]string, len(r.ByDay))
		for i, d := range r.ByDay {
			s[i] = codes[d.Day]
			if d.N != 0 {
				s[i] = strconv.Itoa(d.N) + s[i]
			}
		}
		parts = append(parts, "BYDAY="+strings.Join(s, ","))
	}
	if r.Count > 0 {
		parts = append(parts, "COUNT="+strconv.Itoa(r.Count))
	}
	if r.Until != nil {
		parts = append(parts, "UNTIL="+r.Until.Format("20060102"))
	}
	return strings.Join(parts, ";")
}

func day(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }

func has(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func daysIn(year int, m time.Month) int { return time.Date(year, m+1, 0, 0, 0, 0, 0, time.UTC).Day() }

// monday returns the Monday of t's week.
func monday(t time.Time) time.Time { return t.AddDate(0, 0, -((int(t.Weekday()) + 6) % 7)) }

// inPeriod reports whether t falls in a period selected by INTERVAL,
// counting periods from start.
func (r Rule) inPeriod(start, t time.Time) bool {
	var n int
	switch r.Freq {
	case "DAILY":
		n = int(t.Sub(start).Hours() / 24)
	case "WEEKLY":
		n = int(monday(t).Sub(monday(start)).Hours() / 24 / 7)
	case "MONTHLY":
		n = (t.Year()-start.Year())*12 + int(t.Month()-start.Month())
	case "YEARLY":
		n = t.Year() - start.Year()
	}
	return n%r.Interval == 0
}

// matchDay reports whether a weekday rule matches t. Ordinals count within
// the month, or within the year for YEARLY rules without BYMONTH.
func (r Rule) matchDay(d WeekdayNum, t time.Time) bool {
	if t.Weekday() != d.Day {
		return false
	}
	if d.N == 0 {
		return true
	}
	if r.Freq == "YEARLY" && len(r.ByMonth) == 0 {
		yday, days := t.YearDay(), time.Date(t.Year(), 12, 31, 0, 0, 0, 0, time.UTC).YearDay()
		if d.N > 0 {
			return (yday-1)/7+1 == d.N
		}
		return (days-yday)/7+1 == -d.N
	}
	if d.N > 0 {
		return (t.Day()-1)/7+1 == d.N
	}
	return (daysIn(t.Year(), t.Month())-t.Day())/7+1 == -d.N
}

// matches reports whether t is an occurrence, ignoring COUNT and UNTIL.
func (r Rule) matches(start, t time.Time) bool {
	if t.Before(start) || !r.inPeriod(start, t) {
		return false
	}
	if len(r.ByMonth) > 0 && !has(r.ByMonth, int(t.Month())) {
		return false
	}
	if len(r.ByMonthDay) > 0 {
		dim := daysIn(t.Year(), t.Month())
		if !has(r.ByMonthDay, t.Day()) && !has(r.ByMonthDay, t.Day()-dim-1) {
			return false
		}
	}
	if len(r.ByDay) > 0 {
		ok := false
		for _, d := range r.ByDay {
			if r.matchDay(d, t) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	// Without day rules an occurrence falls on the start's day of the week,
	// month or year.
	if len(r.ByMonthDay) == 0 && len(r.ByDay) == 0 {
		switch r.Freq {
		case "WEEKLY":
			return t.Weekday() == start.Weekday()
		case "MONTHLY":
			return t.Day() == start.Day()
		case "YEARLY":
			if len(r.ByMonth) == 0 {
				return t.Month() == start.Month() && t.Day() == start.Day()
			}
			return t.Day() == start.Day()
		}
	}
	return true
}

// maxScanDays bounds how far ahead occurrences are searched.
const maxScanDays = 366 * 50

// Between returns the occurrences on or after from and on or before to,
// counting COUNT from start. At most limit dates are returned.
func (r Rule) Between(start, from, to time.Time, limit int) []time.Time {
	start, from, to = day(start), day(from), day(to)
	if r.Until != nil && to.After(*r.Until) {
		to = day(*r.Until)
	}
	// COUNT needs every occurrence from the start; otherwise scan from from.
	scan := start
	if r.Count == 0 && from.After(start) {
		scan = from
	}
	if end := scan.AddDate(0, 0, maxScanDays); to.After(end) {
		to = end
	}
	var out []time.Time
	seen := 0
	for t := scan; !t.After(to); t = t.AddDate(0, 0, 1) {
		if !r.matches(start, t) {
			continue
		}
		seen++
		if r.Count > 0 && seen > r.Count {
			break
		}
		if !t.Before(from) {
			out = append(out, t)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

// Next returns the first occurrence on or after from, if any.
func (r Rule) Next(start, from time.Time) (time.Time, bool) {
	if from.Before(start) {
		from = start
	}
	list := r.Between(start, from, from.AddDate(0, 0, maxScanDays), 1)
	if len(list) == 0 {
		return time.Time{}, false
	}
	return list[0], true
}
