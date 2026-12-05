package git

import (
	"regexp"
	"strconv"
	"strings"
)

// ---------- patches ----------

// patchFormatArgs pins down the parts of `git diff`/`git show` patch output that personal Git
// settings could otherwise change, so parseUnifiedDiff can rely on them.
var patchFormatArgs = []string{"--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/"}

// filePatch is one file's section of a patch: its path(s) and changed hunks.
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
			if n := len(hunk.lines); n > 0 {
				hunk.lines[n-1].noNewline = true
			}
			continue
		}
		// Inside a hunk, the counts from its header say how many lines belong to it. Counting
		// (instead of guessing from the first character) keeps a removed line such as
		// "-- a/x" from being mistaken for a file header.
		if hunk != nil && (oldLeft > 0 || newLeft > 0) {
			switch {
			case strings.HasPrefix(line, "+"):
				hunk.lines = append(hunk.lines, diffLine{kind: lineAdded, text: line[1:], newNo: newNo})
				newNo++
				newLeft--
				continue
			case strings.HasPrefix(line, "-"):
				hunk.lines = append(hunk.lines, diffLine{kind: lineRemoved, text: line[1:], oldNo: oldNo})
				oldNo++
				oldLeft--
				continue
			case strings.HasPrefix(line, " ") || line == "":
				text := ""
				if line != "" {
					text = line[1:]
				}
				hunk.lines = append(hunk.lines, diffLine{kind: lineContext, text: text, oldNo: oldNo, newNo: newNo})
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
			file.header = append(file.header, line)
		}

		switch {
		case strings.HasPrefix(line, "diff --git "):
			files = append(files, FilePatch{header: []string{line}})
			file, hunk, minusPath = &files[len(files)-1], nil, ""
			file.path = pathFromDiffGitLine(strings.TrimPrefix(line, "diff --git "))
		case file == nil:
			// Text before the first file (e.g. `git show`'s commit header) is not part of a patch.
		case strings.HasPrefix(line, "new file mode "):
			file.isNew = true
		case strings.HasPrefix(line, "deleted file mode "):
			file.isDeleted = true
		case strings.HasPrefix(line, "old mode "), strings.HasPrefix(line, "new mode "):
			file.modeChange = true
		case strings.HasPrefix(line, "rename from "), strings.HasPrefix(line, "copy from "):
			_, p, _ := strings.Cut(line, " from ")
			file.orig = unquoteGitPath(p)
		case strings.HasPrefix(line, "rename to "), strings.HasPrefix(line, "copy to "):
			_, p, _ := strings.Cut(line, " to ")
			file.path = unquoteGitPath(p)
		case strings.HasPrefix(line, "--- "):
			minusPath = patchHeaderPath(line[4:], "a/")
		case strings.HasPrefix(line, "+++ "):
			// A deleted file has "+++ /dev/null"; its name is on the "---" line.
			if p := patchHeaderPath(line[4:], "b/"); p != "" {
				file.path = p
			} else if minusPath != "" {
				file.path = minusPath
			}
		case strings.HasPrefix(line, "Binary files ") || line == "GIT binary patch":
			file.binary = true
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
			file.hunks = append(file.hunks, h)
			hunk = &file.hunks[len(file.hunks)-1]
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
	p := unquoteGitPath(strings.TrimSuffix(field, "\t"))
	if p == "/dev/null" {
		return ""
	}
	return strings.TrimPrefix(p, prefix)
}

// unquoteGitPath undoes Git's C-style quoting of unusual file names, e.g. "\"caf\\303\\251.txt\"".
func unquoteGitPath(p string) string {
	if strings.HasPrefix(p, `"`) {
		if unquoted, err := strconv.Unquote(p); err == nil {
			return unquoted
		}
	}
	return p
}
