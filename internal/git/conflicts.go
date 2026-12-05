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
)

// stoppedCommitLabel describes the commit an operation stopped on the way Git labels it at the
// end of a conflict (">>>>>>> 1a2b3c4 (Fix typo)"), or "" when there isn't one to describe.
func stoppedCommitLabel(root string, op gitOperation) string {
	ref := map[gitOperation]string{opRebase: "REBASE_HEAD", opCherryPick: "CHERRY_PICK_HEAD", opRevert: "REVERT_HEAD"}[op]
	if ref == "" {
		return ""
	}
	out, ok := git(root, "log", "-1", "--format=%h (%s)", ref)
	if label := strings.TrimSpace(out); ok && label != "" {
		if op == opRevert {
			// a revert compares against the commit before the one being undone
			return "parent of " + label
		}
		return label
	}
	return ""
}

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

// refuseDuringOperation prints why something can't start while another operation is half-finished,
// and reports whether it is safe to carry on. starting describes what was about to happen, e.g.
// "starting a merge" or "pulling".
func refuseDuringOperation(root, starting string) bool {
	state, ok := git.ReadRepoState(root)
	if !ok {
		ErrBlock("Error: could not read the repository state. Aborting.")
		return false
	}
	op := state.operation()
	if op == opNone {
		return true
	}
	fmt.Println()
	Say("Red", fmt.Sprintf("Error: a %s is in progress. Finish or cancel it before %s.", op, starting))
	steps := op.steps()
	finish := steps.continueHint()
	if finish != "" {
		fmt.Println("Finish it (once any conflicts are resolved and staged) with:")
		Say("Magenta", finish)
	}
	if cancel := steps.abortHint(); cancel != "" {
		if finish != "" {
			fmt.Println("Or cancel it with:")
		} else {
			fmt.Println("Cancel it with:")
		}
		Say("Magenta", cancel)
	}
	fmt.Println()
	return false
}