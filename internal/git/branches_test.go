package git

import (
	"slices"
	"testing"
	"time"
)

func TestSortBranchItemsAndLatestBranchDate(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	branches := []BranchItem{
		{Name: "old", Date: day(1)},
		{Name: "tie-first", Date: day(5)},
		{Name: "newest", Date: day(9)},
		{Name: "tie-second", Date: day(5)},
	}

	if got := LatestBranchDate(branches); !got.Equal(day(9)) {
		t.Errorf("LatestBranchDate() = %v, want %v", got, day(9))
	}
	if got := LatestBranchDate(nil); !got.IsZero() {
		t.Errorf("LatestBranchDate(nil) = %v, want the zero time", got)
	}

	SortBranchItems(branches)
	var names []string
	for _, b := range branches {
		names = append(names, b.Name)
	}
	// newest first; branches with the same date keep their order
	if want := []string{"newest", "tie-first", "tie-second", "old"}; !slices.Equal(names, want) {
		t.Errorf("SortBranchItems() order = %v, want %v", names, want)
	}
}
