package search

import "testing"

func TestTSQuery(t *testing.T) {
	for in, want := range map[string]string{
		"Pay Swi":             "pay:* & swi:*",
		"  !!  ":              "",
		"ISO 27001 & 'drop'":  "iso:* & 27001:* & drop:*",
		"åtkomst-kontroll":    "åtkomst:* & kontroll:*",
		"a b c d e f g h i j": "a:* & b:* & c:* & d:* & e:* & f:* & g:* & h:*",
		"x:* | y) (z <-> !w)": "x:* & y:* & z:* & w:*",
	} {
		if got := TSQuery(in); got != want {
			t.Errorf("TSQuery(%q) = %q, want %q", in, got, want)
		}
	}
}
