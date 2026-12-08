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

func TestEntraEmailVerified(t *testing.T) {
	iss := "https://login.microsoftonline.com/tenant/v2.0"
	for _, c := range []struct {
		name  string
		raw   map[string]any
		trust bool
		want  bool
	}{
		{"member, trusted", map[string]any{"iss": iss, "email": "a@example.com"}, true, true},
		{"member, not trusted", map[string]any{"iss": iss, "email": "a@example.com"}, false, false},
		{"xms_edov true wins over trust off", map[string]any{"iss": iss, "xms_edov": true}, false, true},
		{"xms_edov false wins over trust on", map[string]any{"iss": iss, "xms_edov": false}, true, false},
		{"xms_edov as string", map[string]any{"iss": iss, "xms_edov": "1"}, false, true},
		{"guest by idp", map[string]any{"iss": iss, "idp": "https://sts.windows.net/other/"}, true, false},
		{"microsoft account", map[string]any{"iss": iss, "idp": "live.com"}, true, false},
		{"guest by acct", map[string]any{"iss": iss, "acct": float64(1)}, true, false},
		{"guest by upn", map[string]any{"iss": iss, "upn": "bob_example.com#EXT#@tenant.onmicrosoft.com"}, true, false},
		{"guest with verified domain", map[string]any{"iss": iss, "idp": "live.com", "xms_edov": true}, true, true},
	} {
		if got := entraEmailVerified(c.raw, c.trust); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
