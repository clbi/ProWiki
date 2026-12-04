package scim

import (
	"encoding/json"
	"testing"
)

func TestParseFilter(t *testing.T) {
	for f, want := range map[string][2]string{
		`userName eq "ada@example.com"`:                   {"username", "ada@example.com"},
		`externalId eq "a\"b"`:                            {"externalid", `a"b`},
		`emails[type eq "work"].value eq "x@example.com"`: {`emails[typeeq"work"].value`, "x@example.com"},
		``: {"", ""},
	} {
		a, v, err := parseFilter(f)
		if err != nil || a != want[0] || v != want[1] {
			t.Errorf("%q: %q %q %v", f, a, v, err)
		}
	}
	if _, _, err := parseFilter(`userName sw "a"`); err == nil {
		t.Error("sw accepted")
	}
}

func TestPatchUser(t *testing.T) {
	var req patchRequest
	_ = json.Unmarshal([]byte(`{"Operations":[
		{"op":"replace","value":{"active":"false","displayName":"Ada L"}},
		{"op":"Add","path":"emails[type eq \"work\"].value","value":"ada@new.example"},
		{"op":"Replace","path":"title","value":"Engineer"},
		{"op":"Remove","path":"externalId"}]}`), &req)
	u, err := patchUser(user{Email: "ada@example.com", DisplayName: "Ada", Active: true, ExternalID: "x"}, req)
	if err != nil || u.Active || u.DisplayName != "Ada L" || u.Email != "ada@new.example" || u.ExternalID != "" {
		t.Fatalf("%+v %v", u, err)
	}
	_ = json.Unmarshal([]byte(`{"Operations":[{"op":"Replace","path":"name.givenName","value":"Grace"},{"op":"Replace","path":"name.familyName","value":"Hopper"}]}`), &req)
	if u, _ = patchUser(u, req); u.DisplayName != "Grace Hopper" {
		t.Fatalf("name parts: %q", u.DisplayName)
	}
	_ = json.Unmarshal([]byte(`{"Operations":[{"op":"move","path":"x"}]}`), &req)
	if _, err := patchUser(u, req); err == nil {
		t.Fatal("unknown op accepted")
	}
}
