// hunkpick.go - the hunk table shared by `ezgit add -p` and `ezgit unstage -p`.
package main

import (
	"fmt"
	"strconv"
	"strings"
)

const maxHunkPreview = 60

type hunkRow struct {
	file int
	hunk int // -1 means the whole file
}

type hunkChoice struct {
	file  filePatch
	hunks []int
	whole bool
}

// --- rows & line ranges ---

func hunkRows(files []filePatch) []hunkRow {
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

func wholeFileReason(f filePatch) string {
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

func hunkLines(h diffHunk) string {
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

// --- display & splitting ---

func showHunkRow(id int, file filePatch, row hunkRow) {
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

func hunkTableRows(files []filePatch, rows []hunkRow) [][]cell {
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

func canSplitAny(files []filePatch, rows []hunkRow) bool {
	for _, row := range rows {
		if row.hunk >= 0 && len(splitHunk(files[row.file].hunks[row.hunk])) > 1 {
			return true
		}
	}
	return false
}

func splitAllHunks(files []filePatch) []filePatch {
	out := make([]filePatch, len(files))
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

// --- selection & applying ---

func groupHunkChoices(files []filePatch, rows []hunkRow, ids []int) []hunkChoice {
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

func pickHunks(files []filePatch, action string) (choices []hunkChoice, code int, quit bool) {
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

func applyHunkChoices(root string, choices []hunkChoice, reverse bool, wholeFile func(filePatch) []string) (done int, ok bool) {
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