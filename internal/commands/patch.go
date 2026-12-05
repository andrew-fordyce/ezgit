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
	"sort"
	"strconv"
	"strings"
)

// CanPickHunks reports whether parts of this file can be staged separately. Binary, deleted,
// renamed and copied files and permission changes are all-or-nothing, so they are staged whole.
func (f FilePatch) CanPickHunks() bool {
	return !f.Binary && !f.IsDeleted && f.Orig == "" && !f.ModeChange && len(f.Hunks) > 0
}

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

// changes counts the added and removed lines in a hunk.
func (h DiffHunk) Changes() (added, removed int) {
	for _, l := range h.lines {
		switch l.kind {
		case lineAdded:
			added++
		case lineRemoved:
			removed++
		}
	}
	return added, removed
}

// counts works out how many lines the hunk covers in the old version (unchanged and removed lines)
// and in the new version (unchanged and added lines), straight from its lines.
func (h DiffHunk) counts() (oldCount, newCount int) {
	added, removed := h.Changes()
	unchanged := len(h.lines) - added - removed
	return unchanged + removed, unchanged + added
}

// ---------- splitting ----------

// SplitHunk breaks a hunk into smaller ones, one for each group of changes, like the 's' answer in
// `git add -p`. Each piece keeps the unchanged lines on both sides of its changes, so the lines
// between two groups appear in both pieces; withHunks joins pieces back together when both are kept.
// A hunk with only one group of changes can't be split and is returned as it is.
func SplitHunk(h DiffHunk) []DiffHunk {
	// find each group of changes as [start, end) positions in h.lines
	type span struct{ start, end int }
	var groups []span
	for i := 0; i < len(h.lines); {
		if h.lines[i].kind == lineContext {
			i++
			continue
		}
		start := i
		for i < len(h.lines) && h.lines[i].kind != lineContext {
			i++
		}
		groups = append(groups, span{start, i})
	}
	if len(groups) < 2 {
		return []DiffHunk{h}
	}

	pieces := make([]DiffHunk, 0, len(groups))
	for g := range groups {
		// the piece reaches back to the end of the previous group and forward to the next one
		from, to := 0, len(h.lines)
		if g > 0 {
			from = groups[g-1].end
		}
		if g < len(groups)-1 {
			to = groups[g+1].start
		}
		piece := DiffHunk{section: h.section, lines: append([]DiffLine(nil), h.lines[from:to]...)}
		// each line knows its own line numbers (0 = not on that side); the piece starts at the first
		for _, l := range piece.lines {
			if piece.oldStart == 0 && l.oldNo > 0 {
				piece.oldStart = l.oldNo
			}
			if piece.newStart == 0 && l.newNo > 0 {
				piece.newStart = l.newNo
			}
		}
		if piece.oldStart == 0 || piece.newStart == 0 {
			return []DiffHunk{h} // can't happen: a piece always has unchanged lines next to it
		}
		piece.oldCount, piece.newCount = piece.counts()
		pieces = append(pieces, piece)
	}
	return pieces
}

// ---------- building ----------

// withHunks builds a patch for this file holding only the chosen hunks (positions in f.hunks),
// ready to give to `git apply --cached`.
//
// Leaving a hunk out moves the lines below it, so the line numbers of later hunks are worked out
// again. One side of the patch has to stay true to what is in the staging area now:
//   - staging (reverse false): the staging area holds the old version, so the old numbers are kept
//     and the new ones are recalculated;
//   - unstaging (reverse true, for `git apply --cached --reverse`): the staging area holds the new
//     version, so the new numbers are kept and the old ones are recalculated.
func (f FilePatch) withHunks(keep []int, reverse bool) (string, error) {
	if !f.canPickHunks() {
		return "", fmt.Errorf("'%s' can only be staged as a whole file", f.path)
	}
	chosen := append([]int(nil), keep...)
	sort.Ints(chosen)
	var kept []DiffHunk
	for i, k := range chosen {
		if k < 0 || k >= len(f.hunks) {
			return "", fmt.Errorf("hunk %d doesn't exist; '%s' has %d", k+1, f.path, len(f.hunks))
		}
		if i > 0 && k == chosen[i-1] {
			continue // the same hunk chosen twice
		}
		kept = append(kept, f.hunks[k])
	}
	if len(kept) == 0 {
		return "", fmt.Errorf("no hunks were chosen for '%s'", f.path)
	}
	kept, err := joinOverlappingHunks(kept, reverse)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	for _, line := range f.header {
		b.WriteString(line + "\n")
	}
	offset := 0 // how far the recalculated side has moved, from the hunks written so far
	for _, h := range kept {
		oldCount, newCount := h.counts()
		oldStart, newStart := h.oldStart, h.newStart
		if reverse {
			oldStart = shiftedStart(newStart, newCount, oldCount, offset)
			offset += oldCount - newCount
		} else {
			newStart = shiftedStart(oldStart, oldCount, newCount, offset)
			offset += newCount - oldCount
		}
		b.WriteString("@@ -" + hunkRange(oldStart, oldCount) + " +" + hunkRange(newStart, newCount) + " @@")
		if h.section != "" {
			b.WriteString(" " + h.section)
		}
		b.WriteString("\n")
		for _, l := range h.lines {
			b.WriteString(string(l.kind) + l.text + "\n")
			if l.noNewline {
				b.WriteString(noNewlineMarker + "\n")
			}
		}
	}
	return b.String(), nil
}

// shiftedStart works out where a hunk starts on the recalculated side, from where it starts on the
// kept side. Git names the line *before* the change when a side of a hunk has no lines at all (an
// insertion has no old lines, a deletion no new ones), which is why there are the two adjustments.
func shiftedStart(start, count, otherCount, offset int) int {
	s := start + offset
	if count == 0 {
		s++
	}
	if otherCount == 0 {
		s--
	}
	return s
}

// hunkRange writes a hunk header range the way git does: "10,4", or just "10" for a single line.
func hunkRange(start, count int) string {
	if count == 1 {
		return strconv.Itoa(start)
	}
	return strconv.Itoa(start) + "," + strconv.Itoa(count)
}

// joinOverlappingHunks merges kept hunks that share lines, which happens when two pieces of a split
// hunk are both kept: the unchanged lines between them appear in both, and git apply needs them once.
// Positions are compared on the side that stays fixed (see withHunks).
func joinOverlappingHunks(hunks []DiffHunk, reverse bool) ([]DiffHunk, error) {
	// fixedStart and fixedCount give a hunk's position on the fixed side; onFixedSide says
	// whether a line is part of that side
	fixedStart := func(h DiffHunk) int {
		if reverse {
			return h.newStart
		}
		return h.oldStart
	}
	fixedCount := func(h DiffHunk) int {
		oldCount, newCount := h.counts()
		if reverse {
			return newCount
		}
		return oldCount
	}
	onFixedSide := func(l DiffLine) bool {
		if reverse {
			return l.kind != lineRemoved
		}
		return l.kind != lineAdded
	}

	out := []DiffHunk{hunks[0]}
	for _, next := range hunks[1:] {
		last := &out[len(out)-1]
		overlap := fixedStart(*last) + fixedCount(*last) - fixedStart(next)
		if fixedCount(*last) == 0 || overlap <= 0 {
			out = append(out, next)
			continue
		}
		// drop the shared lines from the start of next; they must all be unchanged lines
		skip, dropped := 0, 0
		for skip < len(next.lines) && dropped < overlap {
			if next.lines[skip].kind != lineContext {
				return nil, fmt.Errorf("hunks starting at lines %d and %d overlap", fixedStart(*last), fixedStart(next))
			}
			if onFixedSide(next.lines[skip]) {
				dropped++
			}
			skip++
		}
		// copy first, so appending can't write into memory shared with the original hunk's lines
		last.lines = append(append([]diffLine(nil), last.lines...), next.lines[skip:]...)
		last.oldCount, last.newCount = last.counts()
	}
	return out, nil
}

// ---------- git commands ----------

// hunkDiffArgs is the git diff command that lists the hunks of some files: their unstaged changes,
// or with staged their staged ones. patchFormatArgs makes the output predictable whatever the
// person's settings, and core.quotepath=off leaves non-English file names readable. The rest keep
// the patch something git apply can take back: -U3 asks for the usual 3 unchanged lines around each
// change, --no-textconv shows the real file contents rather than a converted view of them, and
// --no-renames shows a moved file as a deletion and a new file rather than pairing them up.
func hunkDiffArgs(paths []string, staged bool) []string {
	args := append([]string{"-c", "core.quotepath=off", "diff"}, patchFormatArgs...)
	args = append(args, "-U3", "--no-textconv", "--no-renames")
	if staged {
		args = append(args, "--cached")
	}
	return append(append(args, "--"), paths...)
}

// applyPatchArgs is the git apply command that stages a patch read from standard input ("-").
// --cached changes only the staging area, never your files. --recount lets git count the lines in
// each hunk itself. With reverse, the patch is taken back out instead (for unstaging).
func applyPatchArgs(reverse bool) []string {
	args := []string{"apply", "--cached", "--recount", "--whitespace=nowarn"}
	if reverse {
		args = append(args, "--reverse")
	}
	return append(args, "-")
}

// intentToAddArgs marks new files as "going to be added" without staging their contents, so that
// `git diff` shows them as hunks that can be staged one at a time.
func intentToAddArgs(paths []string) []string {
	return append([]string{"add", "--intent-to-add", "--"}, paths...)
}

// fileHunks reads the patches of some files (a folder covers every file in it): their unstaged
// changes, or with staged their staged ones. Files with nothing to show are left out. ok is false
// if git failed.
func fileHunks(root string, paths []string, staged bool) ([]FilePatch, bool) {
	out, ok := git(root, hunkDiffArgs(paths, staged)...)
	if !ok {
		return nil, false
	}
	return parseUnifiedDiff(out), true
}

// applyPatch stages a patch made by withHunks (or, with reverse, unstages it). On failure the
// returned text is git's explanation.
func applyPatch(root, patch string, reverse bool) (string, bool) {
	return gitInput(root, patch, applyPatchArgs(reverse)...)
}
