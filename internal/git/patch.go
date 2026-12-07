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
package git

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ---------- patches ----------

const noNewlineMarker = `\ No newline at end of file`

// patchFormatArgs pins down the parts of `git diff`/`git show` patch output that personal Git
// settings could otherwise change, so parseUnifiedDiff can rely on them.
var patchFormatArgs = []string{"--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/"}

// FilePatch is one file's section of a patch: its path(s) and changed hunks.
type FilePatch struct {
	GitPath
	Header     []string // the lines before the first hunk, from "diff --git" on, kept to write back
	IsNew      bool     // "new file mode": the file didn't exist before
	IsDeleted  bool     // "deleted file mode": the file is gone afterwards
	ModeChange bool     // "old mode"/"new mode": its permissions changed (e.g. it became executable)
	Binary     bool     // Git shows no line changes for binary files
	Hunks      []DiffHunk
}

// diffHunk is one "@@ -oldStart,oldCount +newStart,newCount @@ section" block.
type DiffHunk struct {
	oldStart, oldCount int
	newStart, newCount int
	section            string // the function or heading Git shows after the @@, if any
	Lines              []DiffLine
}

// Kinds of diffLine, matching the character Git puts at the start of the line.
const (
	LineContext byte = ' '
	LineAdded   byte = '+'
	LineRemoved byte = '-'
)

// diffLine is one line of a hunk. oldNo/newNo are its line numbers before/after the change;
// 0 means the line does not exist on that side.
type DiffLine struct {
	Kind         byte
	Text         string
	oldNo, newNo int
	NoNewline    bool // Git's "\ No newline at end of file" applied to this line
}

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@ ?(.*)$`)

// parseUnifiedDiff reads patch output from `git diff`/`git show` run with patchFormatArgs.
// Combined merge diffs (@@@) are not supported; compare a merge with one parent instead.
func parseUnifiedDiff(raw string) []FilePatch {
	var files []FilePatch
	var file *FilePatch
	var hunk *DiffHunk
	oldLeft, newLeft := 0, 0 // lines still expected in the current hunk
	oldNo, newNo := 0, 0
	minusPath := ""

	for _, line := range strings.Split(raw, "\n") {
		// This marker follows the line it describes, even when that was the hunk's last line.
		if hunk != nil && strings.HasPrefix(line, `\`) {
			if n := len(hunk.Lines); n > 0 {
				hunk.Lines[n-1].NoNewline = true
			}
			continue
		}
		// Inside a hunk, the counts from its header say how many lines belong to it. Counting
		// (instead of guessing from the first character) keeps a removed line such as
		// "-- a/x" from being mistaken for a file header.
		if hunk != nil && (oldLeft > 0 || newLeft > 0) {
			switch {
			case strings.HasPrefix(line, "+"):
				hunk.Lines = append(hunk.Lines, DiffLine{Kind: LineAdded, Text: line[1:], newNo: newNo})
				newNo++
				newLeft--
				continue
			case strings.HasPrefix(line, "-"):
				hunk.Lines = append(hunk.Lines, DiffLine{Kind: LineRemoved, Text: line[1:], oldNo: oldNo})
				oldNo++
				oldLeft--
				continue
			case strings.HasPrefix(line, " ") || line == "":
				text := ""
				if line != "" {
					text = line[1:]
				}
				hunk.Lines = append(hunk.Lines, DiffLine{Kind: LineContext, Text: text, oldNo: oldNo, newNo: newNo})
				oldNo++
				newNo++
				oldLeft--
				newLeft--
				continue
			}
			// Anything else means the hunk ended early; read the line as a header instead.
			oldLeft, newLeft = 0, 0
		}

		// Header lines are kept as they are, so a patch for some of the hunks can be written back.
		if file != nil && hunk == nil && line != "" && !strings.HasPrefix(line, "diff --git ") &&
			!strings.HasPrefix(line, "@@ ") {
			file.Header = append(file.Header, line)
		}

		switch {
		case strings.HasPrefix(line, "diff --git "):
			files = append(files, FilePatch{Header: []string{line}})
			file, hunk, minusPath = &files[len(files)-1], nil, ""
			file.Path = pathFromDiffGitLine(strings.TrimPrefix(line, "diff --git "))
		case file == nil:
			// Text before the first file (e.g. `git show`'s commit header) is not part of a patch.
		case strings.HasPrefix(line, "new file mode "):
			file.IsNew = true
		case strings.HasPrefix(line, "deleted file mode "):
			file.IsDeleted = true
		case strings.HasPrefix(line, "old mode "), strings.HasPrefix(line, "new mode "):
			file.ModeChange = true
		case strings.HasPrefix(line, "rename from "), strings.HasPrefix(line, "copy from "):
			_, p, _ := strings.Cut(line, " from ")
			file.Orig = UnquoteGitPath(p)
		case strings.HasPrefix(line, "rename to "), strings.HasPrefix(line, "copy to "):
			_, p, _ := strings.Cut(line, " to ")
			file.Path = UnquoteGitPath(p)
		case strings.HasPrefix(line, "--- "):
			minusPath = patchHeaderPath(line[4:], "a/")
		case strings.HasPrefix(line, "+++ "):
			// A deleted file has "+++ /dev/null"; its name is on the "---" line.
			if p := patchHeaderPath(line[4:], "b/"); p != "" {
				file.Path = p
			} else if minusPath != "" {
				file.Path = minusPath
			}
		case strings.HasPrefix(line, "Binary files ") || line == "GIT binary patch":
			file.Binary = true
		case strings.HasPrefix(line, "@@ "):
			m := hunkHeader.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			h := DiffHunk{oldCount: 1, newCount: 1, section: m[5]}
			h.oldStart, _ = strconv.Atoi(m[1])
			h.newStart, _ = strconv.Atoi(m[3])
			// A missing count means 1, as in "@@ -3 +3 @@".
			if m[2] != "" {
				h.oldCount, _ = strconv.Atoi(m[2])
			}
			if m[4] != "" {
				h.newCount, _ = strconv.Atoi(m[4])
			}
			file.Hunks = append(file.Hunks, h)
			hunk = &file.Hunks[len(file.Hunks)-1]
			oldLeft, newLeft = h.oldCount, h.newCount
			oldNo, newNo = h.oldStart, h.newStart
		}
	}
	return files
}

// pathFromDiffGitLine recovers the path from "a/<path> b/<path>" when both sides are the same,
// which covers files with no ---/+++ lines (binary or mode-only changes). Renames and quoted
// names return "" here and are filled in from later header lines.
func pathFromDiffGitLine(rest string) string {
	n := len(rest) - len("a/ b/")
	if n <= 0 || n%2 != 0 {
		return ""
	}
	n /= 2
	if !strings.HasPrefix(rest, "a/") || rest[2+n:5+n] != " b/" || rest[2:2+n] != rest[5+n:] {
		return ""
	}
	return rest[2 : 2+n]
}

// patchHeaderPath reads the path from a "---"/"+++" line; "" means /dev/null (no file).
func patchHeaderPath(field, prefix string) string {
	// Git ends the name with a tab when it contains a space.
	p := UnquoteGitPath(strings.TrimSuffix(field, "\t"))
	if p == "/dev/null" {
		return ""
	}
	return strings.TrimPrefix(p, prefix)
}

// UnquoteGitPath undoes Git's C-style quoting of unusual file names, e.g. "\"caf\\303\\251.txt\"".
func UnquoteGitPath(p string) string {
	if strings.HasPrefix(p, `"`) {
		if unquoted, err := strconv.Unquote(p); err == nil {
			return unquoted
		}
	}
	return p
}

// CanPickHunks reports whether parts of this file can be staged separately. Binary, deleted,
// renamed and copied files and permission changes are all-or-nothing, so they are staged whole.
func (f FilePatch) CanPickHunks() bool {
	return !f.Binary && !f.IsDeleted && f.Orig == "" && !f.ModeChange && len(f.Hunks) > 0
}

// changes counts the added and removed lines in a hunk.
func (h DiffHunk) Changes() (added, removed int) {
	for _, l := range h.Lines {
		switch l.Kind {
		case LineAdded:
			added++
		case LineRemoved:
			removed++
		}
	}
	return added, removed
}

// counts works out how many lines the hunk covers in the old version (unchanged and removed lines)
// and in the new version (unchanged and added lines), straight from its lines.
func (h DiffHunk) counts() (oldCount, newCount int) {
	added, removed := h.Changes()
	unchanged := len(h.Lines) - added - removed
	return unchanged + removed, unchanged + added
}

// ---------- splitting ----------

// SplitHunk breaks a hunk into smaller ones, one for each group of changes, like the 's' answer in
// `git add -p`. Each piece keeps the unchanged lines on both sides of its changes, so the lines
// between two groups appear in both pieces; withHunks joins pieces back together when both are kept.
// A hunk with only one group of changes can't be split and is returned as it is.
func SplitHunk(h DiffHunk) []DiffHunk {
	// find each group of changes as [start, end) positions in h.Lines
	type span struct{ start, end int }
	var groups []span
	for i := 0; i < len(h.Lines); {
		if h.Lines[i].Kind == LineContext {
			i++
			continue
		}
		start := i
		for i < len(h.Lines) && h.Lines[i].Kind != LineContext {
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
		from, to := 0, len(h.Lines)
		if g > 0 {
			from = groups[g-1].end
		}
		if g < len(groups)-1 {
			to = groups[g+1].start
		}
		piece := DiffHunk{section: h.section, Lines: append([]DiffLine(nil), h.Lines[from:to]...)}
		// each line knows its own line numbers (0 = not on that side); the piece starts at the first
		for _, l := range piece.Lines {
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

// withHunks builds a patch for this file holding only the chosen hunks (positions in f.Hunks),
// ready to give to `git apply --cached`.
//
// Leaving a hunk out moves the lines below it, so the line numbers of later hunks are worked out
// again. One side of the patch has to stay true to what is in the staging area now:
//   - staging (reverse false): the staging area holds the old version, so the old numbers are kept
//     and the new ones are recalculated;
//   - unstaging (reverse true, for `git apply --cached --reverse`): the staging area holds the new
//     version, so the new numbers are kept and the old ones are recalculated.
func (f FilePatch) withHunks(keep []int, reverse bool) (string, error) {
	if !f.CanPickHunks() {
		return "", fmt.Errorf("'%s' can only be staged as a whole file", f.Path)
	}
	chosen := append([]int(nil), keep...)
	sort.Ints(chosen)
	var kept []DiffHunk
	for i, k := range chosen {
		if k < 0 || k >= len(f.Hunks) {
			return "", fmt.Errorf("hunk %d doesn't exist; '%s' has %d", k+1, f.Path, len(f.Hunks))
		}
		if i > 0 && k == chosen[i-1] {
			continue // the same hunk chosen twice
		}
		kept = append(kept, f.Hunks[k])
	}
	if len(kept) == 0 {
		return "", fmt.Errorf("no hunks were chosen for '%s'", f.Path)
	}
	kept, err := joinOverlappingHunks(kept, reverse)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	for _, line := range f.Header {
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
		for _, l := range h.Lines {
			b.WriteString(string(l.Kind) + l.Text + "\n")
			if l.NoNewline {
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
			return l.Kind != LineRemoved
		}
		return l.Kind != LineAdded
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
		for skip < len(next.Lines) && dropped < overlap {
			if next.Lines[skip].Kind != LineContext {
				return nil, fmt.Errorf("hunks starting at lines %d and %d overlap", fixedStart(*last), fixedStart(next))
			}
			if onFixedSide(next.Lines[skip]) {
				dropped++
			}
			skip++
		}
		// copy first, so appending can't write into memory shared with the original hunk's lines
		last.Lines = append(append([]DiffLine(nil), last.Lines...), next.Lines[skip:]...)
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
	out, ok := Git(root, hunkDiffArgs(paths, staged)...)
	if !ok {
		return nil, false
	}
	return parseUnifiedDiff(out), true
}

// applyPatch stages a patch made by withHunks (or, with reverse, unstages it). On failure the
// returned text is git's explanation.
func applyPatch(root, patch string, reverse bool) (string, bool) {
	return GitInput(root, patch, applyPatchArgs(reverse)...)
}
