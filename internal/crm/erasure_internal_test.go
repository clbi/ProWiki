package crm

import "testing"

func TestScrubber(t *testing.T) {
	s := newScrubber("Lena  Ek", "lena@nordic.example", "+46 70-123 45 67")
	cases := map[string]string{
		"Call Lena Ek tomorrow":                  "Call [erased] tomorrow",
		"lena ek said yes; LENA\nEK again":       "[erased] said yes; [erased] again",
		"Mail lena@nordic.example now":           "Mail [erased] now",
		"Phone 070 123 45 67 or +46701234567":    "Phone 070 123 45 67 or [erased]",
		"Ring +46 (70) 123-45-67.":               "Ring [erased].",
		"Helena Eklund is someone else":          "Helena Eklund is someone else",
		"Lena Ek, Lena Ek":                       "[erased], [erased]",
		"Nothing here":                           "Nothing here",
		"Ticket 4670123456789 is not the number": "Ticket 4670123456789 is not the number",
	}
	for in, want := range cases {
		if got := s.scrub(in); got != want {
			t.Errorf("scrub(%q) = %q, want %q", in, got, want)
		}
	}
	// A short phone number is not matched on its own: too many false hits.
	if got := newScrubber("Bo", "", "1234").scrub("Bo has 1234 items"); got != "[erased] has 1234 items" {
		t.Errorf("short phone: %q", got)
	}
}

func TestRedactJSON(t *testing.T) {
	s := newScrubber("Lena Ek", "lena@nordic.example", "")
	const id = "11111111-1111-1111-1111-111111111111"
	out, changed := redactJSON([]byte(`{"title":"Deal for Lena Ek","value":5,"contact":{"id":"`+id+`","name":"L. Ek"},"other":{"id":"x","name":"Kim"}}`), s, id, false)
	if !changed || string(out) != `{"contact":{"id":"`+id+`","name":"[erased]"},"other":{"id":"x","name":"Kim"},"title":"Deal for [erased]","value":5}` {
		t.Fatalf("redact: %v %s", changed, out)
	}
	if _, changed := redactJSON([]byte(`{"title":"Unrelated"}`), s, id, false); changed {
		t.Fatal("unrelated value changed")
	}
	if out, changed := redactJSON([]byte(`{"name":"Lena Ek"}`), s, id, true); !changed || string(out) != `{"erased":true}` {
		t.Fatalf("whole: %s", out)
	}
	if _, changed := redactJSON([]byte(`{"erased": true}`), s, id, true); changed {
		t.Fatal("already erased changed again")
	}
	if _, changed := redactJSON(nil, s, id, true); changed {
		t.Fatal("empty value changed")
	}
}
