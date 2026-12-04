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
