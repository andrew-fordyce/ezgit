// conflicts.go - repo queries used when git operations encounter conflicts
package git

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var conflictMarker = regexp.MustCompile(`(?m)^(<<<<<<<|\|\|\|\|\|\|\||=======|>>>>>>>)`)

// CommitLabel describes ref the way git labels the incoming side of a conflict or returns "" when the ref can't be resolved
func CommitLabel(root, ref string) string {
	out, ok := git(root, "log", "-1", "--format=%h (%s)", ref)
	if label := strings.TrimSpace(out); ok && label != "" {
		return label
	}
	return ""
}

// StagedPaths lists staged paths, -z keeps unusual file names exact
func StagedPaths(root string) ([]string, bool) {
	out, ok := git(root, "diff", "--cached", "--name-only", "-z")
	if !ok {
		return nil, false
	}
	return splitNullPaths(out), true
}

// fileHasConflictMarkers reports if a repository relative file contains conflict markers
func FileHasConflictMarkers(root, path string) (bool, error) {
	full := filepath.Join(root, filepath.FromSlash(path))
	data, err := os.ReadFile(full)
	if err != nil {
		return false, err
	}
	return conflictMarker.Match(data), nil
}

// RebaseProgress returns the current and total steps of a rebase in progress, or 0, 0 if there is no rebase in progress
func RebaseProgress(root string) (step, total int) {
	state, ok := ReadRepoState(root)
	if !ok || state.rebase == nil {
		return 0, 0
	}
	return state.rebase.step, state.rebase.total
}

func splitNullPaths(raw string) []string {
	var paths []string
	for _, path := range strings.Split(raw, "\x00") {
		if path != "" {
			paths = append(paths, path)
		}
	}
	return paths
}

// ---------- the working tree ----------

// incomingMergeFiles lists the files changed on `branch` since it diverged from HEAD. Those are the
// only files a merge could overwrite; diffing against HEAD would also list everything your own
// branch has changed.
func IncomingMergeFiles(root, branch string) ([]string, string) {
	base, ok := mergeBase(root, "HEAD", branch)
	var raw string
	if ok {
		raw, ok = git(root, "diff", "--name-only", "-z", base, branch)
	} else {
		// no shared history (or merge-base failed): fall back to what branch has that HEAD hasn't
		raw, ok = git(root, "diff", "--name-only", "-z", "HEAD.."+branch)
	}
	if !ok {
		return nil, fmt.Sprintf("Could not determine files changed on '%s'.", branch)
	}
	return splitNullPaths(raw), ""
}

// overlapping returns the dirty files that the incoming files would also change.
func Overlapping(dirty []entry, incoming []string) []entry {
	set := map[string]bool{}
	for _, f := range incoming {
		set[strings.ToLower(f)] = true
	}
	var out []entry
	for _, e := range dirty {
		if set[strings.ToLower(e.path)] {
			out = append(out, e)
		}
	}
	return out
}

// mergeOverlap finds which uncommitted files `branch` would also change. dirty is every uncommitted
// file and clash is the subset the merge touches. problem is set when git failed; the incoming file
// list is only worked out when there is something dirty to compare it with.
func MergeOverlap(root, branch string) (dirty, clash []entry, problem string) {
	dirty, ok := ReadStatus(root)
	if !ok {
		return nil, nil, "Failed to read git status."
	}
	if len(dirty) == 0 {
		return nil, nil, ""
	}
	incoming, problem := incomingMergeFiles(root, branch)
	if problem != "" {
		return dirty, nil, problem
	}
	return dirty, overlapping(dirty, incoming), ""
}
