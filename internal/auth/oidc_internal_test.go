package auth

import (
	"errors"
	"slices"
	"testing"
)

func TestStringsAt(t *testing.T) {
	raw := map[string]any{
		"groups":       []any{"a", "b", 3},
		"single":       "x",
		"realm_access": map[string]any{"roles": []any{"admin"}},
	}
	cases := map[string][]string{
		"groups":             {"a", "b"},
		"single":             {"x"},
		"realm_access.roles": {"admin"},
		"missing":            nil,
		"single.deeper":      nil,
	}
	for path, want := range cases {
		got, err := stringsAt(raw, path)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v %v", path, got, err)
		}
	}
	if _, err := stringsAt(map[string]any{"_claim_names": map[string]any{"groups": "src1"}}, "groups"); !errors.Is(err, errGroupOverage) {
		t.Errorf("overage not detected: %v", err)
	}
}

func TestEmailVerified(t *testing.T) {
	for _, c := range []struct {
		claim any
		trust bool
		want  bool
	}{
		{true, false, true},
		{"true", false, true},
		{false, true, false},
		{"false", true, false},
		{nil, true, true},
		{nil, false, false},
		{1.0, true, false},
	} {
		if got := emailVerified(c.claim, c.trust); got != c.want {
			t.Errorf("emailVerified(%v, %v) = %v, want %v", c.claim, c.trust, got, c.want)
		}
	}
}
