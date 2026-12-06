package git

import (
	"sort"
	"time"
)

// branchItem is the shared Git branch/ref model used by branch and switch.
// ref is the name passed back to Git; name is the user-facing local name.
// For a remote branch, ref may be "origin/feature/x" while name is
// "feature/x".
type BranchItem struct {
	Ref, Name, Kind string
	Date            time.Time
	Current         bool
}

// latestBranchDate returns the newest commit date in a branch list.
func LatestBranchDate(branches []BranchItem) time.Time {
	var latest time.Time
	for _, branch := range branches {
		if branch.Date.After(latest) {
			latest = branch.Date
		}
	}
	return latest
}

// sortBranchItems orders branches newest-first while keeping equal Dates
// stable, matching the ordering used by both branch and switch.
func SortBranchItems(branches []BranchItem) {
	sort.SliceStable(branches, func(i, j int) bool {
		return branches[i].Date.After(branches[j].Date)
	})
}
