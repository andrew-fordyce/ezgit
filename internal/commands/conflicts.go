 package commands

import (
    "fmt"
    "path/filepath"
    "ezgit/internal/git"
    "ezgit/internal/ui"
)

// readyToContinue checks that every conflict has been resolved and staged before an operation is
// allowed to continue
func readyToContinue(root string, op gitOperation) bool {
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
            displayCommand(op.steps().continueArgs),
        )
        return false
    }
    return true
}

func unmergedPaths(root string) ([]string, bool) {
    return gitpkg.UnmergedPaths(root)
}

// showConflicts explains how to resolve the conflicts an operation stopped on, then how to finish,
// skip, or cancel it. op is opNone for a squash merge, which has nothing to continue or abort.
func showConflicts(root string, op gitOperation, incoming string) bool {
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
    if step, total := gitpkg.RebaseProgress(root); op == opRebase && total > 0 {
        advice.Progress = fmt.Sprintf("It stopped on commit %d of %d.", step, total)
    }
    ui.ShowConflicts(advice)
    return true
}

func conflictAdvice(op gitOperation, paths []string, incoming string) ui.ConflictAdvice {
    advice := ui.ConflictAdvice{
        Paths:         paths,
        Headline:      "Error: Merge conflicts detected. Aborting.",
        OursLabel:     "Your local changes start at:",
        TheirsLabel:   "The incoming changes end at:",
        IncomingLabel: incoming,
    }
    switch op {
    case opRebase:
        advice.Headline = "The rebase stopped because one of your commits conflicts with the commits it is being replayed onto."
        advice.OursLabel = "The branch you're rebasing onto starts at:"
        advice.TheirsLabel = "Your commit being replayed ends at:"
    case opCherryPick:
        advice.Headline = "The cherry-pick stopped because the commit being copied conflicts with your branch."
        advice.OursLabel = "Your branch's version starts at:"
        advice.TheirsLabel = "The copied commit's version ends at:"
    case opRevert:
        advice.Headline = "The revert stopped because undoing that commit conflicts with later changes on your branch."
        advice.OursLabel = "Your branch's version starts at:"
        advice.TheirsLabel = "The version before that commit ends at:"
    }

    steps := op.steps()
    switch op {
    case opNone:
        advice.ContinueLead = "Stage the resolved files (for example with ezgit add), then commit them by running:"
        advice.ContinueHint = "ezgit commit"
        advice.AbortLead = "Alternatively, to throw away the squashed changes and return to a clean slate, run:"
        advice.AbortHint = "git reset --merge"
    case opMerge:
        advice.ContinueLead = "Stage the resolved files (for example with ezgit add), then finish the merge by running:"
        advice.ContinueHint = steps.continueHint()
        advice.AbortLead = "Alternatively, to undo this merge entirely and return to a clean slate, run:"
        advice.AbortHint = steps.abortHint()
    default:
        advice.ContinueLead = fmt.Sprintf("Stage the resolved files (for example with ezgit add), then let the %s carry on by running:", op)
        advice.ContinueHint = steps.continueHint()
        advice.ContinueNote = "(it may stop again if a later commit conflicts too; repeat these steps each time.)"
        if skip := steps.skipHint(); skip != "" {
            advice.SkipLead = "To leave this commit out completely and carry on with the rest, run:"
            advice.SkipHint = skip
        }
        advice.AbortLead = fmt.Sprintf("Alternatively, to cancel the %s and put everything back exactly as it was, run:", op)
        advice.AbortHint = steps.abortHint()
    }
    return advice
}

func stoppedCommitLabel(root string, op gitOperation) string {
    ref := map[gitOperation]string{
        opRebase:     "REBASE_HEAD",
        opCherryPick: "CHERRY_PICK_HEAD",
        opRevert:     "REVERT_HEAD",
    }[op]
    if ref == "" {
        return ""
    }
    label := gitpkg.CommitLabel(root, ref)
    if op == opRevert && label != "" {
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