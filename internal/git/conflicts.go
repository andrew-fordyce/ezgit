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
	"ezgit/internal/ui"
)

// refuseDuringOperation prints why something can't start while another operation is half-finished,
// and reports whether it is safe to carry on. starting describes what was about to happen, e.g.
// "starting a merge" or "pulling".
func refuseDuringOperation(root, starting string) bool {
	state, ok := readRepoState(root)
	if !ok {
		ui.ErrBlock("Error: could not read the repository state. Aborting.")
		return false
	}
	op := state.operation()
	if op == opNone {
		return true
	}
	fmt.Println()
	ui.Say("Red", fmt.Sprintf("Error: a %s is in progress. Finish or cancel it before %s.", op, starting))
	steps := op.steps()
	finish := steps.continueHint()
	if finish != "" {
		fmt.Println("Finish it (once any conflicts are resolved and staged) with:")
		ui.Say("Magenta", finish)
	}
	if cancel := steps.abortHint(); cancel != "" {
		if finish != "" {
			fmt.Println("Or cancel it with:")
		} else {
			fmt.Println("Cancel it with:")
		}
		ui.Say("Magenta", cancel)
	}
	fmt.Println()
	return false
}

// readyToContinue checks that every conflict has been resolved and staged before an operation is
// allowed to carry on. If not, it lists the files still needing work and returns false.
func readyToContinue(root string, op gitOperation) bool {
	unresolved, ok := unmergedPaths(root)
	if !ok {
		ui.ErrBlock("Error: could not list the files with conflicts. Aborting.")
		return false
	}
	if len(unresolved) > 0 {
		fmt.Println()
		ui.Say("Yellow", "These file(s) still have unresolved conflicts:")
		for _, f := range unresolved {
			fmt.Println(" - " + filepath.FromSlash(f))
		}
		fmt.Println()
		fmt.Println("Fix the conflict markers, stage each file (for example with ezgit add), then run this again.")
		fmt.Println()
		return false
	}

	// staging a file marks it resolved even if markers were left behind, so double-check
	staged, _ := git(root, "diff", "--cached", "--name-only", "-z")
	if leftovers := filesWithConflictMarkers(root, logSplitZ(staged)); len(leftovers) > 0 {
		fmt.Println()
		ui.Say("Yellow", "These staged file(s) still contain conflict markers (<<<<<<<, |||||||, =======, >>>>>>>):")
		for _, f := range leftovers {
			fmt.Println(" - " + filepath.FromSlash(f))
		}
		fmt.Println()
		fmt.Println("Remove the markers and stage the files again, then run this again.")
		fmt.Printf("If those lines really are meant to be there, finish the %s yourself with:\n", op)
		ui.Say("Magenta", displayCommand(op.steps().continueArgs))
		fmt.Println()
		return false
	}
	return true
}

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

// showConflicts explains how to resolve the conflicts an operation stopped on, then how to finish,
// skip or cancel it. op is opNone for a squash merge, which has nothing to continue or abort.
// incoming is what Git wrote after ">>>>>>>"; pass "" to work it out from the stopped commit.
// It returns false, printing nothing, when there are no unresolved files to talk about.
func showConflicts(root string, op gitOperation, incoming string) bool {
	unresolved, _ := unmergedPaths(root)
	if len(unresolved) == 0 {
		return false
	}
	if incoming == "" {
		incoming = stoppedCommitLabel(root, op)
	}
	if incoming == "" {
		incoming = "<the incoming side>"
	}

	// what stopped, and what each side of a conflict is
	headline := "Error: Merge conflicts detected. Aborting."
	ours, theirs := "Your local changes start at:", "The incoming changes end at:"
	switch op {
	case opRebase:
		headline = "The rebase stopped because one of your commits conflicts with the commits it is being replayed onto."
		ours, theirs = "The branch you're rebasing onto starts at:", "Your commit being replayed ends at:"
	case opCherryPick:
		headline = "The cherry-pick stopped because the commit being copied conflicts with your branch."
		ours, theirs = "Your branch's version starts at:", "The copied commit's version ends at:"
	case opRevert:
		headline = "The revert stopped because undoing that commit conflicts with later changes on your branch."
		ours, theirs = "Your branch's version starts at:", "The version before that commit ends at:"
	}

	fmt.Println()
	ui.Say("Red", headline)
	if state, _ := readRepoState(root); op == opRebase && state.rebase != nil && state.rebase.total > 0 {
		fmt.Printf("It stopped on commit %d of %d.\n", state.rebase.step, state.rebase.total)
	}
	fmt.Println("The following file(s) have conflicts that need to be resolved:")
	for _, f := range unresolved {
		fmt.Println(" - " + filepath.FromSlash(f))
	}

	fmt.Println()
	fmt.Println("To resolve these conflicts manually, you need to:")
	fmt.Println("  1. Open the file(s) with conflicts listed above.")
	fmt.Println("  2. Look for the conflict markers")
	marker := func(label, text string) {
		ui.SayInline("Gray", "     "+pad(label, 45)+" ")
		ui.Say("Cyan", text)
	}
	marker(ours, "<<<<<<< HEAD")
	marker("Divider between the two versions:", "=======")
	marker(theirs, ">>>>>>> "+incoming)
	fmt.Println("     (If Git is set to the diff3 or zdiff3 conflict style, a ||||||| line also starts a section showing the original version, before =======.)")
	fmt.Println("  3. Choose what to keep, delete what you don't want, then delete every conflict marker line.")
	fmt.Println("     Git only requires you to stage a file to mark its conflicts as resolved, but leaving markers behind will cause syntax errors in many file types.")
	fmt.Println("     If you open a file with conflicts in VS Code, use the 'Accept' buttons above conflict sections.")
	fmt.Println("  4. Save the file(s).")

	steps := op.steps()
	switch {
	case op == opNone:
		// a squash never records MERGE_HEAD, so there is nothing to continue or abort
		fmt.Println("  5. Stage the resolved files (for example with ezgit add), then commit them by running:")
		ui.Say("Magenta", "     ezgit commit")
		fmt.Println()
		fmt.Println("Alternatively, to throw away the squashed changes and return to a clean slate, run:")
		ui.Say("Magenta", "git reset --merge")
	case op == opMerge:
		fmt.Println("  5. Stage the resolved files (for example with ezgit add), then finish the merge by running:")
		ui.Say("Magenta", "     "+steps.continueHint())
		fmt.Println()
		fmt.Println("Alternatively, to undo this merge entirely and return to a clean slate, run:")
		ui.Say("Magenta", steps.abortHint())
	default:
		fmt.Printf("  5. Stage the resolved files (for example with ezgit add), then let the %s carry on by running:\n", op)
		ui.Say("Magenta", "     "+steps.continueHint())
		fmt.Println("     (it may stop again if a later commit conflicts too; repeat these steps each time.)")
		if skip := steps.skipHint(); skip != "" {
			fmt.Println()
			fmt.Println("To leave this commit out completely and carry on with the rest, run:")
			ui.Say("Magenta", skip)
		}
		fmt.Println()
		fmt.Printf("Alternatively, to cancel the %s and put everything back exactly as it was, run:\n", op)
		ui.Say("Magenta", steps.abortHint())
	}
	fmt.Println()
	return true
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

// filesWithConflictMarkers returns the paths (relative to root) whose contents still contain
// conflict markers such as "<<<<<<<". Files that can't be read are skipped.
func filesWithConflictMarkers(root string, paths []string) []string {
	var found []string
	for _, rel := range paths {
		full := filepath.Join(root, filepath.FromSlash(rel))
		say("DarkGray", "Scanning for conflict markers: "+full)
		if data, err := os.ReadFile(full); err == nil && conflictMarker.Match(data) {
			found = append(found, rel)
		}
	}
	return found
}
