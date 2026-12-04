package mstemplates

import "testing"

func TestLibrary(t *testing.T) {
	all, err := Library()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Key != "isms" || all[1].Key != "pims" || len(all[0].Includes) != 3 {
		t.Fatalf("library: %+v", all)
	}
	if _, err := Get("nope"); err == nil {
		t.Fatal("unknown template")
	}
	if _, err := Parse([]byte("key: x\nname: X\ntypes:\n- {key: a, name: A, workflow: Missing}\n")); err == nil {
		t.Fatal("unknown workflow accepted")
	}
	if _, err := Parse([]byte("key: x\nname: X\nrecurring:\n- {title: T, type: task, rrule: FREQ=HOURLY}\n")); err == nil {
		t.Fatal("bad rule accepted")
	}
}
