package commands

// gitpatch.go - staging (or unstaging) only part of a file, as `git add -p` does.
//
// A patch is the text `git diff` prints. For each changed file it has a few header lines, then one
// or more hunks. A hunk is one block of nearby changes:
//
//	@@ -10,4 +10,5 @@ func main() {     <- header: old lines 10-13 became new lines 10-14
//	 unchanged line                     <- " " context: the same before and after
//	-a removed line                     <- "-" only in the old version
//	+an added line                      <- "+" only in the new version
//	+another added line
//	 unchanged line
//
// parseUnifiedDiff (gitcommit.go) reads a patch into filePatch, diffHunk and diffLine values. This
// file adds what's needed to stage some hunks but not others: splitting a hunk into smaller ones
// (SplitHunk), building a patch from just the chosen hunks with fixed-up line numbers
// (FilePatch.withHunks), and giving it to `git apply --cached`, which changes only the staging area
// and never your files (applyPatch).

import (
	"errors"
	"ezgit/internal/git"
	"ezgit/internal/ui"
	"fmt"
	"strings"
)

func applyHunkChoices(root string, choices []git.HunkChoice, reverse bool,
	wholeFile func(git.FilePatch) []string) (done int, ok bool) {

	verb := "Staging"
	if reverse {
		verb = "Unstaging"
	}
	done, err := git.ApplyHunkChoices(root, choices, reverse, wholeFile, func(ev git.ApplyEvent) {
		step := fmt.Sprintf("%s %d of %d", verb, ev.Step, ev.Total)
		if ev.Whole {
			ui.Say("DarkGray", fmt.Sprintf("%s, the whole of '%s': %s", step, ev.Path, ui.DisplayCommand(ev.Command)))
		} else {
			ui.Say("DarkGray", fmt.Sprintf("%s, %d hunk(s) of '%s': %s", step, ev.Hunks, ev.Path, ui.DisplayCommand(ev.Command)))
		}
	})
	if err == nil {
		return done, true
	}

	var ae *git.ApplyError
	if errors.As(err, &ae) {
		switch {
		case ae.Err != nil:
			ui.ErrBlock("Error: " + ae.Err.Error() + ". Aborting.")
		case ae.Event.Whole:
			ui.ErrBlock(fmt.Sprintf("Error: Git failed while %s '%s'. Aborting.", strings.ToLower(verb), ae.Event.Path))
		default:
			ui.ErrBlock(fmt.Sprintf("Error: Git couldn't apply the chosen hunks of '%s'. Aborting.", ae.Event.Path))
			if text := strings.TrimSpace(ae.Output); text != "" {
				ui.Say("DarkGray", text)
			}
		}
	} else {
		ui.ErrBlock("Error: " + err.Error() + ". Aborting.")
	}
	return done, false
}
