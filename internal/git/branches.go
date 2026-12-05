package git

import (
	"sort"
	"time"
)

// branchItem is the shared Git branch/ref model used by branch and switch.
// ref is the name passed back to Git; name is the user-facing local name.
// For a remote branch, ref may be "origin/feature/x" while name is
// "feature/x".
type branchItem struct {
	ref, name, kind string
	date            time.Time
	current         bool
}

// latestBranchDate returns the newest commit date in a branch list.
func latestBranchDate(branches []branchItem) time.Time {
	var latest time.Time
	for _, branch := range branches {
		if branch.date.After(latest) {
			latest = branch.date
		}
	}
	return latest
}

// sortBranchItems orders branches newest-first while keeping equal dates
// stable, matching the ordering used by both branch and switch.
func sortBranchItems(branches []branchItem) {
	sort.SliceStable(branches, func(i, j int) bool {
		return branches[i].date.After(branches[j].date)
	})
}
