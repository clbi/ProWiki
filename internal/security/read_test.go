package security

import (
	"errors"
	"net/url"
	"testing"
)

func TestParseFilter(t *testing.T) {
	f, err := ParseFilter(url.Values{"category": {"attack"}, "severity": {"medium"}, "q": {" probe "}, "before": {"42"}, "limit": {"10"},
		"from": {"2026-12-01T00:00:00Z"}})
	if err != nil {
		t.Fatal(err)
	}
	if f.Category != "attack" || f.Severity != "medium" || f.Text != "probe" || f.Before != 42 || f.Limit != 10 || f.From.IsZero() || !f.To.IsZero() {
		t.Fatalf("filter = %+v", f)
	}
	for _, bad := range []url.Values{
		{"category": {"nope"}}, {"severity": {"huge"}}, {"actor": {"x"}}, {"to": {"yesterday"}}, {"before": {"a"}}, {"limit": {"500"}},
	} {
		var qe QueryError
		if _, err := ParseFilter(bad); !errors.As(err, &qe) {
			t.Errorf("ParseFilter(%v) = %v, want QueryError", bad, err)
		}
	}
	if f, _ := ParseFilter(url.Values{}); f.Limit != 50 {
		t.Errorf("default limit = %d", f.Limit)
	}
}
