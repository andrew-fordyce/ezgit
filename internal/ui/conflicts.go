package ui

import (
	"fmt"
	"ezgit/internal/git"
	"os"
	"path/filepath"
)



// readyToContinue checks that every conflict has been resolved and staged before an operation is
// allowed to carry on. If not, it lists the files still needing work and returns false.
func readyToContinue(root string, op gitOperation) bool {
	unresolved, ok := unmergedPaths(root)
	if !ok {
		ErrBlock("Error: could not list the files with conflicts. Aborting.")
		return false
	}
	if len(unresolved) > 0 {
		fmt.Println()
		Say("Yellow", "These file(s) still have unresolved conflicts:")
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
		Say("Yellow", "These staged file(s) still contain conflict markers (<<<<<<<, |||||||, =======, >>>>>>>):")
		for _, f := range leftovers {
			fmt.Println(" - " + filepath.FromSlash(f))
		}
		fmt.Println()
		fmt.Println("Remove the markers and stage the files again, then run this again.")
		fmt.Printf("If those lines really are meant to be there, finish the %s yourself with:\n", op)
		Say("Magenta", displayCommand(op.steps().continueArgs))
		fmt.Println()
		return false
	}
	return true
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
	Say("Red", headline)
	if state, _ := git.ReadRepoState(root); op == opRebase && state.rebase != nil && state.rebase.total > 0 {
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
		SayInline("Gray", "     "+pad(label, 45)+" ")
		Say("Cyan", text)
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
		Say("Magenta", "     ezgit commit")
		fmt.Println()
		fmt.Println("Alternatively, to throw away the squashed changes and return to a clean slate, run:")
		Say("Magenta", "git reset --merge")
	case op == opMerge:
		fmt.Println("  5. Stage the resolved files (for example with ezgit add), then finish the merge by running:")
		Say("Magenta", "     "+steps.continueHint())
		fmt.Println()
		fmt.Println("Alternatively, to undo this merge entirely and return to a clean slate, run:")
		Say("Magenta", steps.abortHint())
	default:
		fmt.Printf("  5. Stage the resolved files (for example with ezgit add), then let the %s carry on by running:\n", op)
		Say("Magenta", "     "+steps.continueHint())
		fmt.Println("     (it may stop again if a later commit conflicts too; repeat these steps each time.)")
		if skip := steps.skipHint(); skip != "" {
			fmt.Println()
			fmt.Println("To leave this commit out completely and carry on with the rest, run:")
			Say("Magenta", skip)
		}
		fmt.Println()
		fmt.Printf("Alternatively, to cancel the %s and put everything back exactly as it was, run:\n", op)
		Say("Magenta", steps.abortHint())
	}
	fmt.Println()
	return true
}

// filesWithConflictMarkers returns the paths (relative to root) whose contents still contain
// conflict markers such as "<<<<<<<". Files that can't be read are skipped.
func filesWithConflictMarkers(root string, paths []string) []string {
	var found []string
	for _, rel := range paths {
		full := filepath.Join(root, filepath.FromSlash(rel))
		Say("DarkGray", "Scanning for conflict markers: "+full)
		if data, err := os.ReadFile(full); err == nil && conflictMarker.Match(data) {
			found = append(found, rel)
		}
	}
	return found
}
