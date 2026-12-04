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

// hunkRow is one row of the hunk table: one hunk of a file, or a whole file that can only be
// staged (or unstaged) in one go.
type hunkRow struct {
	file int // position in the files being picked from
	hunk int // position in that file's hunks; -1 means the whole file
}

// hunkChoice is what was picked from one file: some of its hunks, or the whole file.
type hunkChoice struct {
	file  git.FilePatch
	hunks []int // positions in file.hunks, when whole is false
	whole bool
}

// hunkRows lists the table rows, file by file: one per hunk, or one for a file that has to be
// handled whole.
func hunkRows(files []git.FilePatch) []hunkRow {
	var rows []hunkRow
	for f, file := range files {
		if !file.canPickHunks() {
			rows = append(rows, hunkRow{file: f, hunk: -1})
			continue
		}
		for h := range file.hunks {
			rows = append(rows, hunkRow{file: f, hunk: h})
		}
	}
	return rows
}

// wholeFileReason says in a few words why a file can't be picked from hunk by hunk.
func wholeFileReason(f git.FilePatch) string {
	switch {
	case f.binary:
		return "binary file"
	case f.isDeleted:
		return "deleted file"
	case f.orig != "":
		return "renamed file"
	case f.modeChange:
		return "permissions changed"
	default:
		return "no line changes" // for example a new, empty file
	}
}

// hunkLines describes where a hunk is in the newer version of the file (the one on disk when
// staging, the staged one when unstaging), e.g. "10-14". A hunk that only removes lines has no
// lines left there, so it says which line the removal comes after.
func hunkLines(h git.DiffHunk) string {
	switch {
	case h.newCount == 0 && h.newStart == 0:
		return "at the start"
	case h.newCount == 0:
		return "after " + strconv.Itoa(h.newStart)
	case h.newCount == 1:
		return strconv.Itoa(h.newStart)
	default:
		return strconv.Itoa(h.newStart) + "-" + strconv.Itoa(h.newStart+h.newCount-1)
	}
}

// showHunkRow prints one row's preview: the hunk's lines in colour (green added, red removed), or
// for a whole-file row just why it can't be split.
func showHunkRow(id int, file git.FilePatch, row hunkRow) {
	fmt.Println()
	if row.hunk < 0 {
		say("Cyan", fmt.Sprintf("ID %d: %s - whole file only (%s)", id, file.path, wholeFileReason(file)))
		return
	}
	h := file.hunks[row.hunk]
	added, removed := h.changes()
	say("Cyan", fmt.Sprintf("ID %d: %s, line(s) %s (+%d -%d)", id, file.path, hunkLines(h), added, removed))
	for i, l := range h.lines {
		if i == maxHunkPreview {
			say("DarkGray", fmt.Sprintf("... %d more line(s) not shown", len(h.lines)-i))
			break
		}
		color := "DarkGray"
		switch l.kind {
		case lineAdded:
			color = "Green"
		case lineRemoved:
			color = "Red"
		}
		say(color, string(l.kind)+strings.TrimRight(l.text, "\r"))
		if l.noNewline {
			say("DarkGray", noNewlineMarker)
		}
	}
}

// hunkTableRows turns the rows into table cells: file, lines, and how many lines were added and
// removed.
func hunkTableRows(files []git.FilePatch, rows []hunkRow) [][]cell {
	cells := make([][]cell, len(rows))
	for i, row := range rows {
		file := files[row.file]
		var added, removed int
		lines := "whole file (" + wholeFileReason(file) + ")"
		if row.hunk >= 0 {
			added, removed = file.hunks[row.hunk].changes()
			lines = hunkLines(file.hunks[row.hunk])
		} else {
			for _, h := range file.hunks {
				a, r := h.changes()
				added, removed = added+a, removed+r
			}
		}
		plus, minus := strconv.Itoa(added), strconv.Itoa(removed)
		if file.binary {
			plus, minus = "-", "-"
		}
		cells[i] = []cell{{file.path, ""}, {lines, "Cyan"}, {plus, "Green"}, {minus, "Red"}}
	}
	return cells
}

// canSplitAny reports whether any hunk in the table has more than one group of changes, so 's'
// would make a difference.
func canSplitAny(files []git.FilePatch, rows []hunkRow) bool {
	for _, row := range rows {
		if row.hunk >= 0 && len(splitHunk(files[row.file].hunks[row.hunk])) > 1 {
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
		if !file.canPickHunks() {
			continue
		}
		var pieces []diffHunk
		for _, h := range file.hunks {
			pieces = append(pieces, splitHunk(h)...)
		}
		out[i].hunks = pieces
	}
	return out
}

// groupHunkChoices gathers the picked IDs (1-based, sorted) file by file, in table order.
func groupHunkChoices(files []git.FilePatch, rows []hunkRow, ids []int) []hunkChoice {
	var choices []hunkChoice
	at := map[int]int{} // file position -> its place in choices
	for _, id := range ids {
		row := rows[id-1]
		c, seen := at[row.file]
		if !seen {
			c = len(choices)
			at[row.file] = c
			choices = append(choices, hunkChoice{file: files[row.file]})
		}
		if row.hunk < 0 {
			choices[c].whole = true
		} else {
			choices[c].hunks = append(choices[c].hunks, row.hunk)
		}
	}
	return choices
}

// pickHunks shows the hunks of files and asks which ones to act on (action is "stage" or
// "unstage"). It returns what was picked, grouped by file. With nothing picked, quit tells
// whether the person quit ('q') rather than choosing none ('n'); code is 1 after bad input.
func pickHunks(files []git.FilePatch, action string) (choices []hunkChoice, code int, quit bool) {
	for {
		rows := hunkRows(files)
		for i, row := range rows {
			showHunkRow(i+1, files[row.file], row)
		}
		table(fmt.Sprintf("Hunks you can %s:", action), []string{"File", "Lines", "+", "-"},
			hunkTableRows(files, rows), true)

		splittable := canSplitAny(files, rows)
		say("DarkGray", "Syntax: separate by spaces for the listed IDs, hyphenate for the IDs in a range, prefix IDs with ^ to exclude them e.g. 1-3 5 ^2")
		switches := ""
		if splittable {
			say("DarkGray", "Switches: you can input 's' to split hunks into smaller pieces, so you can pick more precisely")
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
				say("DarkGray", "Hunks split into smaller pieces; the IDs below are new.")
			} else {
				fmt.Println()
				say("Yellow", "None of these hunks can be split any further.")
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
				errBlock("Error: " + reason + " Aborting.")
				return nil, 1, false
			}
			if len(ids) == 0 {
				fmt.Println()
				say("Yellow", "No hunks remain after exclusions. Aborting.")
				fmt.Println()
				return nil, 1, false
			}
		}
		return groupHunkChoices(files, rows, ids), 0, false
	}
}

// applyHunkChoices stages the picked hunks (or with reverse unstages them), one file at a time.
// A whole-file choice runs the git command wholeFile gives for it instead. It stops at the first
// failure; done is how many choices were completed.
func applyHunkChoices(root string, choices []hunkChoice, reverse bool, wholeFile func(git.FilePatch) []string) (done int, ok bool) {
	verb := "Staging"
	if reverse {
		verb = "Unstaging"
	}
	for i, c := range choices {
		step := fmt.Sprintf("%s %d of %d", verb, i+1, len(choices))
		if c.whole {
			args := wholeFile(c.file)
			say("DarkGray", fmt.Sprintf("%s, the whole of '%s': %s", step, c.file.path, displayCommand(args)))
			if !runGit(root, args...) {
				errBlock(fmt.Sprintf("Error: Git failed while %s '%s'. Aborting.", strings.ToLower(verb), c.file.path))
				return done, false
			}
			done++
			continue
		}
		patch, err := c.file.withHunks(c.hunks, reverse)
		if err != nil {
			errBlock("Error: " + err.Error() + ". Aborting.")
			return done, false
		}
		say("DarkGray", fmt.Sprintf("%s, %d hunk(s) of '%s': %s", step, len(c.hunks), c.file.path,
			displayCommand(applyPatchArgs(reverse))))
		if out, applied := applyPatch(root, patch, reverse); !applied {
			errBlock(fmt.Sprintf("Error: Git couldn't apply the chosen hunks of '%s'. Aborting.", c.file.path))
			if text := strings.TrimSpace(out); text != "" {
				say("DarkGray", text)
			}
			return done, false
		}
		done++
	}
	return done, true
}

// countHunkChoices adds up the picked hunks and the files handled whole, for the summary line.
func countHunkChoices(choices []hunkChoice) (hunks, wholeFiles int) {
	for _, c := range choices {
		if c.whole {
			wholeFiles++
		} else {
			hunks += len(c.hunks)
		}
	}
	return hunks, wholeFiles
}
