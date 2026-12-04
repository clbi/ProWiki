package controls

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/clbi/prowiki/internal/identity"
)

func TestParseYAML(t *testing.T) {
	f, err := ParseYAML([]byte("key: policy\nname: Internal policy\nrequirements:\n  - {ref: P1, title: Passwords}\n  - {ref: P2, title: Backups, section: Ops}\n"))
	if err != nil || f.Key != "policy" || len(f.Requirements) != 2 || f.Requirements[1].Section != "Ops" {
		t.Fatalf("parse: %+v %v", f, err)
	}
	for name, in := range map[string]string{
		"bad key":       "key: Bad Key\nname: x\nrequirements: [{ref: a, title: b}]",
		"duplicate ref": "key: dup\nname: x\nrequirements: [{ref: a, title: b}, {ref: a, title: c}]",
		"no title":      "key: empty\nname: x\nrequirements: [{ref: a}]",
		"unknown field": "key: extra\nname: x\ncolour: red\nrequirements: [{ref: a, title: b}]",
		"none":          "key: none\nname: x\n",
	} {
		if _, err := ParseYAML([]byte(in)); !errors.Is(err, identity.ErrInvalid) {
			t.Errorf("%s: want invalid, got %v", name, err)
		}
	}
}

func TestParseCSV(t *testing.T) {
	data := "\xef\xbb\xbfRef,Title,Section\nA1,\"Access, reviewed\",Access\n\nA2,Logging,\n"
	f, err := ParseCSV([]byte(data), File{Key: "soc2", Name: "SOC 2"})
	if err != nil || len(f.Requirements) != 2 || f.Requirements[0].Title != "Access, reviewed" || f.Requirements[0].Section != "Access" {
		t.Fatalf("csv: %+v %v", f, err)
	}
	if _, err := ParseCSV([]byte("id,name\n1,x\n"), File{Key: "soc2", Name: "SOC 2"}); err == nil || !strings.Contains(err.Error(), "ref") {
		t.Fatalf("missing columns: %v", err)
	}
}

func TestLibrary(t *testing.T) {
	lib, err := Library()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"iso27001-2022": 93, "iso27701-2019": 49, "gdpr": 45, "nis2": 22}
	for _, e := range lib {
		if n, ok := want[e.Key]; !ok || n != e.RequirementCount {
			t.Errorf("%s: %d requirements", e.Key, e.RequirementCount)
		}
		delete(want, e.Key)
	}
	if len(want) != 0 {
		t.Errorf("missing %v", want)
	}
	if _, err := LibraryFile("../x"); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("path traversal: %v", err)
	}
}

func TestCoverage(t *testing.T) {
	working := map[string]bool{"a": true}
	cases := []struct {
		applicable bool
		controls   []ControlRef
		want       string
	}{
		{false, nil, CoverageNotApplicable},
		{true, nil, CoverageGap},
		{true, []ControlRef{{ID: "b", Status: "not_applicable"}}, CoverageGap},
		{true, []ControlRef{{ID: "b", Status: "planned"}}, CoveragePartial},
		{true, []ControlRef{{ID: "b", Status: "planned"}, {ID: "a", Status: "implemented"}}, CoverageCovered},
	}
	for i, c := range cases {
		if got := coverageOf(c.applicable, c.controls, working); got != c.want {
			t.Errorf("%d: %s, want %s", i, got, c.want)
		}
	}
}

func TestSoACSV(t *testing.T) {
	var buf bytes.Buffer
	rows := []SoARow{{Requirement: Requirement{Ref: "A.5.1", Title: "=cmd"}, Applicable: false, Justification: "No", Coverage: CoverageNotApplicable,
		Controls: []ControlRef{{Ref: "C1", Title: "Policy", Status: "in_progress"}}}}
	if err := WriteSoACSV(&buf, rows); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); !strings.Contains(got, "A.5.1,'=cmd,,No,No,not applicable,C1 Policy (in progress)") {
		t.Fatalf("csv: %q", got)
	}
}
