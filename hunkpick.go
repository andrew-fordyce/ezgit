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

// --- Part 1: rows & line ranges ---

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

// --- Part 2: display & splitting ---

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

// --- Part 3: selection & applying ---

func groupHunkChoices(files []filePatch, rows []hunkRow, ids []int) []hunkChoice {
	// group 1-based IDs by file in table order, setting whole or appending hunk indices.
	return nil
}

func pickHunks(files []filePatch, action string) (choices []hunkChoice, code int, quit bool) {
	// loop showing previews + table, handle q/n/s/a/selection, return grouped choices.
	return nil, 1, true
}

func applyHunkChoices(root string, choices []hunkChoice, reverse bool, wholeFile func(filePatch) []string) (done int, ok bool) {
	// apply whole-file git commands or hunk patches per choice; stop on first error.
	return 0, false
}

func countHunkChoices(choices []hunkChoice) (hunks, wholeFiles int) {
	// tally hunk count and whole-file count across choices.
	return 0, 0
}