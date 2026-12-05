// hunkpick.go - the hunk table shared by `ezgit add -p` and `ezgit unstage -p`.
//
// Each hunk (one block of nearby changes, see gitpatch.go) is shown in colour with an ID, then
// listed in a table, and you pick hunks by ID exactly as you pick files ("1-3 5 ^2"). A file that
// can't be taken apart (a binary file, a deleted file, a permissions change) gets one row of its
// own and is staged or unstaged as a whole. 's' splits hunks into smaller pieces, like the 's'
// answer in `git add -p`.
package ui

import (
	"fmt"
	"strconv"
	"strings"
	"ezgit/internal/git"
)

// maxHunkPreview is how many lines of a hunk are printed before the rest is cut short.
const maxHunkPreview = 60

// noNewlineMarker is the line git writes after a line that has no newline at the end of the file.
const noNewlineMarker = `\ No newline at end of file`

// wholeFileReason says in a few words why a file can't be picked from hunk by hunk.
func wholeFileReason(f git.FilePatch) string {
	switch {
	case f.Binary:
		return "binary file"
	case f.IsDeleted:
		return "deleted file"
	case f.Orig != "":
		return "renamed file"
	case f.ModeChange:
		return "permissions changed"
	default:
		return "no line changes" // for example a new, empty file
	}
}

// showHunkRow prints one row's preview: the hunk's lines in colour (green added, red removed), or
// for a whole-file row just why it can't be split.
func showHunkRow(id int, file git.FilePatch, row git.HunkRow) {
	fmt.Println()
	if row.Hunk < 0 {
		Say("Cyan", fmt.Sprintf("ID %d: %s - whole file only (%s)", id, file.Path, wholeFileReason(file)))
		return
	}
	h := file.Hunks[row.Hunk]
	added, removed := h.Changes()
	Say("Cyan", fmt.Sprintf("ID %d: %s, line(s) %s (+%d -%d)", id, file.Path, git.HunkLines(h), added, removed))
	for i, l := range h.Lines {
		if i == maxHunkPreview {
			Say("DarkGray", fmt.Sprintf("... %d more line(s) not shown", len(h.Lines)-i))
			break
		}
		color := "DarkGray"
		switch l.Kind {
		case git.LineAdded:
			color = "Green"
		case git.LineRemoved:
			color = "Red"
		}
		Say(color, string(l.Kind)+strings.TrimRight(l.Text, "\r"))
		if l.NoNewline {
			Say("DarkGray", noNewlineMarker)
		}
	}
}

// hunkTableRows turns the rows into table cells: file, lines, and how many lines were added and
// removed.
func hunkTableRows(files []git.FilePatch, rows []git.HunkRow) [][]cell {
	cells := make([][]cell, len(rows))
	for i, row := range rows {
		file := files[row.File]
		var added, removed int
		lines := "whole file (" + wholeFileReason(file) + ")"
		if row.Hunk >= 0 {
			added, removed = file.Hunks[row.Hunk].Changes()
			lines = git.HunkLines(file.Hunks[row.Hunk])
		} else {
			for _, h := range file.Hunks {
				a, r := h.Changes()
				added, removed = added+a, removed+r
			}
		}
		plus, minus := strconv.Itoa(added), strconv.Itoa(removed)
		if file.Binary {
			plus, minus = "-", "-"
		}
		cells[i] = []cell{{file.Path, ""}, {lines, "Cyan"}, {plus, "Green"}, {minus, "Red"}}
	}
	return cells
}

// canSplitAny reports whether any hunk in the table has more than one group of changes, so 's'
// would make a difference.
func canSplitAny(files []git.FilePatch, rows []git.HunkRow) bool {
	for _, row := range rows {
		if row.Hunk >= 0 && len(git.SplitHunk(files[row.File].Hunks[row.Hunk])) > 1 {
			return true
		}
	}
	return false
}

// splitAllHunks returns a copy of files with every hunk that can be split replaced by its pieces.
func splitAllHunks(files []git.FilePatch) []git.FilePatch {
	out := make([]git.FilePatch, len(files))
	for i, file := range files {
		out[i] = file
		if !file.CanPickHunks() {
			continue
		}
		var pieces []git.DiffHunk
		for _, h := range file.Hunks {
			pieces = append(pieces, git.SplitHunk(h)...)
		}
		out[i].Hunks = pieces
	}
	return out
}

// groupHunkChoices gathers the picked IDs (1-based, sorted) file by file, in table order.
func groupHunkChoices(files []git.FilePatch, rows []git.HunkRow, ids []int) []git.HunkChoice {
	var choices []git.HunkChoice
	at := map[int]int{} // file position -> its place in choices
	for _, id := range ids {
		row := rows[id-1]
		c, seen := at[row.File]
		if !seen {
			c = len(choices)
			at[row.File] = c
			choices = append(choices, git.HunkChoice{File: files[row.File]})
		}
		if row.Hunk < 0 {
			choices[c].Whole = true
		} else {
			choices[c].Hunks = append(choices[c].Hunks, row.Hunk)
		}
	}
	return choices
}

// pickHunks shows the hunks of files and asks which ones to act on (action is "stage" or
// "unstage"). It returns what was picked, grouped by file. With nothing picked, quit tells
// whether the person quit ('q') rather than choosing none ('n'); code is 1 after bad input.
func pickHunks(files []git.FilePatch, action string) (choices []git.HunkChoice, code int, quit bool) {
	for {
		rows := git.HunkRows(files)
		for i, row := range rows {
			showHunkRow(i+1, files[row.File], row)
		}
		table(fmt.Sprintf("Hunks you can %s:", action), []string{"File", "Lines", "+", "-"},
			hunkTableRows(files, rows), true)

		splittable := canSplitAny(files, rows)
		Say("DarkGray", "Syntax: separate by spaces for the listed IDs, hyphenate for the IDs in a range, prefix IDs with ^ to exclude them e.g. 1-3 5 ^2")
		switches := ""
		if splittable {
			Say("DarkGray", "Switches: you can input 's' to split hunks into smaller pieces, so you can pick more precisely")
			switches = "'s' to split, "
		}
		line, gotInput := prompt(fmt.Sprintf("Input ID(s) of hunks to %s, [blank] = all listed, 'n' for none, %s"+
			"or 'q' to quit, and press enter", action, switches))
		selection := strings.ToLower(strings.TrimSpace(line))
		if !gotInput {
			selection = "q" // input ended: quit rather than acting on everything
		}

		var ids []int
		switch selection {
		case "q":
			fmt.Println()
			fmt.Println("Quit.")
			fmt.Println()
			return nil, 0, true
		case "n":
			return nil, 0, false
		case "s":
			if splittable {
				files = splitAllHunks(files)
				fmt.Println()
				Say("DarkGray", "Hunks split into smaller pieces; the IDs below are new.")
			} else {
				fmt.Println()
				Say("Yellow", "None of these hunks can be split any further.")
			}
			continue
		case "", "a":
			for i := range rows {
				ids = append(ids, i+1)
			}
		default:
			var reason string
			ids, reason = resolveSelection(selection, len(rows))
			if reason != "" {
				ErrBlock("Error: " + reason + " Aborting.")
				return nil, 1, false
			}
			if len(ids) == 0 {
				fmt.Println()
				Say("Yellow", "No hunks remain after exclusions. Aborting.")
				fmt.Println()
				return nil, 1, false
			}
		}
		return groupHunkChoices(files, rows, ids), 0, false
	}
}

// countHunkChoices adds up the picked hunks and the files handled whole, for the summary line.
func countHunkChoices(choices []git.HunkChoice) (hunks, wholeFiles int) {
	for _, c := range choices {
		if c.Whole {
			wholeFiles++
		} else {
			hunks += len(c.Hunks)
		}
	}
	return hunks, wholeFiles
}

// // applyHunkChoices stages the picked hunks (or with reverse unstages them), one file at a time.
// // A whole-file choice runs the git command wholeFile gives for it instead. It stops at the first
// // failure; done is how many choices were completed.
// func applyHunkChoices(root string, choices []git.HunkChoice, reverse bool, wholeFile func(git.FilePatch) []string) (done int, ok bool) {
// 	verb := "Staging"
// 	if reverse {
// 		verb = "Unstaging"
// 	}
// 	for i, c := range choices {
// 		step := fmt.Sprintf("%s %d of %d", verb, i+1, len(choices))
// 		if c.Whole {
// 			args := wholeFile(c.File)
// 			Say("DarkGray", fmt.Sprintf("%s, the whole of '%s': %s", step, c.File.Path, displayCommand(args)))
// 			if !runGit(root, args...) {
// 				errBlock(fmt.Sprintf("Error: Git failed while %s '%s'. Aborting.", strings.ToLower(verb), c.file.Path))
// 				return done, false
// 			}
// 			done++
// 			continue
// 		}
// 		patch, err := c.file.withHunks(c.Hunks, reverse)
// 		if err != nil {
// 			errBlock("Error: " + err.Error() + ". Aborting.")
// 			return done, false
// 		}
// 		Say("DarkGray", fmt.Sprintf("%s, %d hunk(s) of '%s': %s", step, len(c.Hunks), c.file.Path,
// 			displayCommand(applyPatchArgs(reverse))))
// 		if out, applied := applyPatch(root, patch, reverse); !applied {
// 			errBlock(fmt.Sprintf("Error: Git couldn't apply the chosen hunks of '%s'. Aborting.", c.file.Path))
// 			if text := strings.TrimSpace(out); text != "" {
// 				Say("DarkGray", text)
// 			}
// 			return done, false
// 		}
// 		done++
// 	}
// 	return done, true
// }
