// conflicts.go - shared advice for when a merge, rebase, cherry-pick or revert stops part-way.
//
// Every one of those operations stops the same way: some files are left "unmerged" with conflict
// markers in them, and Git waits for you to fix them and tell it to carry on (or to cancel). The
// only differences are the wording, what the markers mean, and the commands to continue, skip or
// cancel, which come from gitOperation.steps() in gitstate.go.
package git

import (
	"fmt"
	"path/filepath"
	"strings"
	"regexp"
)

var conflictMarker = regexp.MustCompile(`(?m)^(<<<<<<<|\|\|\|\|\|\|\||=======|>>>>>>>)`)

// CommitLabel describes ref the way git labels the incoming side of a conflict or returns "" when the ref can't be resolved
func CommitLabel(root, ref string) string {
	out, ok : git(root, "log", "-1", "--format=%h (%s)", ref)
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
func fileHasConflictMarkers(root, path string) (bool, error) {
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

// // stoppedCommitLabel describes the commit an operation stopped on the way Git labels it at the
// // end of a conflict (">>>>>>> 1a2b3c4 (Fix typo)"), or "" when there isn't one to describe.
// func stoppedCommitLabel(root string, op gitOperation) string {
// 	ref := map[gitOperation]string{opRebase: "REBASE_HEAD", opCherryPick: "CHERRY_PICK_HEAD", opRevert: "REVERT_HEAD"}[op]
// 	if ref == "" {
// 		return ""
// 	}
// 	out, ok := git(root, "log", "-1", "--format=%h (%s)", ref)
// 	if label := strings.TrimSpace(out); ok && label != "" {
// 		if op == opRevert {
// 			// a revert compares against the commit before the one being undone
// 			return "parent of " + label
// 		}
// 		return label
// 	}
// 	return ""
// }

// ---------- the working tree ----------

// incomingMergeFiles lists the files changed on `branch` since it diverged from HEAD. Those are the
// only files a merge could overwrite; diffing against HEAD would also list everything your own
// branch has changed.
func incomingMergeFiles(root, branch string) (files []string, problem string) {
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
	for _, f := range strings.Split(raw, "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, ""
}

// overlapping returns the dirty files that the incoming files would also change.
func overlapping(dirty []entry, incoming []string) []entry {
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
func mergeOverlap(root, branch string) (dirty, clash []entry, problem string) {
	dirty, ok := readStatus(root)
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

// // refuseDuringOperation prints why something can't start while another operation is half-finished,
// // and reports whether it is safe to carry on. starting describes what was about to happen, e.g.
// // "starting a merge" or "pulling".
// func refuseDuringOperation(root, starting string) bool {
// 	state, ok := git.ReadRepoState(root)
// 	if !ok {
// 		ErrBlock("Error: could not read the repository state. Aborting.")
// 		return false
// 	}
// 	op := state.operation()
// 	if op == opNone {
// 		return true
// 	}
// 	fmt.Println()
// 	Say("Red", fmt.Sprintf("Error: a %s is in progress. Finish or cancel it before %s.", op, starting))
// 	steps := op.steps()
// 	finish := steps.continueHint()
// 	if finish != "" {
// 		fmt.Println("Finish it (once any conflicts are resolved and staged) with:")
// 		Say("Magenta", finish)
// 	}
// 	if cancel := steps.abortHint(); cancel != "" {
// 		if finish != "" {
// 			fmt.Println("Or cancel it with:")
// 		} else {
// 			fmt.Println("Cancel it with:")
// 		}
// 		Say("Magenta", cancel)
// 	}
// 	fmt.Println()
// 	return false
// }



// // readyToContinue checks that every conflict has been resolved and staged before an operation is
// // allowed to carry on. If not, it lists the files still needing work and returns false.
// func readyToContinue(root string, op gitOperation) bool {
// 	unresolved, ok := unmergedPaths(root)
// 	if !ok {
// 		ErrBlock("Error: could not list the files with conflicts. Aborting.")
// 		return false
// 	}
// 	if len(unresolved) > 0 {
// 		fmt.Println()
// 		Say("Yellow", "These file(s) still have unresolved conflicts:")
// 		for _, f := range unresolved {
// 			fmt.Println(" - " + filepath.FromSlash(f))
// 		}
// 		fmt.Println()
// 		fmt.Println("Fix the conflict markers, stage each file (for example with ezgit add), then run this again.")
// 		fmt.Println()
// 		return false
// 	}

// 	// staging a file marks it resolved even if markers were left behind, so double-check
// 	staged, _ := git(root, "diff", "--cached", "--name-only", "-z")
// 	if leftovers := filesWithConflictMarkers(root, logSplitZ(staged)); len(leftovers) > 0 {
// 		fmt.Println()
// 		Say("Yellow", "These staged file(s) still contain conflict markers (<<<<<<<, |||||||, =======, >>>>>>>):")
// 		for _, f := range leftovers {
// 			fmt.Println(" - " + filepath.FromSlash(f))
// 		}
// 		fmt.Println()
// 		fmt.Println("Remove the markers and stage the files again, then run this again.")
// 		fmt.Printf("If those lines really are meant to be there, finish the %s yourself with:\n", op)
// 		Say("Magenta", displayCommand(op.steps().continueArgs))
// 		fmt.Println()
// 		return false
// 	}
// 	return true
// }

// // filesWithConflictMarkers returns the paths (relative to root) whose contents still contain
// // conflict markers such as "<<<<<<<". Files that can't be read are skipped.
// func filesWithConflictMarkers(root string, paths []string) []string {
// 	var found []string
// 	for _, rel := range paths {
// 		full := filepath.Join(root, filepath.FromSlash(rel))
// 		Say("DarkGray", "Scanning for conflict markers: "+full)
// 		if data, err := os.ReadFile(full); err == nil && conflictMarker.Match(data) {
// 			found = append(found, rel)
// 		}
// 	}
// 	return found
// }
