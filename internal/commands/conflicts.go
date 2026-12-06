package commands

import (
	gitpkg "ezgit/internal/git"
	"ezgit/internal/ui"
	"fmt"
	"path/filepath"
)

// ezgitStepCommands lists ezgit's own command for a step, for the operations ezgit can carry on,
// skip or cancel itself (e.g. `ezgit rebase --continue`). Anything missing here falls back to the
// git command op.Args(step) would run (see stepHint). Add a step here once ezgit grows a command
// for it, and every message that gives advice about it updates automatically.
var ezgitStepCommands = map[gitpkg.Operation]map[gitpkg.Step]string{
	gitpkg.OpMerge: {
		gitpkg.StepContinue: "ezgit merge --continue",
		gitpkg.StepAbort:    "ezgit merge --abort",
	},
	gitpkg.OpRebase: {
		gitpkg.StepContinue: "ezgit rebase --continue",
		gitpkg.StepAbort:    "ezgit rebase --abort",
		gitpkg.StepSkip:     "ezgit rebase --skip",
	},
	gitpkg.OpCherryPick: {
		gitpkg.StepContinue: "ezgit cherry-pick --continue",
		gitpkg.StepAbort:    "ezgit cherry-pick --abort",
		gitpkg.StepSkip:     "ezgit cherry-pick --skip",
	},
}

// stepHint is the command to suggest for moving op on via step: ezgit's own command when it has
// one for this operation and step, otherwise the git command it would run. "" means op has no
// such step at all (e.g. a merge can't skip a commit).
func stepHint(op gitpkg.Operation, step gitpkg.Step) string {
	if cmd := ezgitStepCommands[op][step]; cmd != "" {
		return cmd
	}
	if args := op.Args(step); args != nil {
		return ui.DisplayCommand(args)
	}
	return ""
}

// readyToContinue checks that every conflict has been resolved and staged before an operation is
// allowed to continue
func readyToContinue(root string, op gitpkg.Operation) bool {
	unresolved, ok := gitpkg.UnmergedPaths(root)
	if !ok {
		ui.ErrBlock("Error: could not list the files with conflicts. Aborting.")
		return false
	}
	if len(unresolved) > 0 {
		ui.ShowUnresolvedConflicts(unresolved)
		return false
	}

	// Staging marks a file resolved even when markers were left behind, so double-check.
	staged, ok := gitpkg.StagedPaths(root)
	if !ok {
		ui.ErrBlock("Error: could not list the staged files. Aborting.")
		return false
	}
	if leftovers := filesWithConflictMarkers(root, staged); len(leftovers) > 0 {
		ui.ShowConflictMarkerWarning(
			leftovers,
			fmt.Sprintf("If those lines really are meant to be there, finish the %s yourself with:", op),
			ui.DisplayCommand(op.Args(gitpkg.StepContinue)),
		)
		return false
	}
	return true
}

func unmergedPaths(root string) ([]string, bool) {
	return gitpkg.UnmergedPaths(root)
}

// showConflicts explains how to resolve the conflicts an operation stopped on, then how to finish,
// skip, or cancel it. op is gitpkg.OpNone for a squash merge, which has nothing to continue or abort.
func showConflicts(root string, op gitpkg.Operation, incoming string) bool {
	unresolved, _ := gitpkg.UnmergedPaths(root)
	if len(unresolved) == 0 {
		return false
	}
	if incoming == "" {
		incoming = stoppedCommitLabel(root, op)
	}
	if incoming == "" {
		incoming = "<the incoming side>"
	}

	advice := conflictAdvice(op, unresolved, incoming)
	if step, total := gitpkg.RebaseProgress(root); op == gitpkg.OpRebase && total > 0 {
		advice.Progress = fmt.Sprintf("It stopped on commit %d of %d.", step, total)
	}
	ui.ShowConflicts(advice)
	return true
}

func conflictAdvice(op gitpkg.Operation, paths []string, incoming string) ui.ConflictAdvice {
	advice := ui.ConflictAdvice{
		Paths:         paths,
		Headline:      "Error: Merge conflicts detected. Aborting.",
		OursLabel:     "Your local changes start at:",
		TheirsLabel:   "The incoming changes end at:",
		IncomingLabel: incoming,
	}
	switch op {
	case gitpkg.OpRebase:
		advice.Headline = "The rebase stopped because one of your commits conflicts with the commits it is being replayed onto."
		advice.OursLabel = "The branch you're rebasing onto starts at:"
		advice.TheirsLabel = "Your commit being replayed ends at:"
	case gitpkg.OpCherryPick:
		advice.Headline = "The cherry-pick stopped because the commit being copied conflicts with your branch."
		advice.OursLabel = "Your branch's version starts at:"
		advice.TheirsLabel = "The copied commit's version ends at:"
	case gitpkg.OpRevert:
		advice.Headline = "The revert stopped because undoing that commit conflicts with later changes on your branch."
		advice.OursLabel = "Your branch's version starts at:"
		advice.TheirsLabel = "The version before that commit ends at:"
	}

	switch op {
	case gitpkg.OpNone:
		advice.ContinueLead = "Stage the resolved files (for example with ezgit add), then commit them by running:"
		advice.ContinueHint = "ezgit commit"
		advice.AbortLead = "Alternatively, to throw away the squashed changes and return to a clean slate, run:"
		advice.AbortHint = "git reset --merge"
	case gitpkg.OpMerge:
		advice.ContinueLead = "Stage the resolved files (for example with ezgit add), then finish the merge by running:"
		advice.ContinueHint = stepHint(op, gitpkg.StepContinue)
		advice.AbortLead = "Alternatively, to undo this merge entirely and return to a clean slate, run:"
		advice.AbortHint = stepHint(op, gitpkg.StepAbort)
	default:
		advice.ContinueLead = fmt.Sprintf("Stage the resolved files (for example with ezgit add), then let the %s carry on by running:", op)
		advice.ContinueHint = stepHint(op, gitpkg.StepContinue)
		advice.ContinueNote = "(it may stop again if a later commit conflicts too; repeat these steps each time.)"
		if skip := stepHint(op, gitpkg.StepSkip); skip != "" {
			advice.SkipLead = "To leave this commit out completely and carry on with the rest, run:"
			advice.SkipHint = skip
		}
		advice.AbortLead = fmt.Sprintf("Alternatively, to cancel the %s and put everything back exactly as it was, run:", op)
		advice.AbortHint = stepHint(op, gitpkg.StepAbort)
	}
	return advice
}

func stoppedCommitLabel(root string, op gitpkg.Operation) string {
	ref := map[gitpkg.Operation]string{
		gitpkg.OpRebase:     "REBASE_HEAD",
		gitpkg.OpCherryPick: "CHERRY_PICK_HEAD",
		gitpkg.OpRevert:     "REVERT_HEAD",
	}[op]
	if ref == "" {
		return ""
	}
	label := gitpkg.CommitLabel(root, ref)
	if op == gitpkg.OpRevert && label != "" {
		return "parent of " + label
	}
	return label
}

// filesWithConflictMarkers returns paths whose readable contents still contain conflict markers.
func filesWithConflictMarkers(root string, paths []string) []string {
	var found []string
	for _, path := range paths {
		full := filepath.Join(root, filepath.FromSlash(path))
		ui.Say("DarkGray", "Scanning for conflict markers: "+full)
		hasMarkers, err := gitpkg.FileHasConflictMarkers(root, path)
		if err == nil && hasMarkers {
			found = append(found, path)
		}
	}
	return found
}

// refuseDuringOperation reports whether it is safe to start another operation.
func refuseDuringOperation(root, starting string) bool {
	state, ok := gitpkg.ReadRepoState(root)
	if !ok {
		ui.ErrBlock("Error: could not read the repository state. Aborting.")
		return false
	}
	op := state.Operation()
	if op == gitpkg.OpNone {
		return true
	}
	fmt.Println()
	ui.Say("Red", fmt.Sprintf("Error: a %s is in progress. Finish or cancel it before %s.", op, starting))
	finish := stepHint(op, gitpkg.StepContinue)
	if finish != "" {
		fmt.Println("Finish it (once any conflicts are resolved and staged) with:")
		ui.Say("Magenta", finish)
	}
	if cancel := stepHint(op, gitpkg.StepAbort); cancel != "" {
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
