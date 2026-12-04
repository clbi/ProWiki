package gitlab

import (
	"slices"
	"testing"
)

func TestFindKeys(t *testing.T) {
	got := FindKeys("PROD", "feature/prod-12-swish", "Fixes PROD-3 and PROD-12", "PRODX-4 PROD-5x PROD-77_wip", "notPROD-9")
	want := []int64{12, 3, 77}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
