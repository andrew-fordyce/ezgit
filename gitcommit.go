package main

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ---------- people and times ----------

// person is someone recorded by Git: a commit's author or committer, or a tag's tagger.
type person struct {
	name, email string
	when        time.Time
}

// parseGitTime reads Git's strict ISO 8601 dates (%aI, %cI, :iso-strict). A missing or
// unreadable date gives the zero time.
func parseGitTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}
	}
	return t
}

// parseGitZone reads a Git timezone offset such as "+1300" or "-0530".
func parseGitZone(tz string) *time.Location {
	if len(tz) != 5 || (tz[0] != '+' && tz[0] != '-') {
		return time.UTC
	}
	hours, errH := strconv.Atoi(tz[1:3])
	minutes, errM := strconv.Atoi(tz[3:5])
	if errH != nil || errM != nil {
		return time.UTC
	}
	offset := hours*3600 + minutes*60
	if tz[0] == '-' {
		offset = -offset
	}
	return time.FixedZone(tz, offset)
}

// ---------- commit details ----------

// commitDetail is everything about one commit, as `show` needs it. commitInfo stays the lighter
// model for lists; summary converts between them.
type commitDetail struct {
	hash, shortHash   string
	parents           []string // full hashes: none for a root commit, two or more for a merge
	author, committer person
	decoration        string // refs pointing here, e.g. "HEAD -> main, origin/main"
	subject, body     string
	files             []fileDelta // compared with the first parent
}

// commitDetailFormat puts NUL between fields and the body last, so a message can contain
// anything (including the "::" that the list format uses).
const commitDetailFormat = "%H%x00%h%x00%P%x00%an%x00%ae%x00%aI%x00%cn%x00%ce%x00%cI%x00%D%x00%s%x00%b"

const commitDetailFieldCount = 12

// parseCommitDetail reads one commit written with commitDetailFormat.
func parseCommitDetail(raw string) (commitDetail, bool) {
	p := strings.SplitN(raw, "\x00", commitDetailFieldCount)
	if len(p) < commitDetailFieldCount || strings.TrimSpace(p[0]) == "" {
		return commitDetail{}, false
	}
	return commitDetail{
		hash:       strings.TrimSpace(p[0]),
		shortHash:  p[1],
		parents:    strings.Fields(p[2]),
		author:     person{name: p[3], email: p[4], when: parseGitTime(p[5])},
		committer:  person{name: p[6], email: p[7], when: parseGitTime(p[8])},
		decoration: p[9],
		subject:    p[10],
		body:       strings.TrimRight(p[11], "\r\n"),
	}, true
}

// isMerge reports whether the commit has more than one parent.
func (c commitDetail) isMerge() bool { return len(c.parents) > 1 }

// summary converts to the commitInfo used by commit tables and pickers.
func (c commitDetail) summary() commitInfo {
	return commitInfo{
		hash:          c.shortHash,
		date:          c.author.when,
		author:        c.author.name,
		decoration:    c.decoration,
		rawDecoration: c.decoration,
		message:       c.subject,
	}
}

// readCommitDetail loads a commit and the files it changed. revision can be anything Git
// accepts, such as a hash, branch, tag, or "HEAD~2".
func readCommitDetail(root, revision string) (commitDetail, bool) {
	// `log -1` rather than `show`, which would also print a tag's own header for a tag name.
	out, ok := git(root, "log", "-1", "--no-color", "--format="+commitDetailFormat, revision)
	if !ok {
		return commitDetail{}, false
	}
	detail, ok := parseCommitDetail(out)
	if !ok {
		return commitDetail{}, false
	}
	detail.files, ok = commitFiles(root, detail.hash, detail.parents)
	return detail, ok
}

// commitFiles lists the files a commit changed, with line counts. A merge is compared with its
// first parent, which is what was merged into; a root commit is compared with an empty tree.
func commitFiles(root, hash string, parents []string) ([]fileDelta, bool) {
	diffTreeArgs := func(format string) []string {
		args := []string{"diff-tree", "-r", "-M", "--no-commit-id", format, "-z"}
		if len(parents) == 0 {
			return append(args, "--root", hash)
		}
		return append(args, parents[0], hash)
	}
	names, ok := git(root, diffTreeArgs("--name-status")...)
	if !ok {
		return nil, false
	}
	counts, ok := git(root, diffTreeArgs("--numstat")...)
	if !ok {
		return nil, false
	}
	files := parseGitNameStatusZ(names)
	stats := parseGitNumstat(counts)
	for i := range files {
		if s, found := stats[files[i].path]; found {
			files[i].ins, files[i].del, files[i].binary = s.insertions, s.deletions, s.binary
		}
	}
	return files, true
}

// ---------- patches ----------

// patchFormatArgs pins down the parts of `git diff`/`git show` patch output that personal Git
// settings could otherwise change, so parseUnifiedDiff can rely on them.
var patchFormatArgs = []string{"--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/"}

// filePatch is one file's section of a patch: its path(s) and changed hunks.
type filePatch struct {
	gitPath
	header     []string // the lines before the first hunk, from "diff --git" on, kept to write back
	isNew      bool     // "new file mode": the file didn't exist before
	isDeleted  bool     // "deleted file mode": the file is gone afterwards
	modeChange bool     // "old mode"/"new mode": its permissions changed (e.g. it became executable)
	binary     bool     // Git shows no line changes for binary files
	hunks      []diffHunk
}

// diffHunk is one "@@ -oldStart,oldCount +newStart,newCount @@ section" block.
type diffHunk struct {
	oldStart, oldCount int
	newStart, newCount int
	section            string // the function or heading Git shows after the @@, if any
	lines              []diffLine
}

// Kinds of diffLine, matching the character Git puts at the start of the line.
const (
	lineContext byte = ' '
	lineAdded   byte = '+'
	lineRemoved byte = '-'
)

// diffLine is one line of a hunk. oldNo/newNo are its line numbers before/after the change;
// 0 means the line does not exist on that side.
type diffLine struct {
	kind         byte
	text         string
	oldNo, newNo int
	noNewline    bool // Git's "\ No newline at end of file" applied to this line
}

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@ ?(.*)$`)

// parseUnifiedDiff reads patch output from `git diff`/`git show` run with patchFormatArgs.
// Combined merge diffs (@@@) are not supported; compare a merge with one parent instead.
func parseUnifiedDiff(raw string) []filePatch {
	var files []filePatch
	var file *filePatch
	var hunk *diffHunk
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
			files = append(files, filePatch{header: []string{line}})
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
			h := diffHunk{oldCount: 1, newCount: 1, section: m[5]}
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

// ---------- blame ----------

// blameCommit is a commit that last changed one or more lines of a blamed file. It is shared
// by all of that commit's lines.
type blameCommit struct {
	hash              string
	author, committer person
	summary           string // the commit subject
	boundary          bool   // the oldest commit blame looked at; lines may be older still
}

// blameLine is one line of the file and the commit it came from.
type blameLine struct {
	commit    *blameCommit
	origLine  int    // line number in that commit
	finalLine int    // line number in the blamed version of the file
	filename  string // the file's name in that commit, which differs after a rename
	text      string
}

// parseBlamePorcelain reads `git blame --porcelain` (or --line-porcelain) output. Git describes
// each commit in full only the first time it appears, so later lines reuse the same blameCommit.
func parseBlamePorcelain(raw string) []blameLine {
	var lines []blameLine
	commits := map[string]*blameCommit{}
	var current *blameCommit
	var pending blameLine
	filenames := map[string]string{} // latest filename seen for each commit
	expectHeader := true

	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "\t") {
			pending.text = line[1:]
			pending.commit = current
			if current != nil {
				pending.filename = filenames[current.hash]
			}
			lines = append(lines, pending)
			expectHeader = true
			continue
		}
		if line == "" {
			continue
		}
		if expectHeader {
			// "<hash> <original line> <final line> [<lines in group>]"
			fields := strings.Fields(line)
			if len(fields) < 3 {
				continue
			}
			current = commits[fields[0]]
			if current == nil {
				current = &blameCommit{hash: fields[0]}
				commits[fields[0]] = current
			}
			pending = blameLine{}
			pending.origLine, _ = strconv.Atoi(fields[1])
			pending.finalLine, _ = strconv.Atoi(fields[2])
			expectHeader = false
			continue
		}
		if current == nil {
			continue
		}
		key, value, _ := strings.Cut(line, " ")
		switch key {
		case "author":
			current.author.name = value
		case "author-mail":
			current.author.email = strings.Trim(value, "<>")
		case "author-time":
			current.author.when = unixTime(value)
		case "author-tz":
			current.author.when = current.author.when.In(parseGitZone(value))
		case "committer":
			current.committer.name = value
		case "committer-mail":
			current.committer.email = strings.Trim(value, "<>")
		case "committer-time":
			current.committer.when = unixTime(value)
		case "committer-tz":
			current.committer.when = current.committer.when.In(parseGitZone(value))
		case "summary":
			current.summary = value
		case "boundary":
			current.boundary = true
		case "filename":
			filenames[current.hash] = value
		}
	}
	return lines
}

// unixTime reads seconds since 1970, as blame reports times.
func unixTime(seconds string) time.Time {
	n, err := strconv.ParseInt(seconds, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// isUncommitted reports whether these lines aren't in any commit yet. When the working tree
// version is blamed, Git gives such lines the all-zero hash "0000000000000000000000000000000000000000".
func (c *blameCommit) isUncommitted() bool {
	return c != nil && c.hash != "" && strings.Trim(c.hash, "0") == ""
}

// blameBlock is a run of neighbouring lines that came from the same commit, which is how blame
// is usually shown: the commit once, then its lines.
type blameBlock struct {
	commit             *blameCommit
	startLine, endLine int // first and last line numbers in the blamed file (inclusive)
	lines              []blameLine
}

// groupBlame joins neighbouring lines from the same commit into blocks, in file order.
func groupBlame(lines []blameLine) []blameBlock {
	var blocks []blameBlock
	for _, l := range lines {
		// carry on the last block only if it's the same commit and this line follows straight on
		if n := len(blocks); n > 0 && blocks[n-1].commit == l.commit && blocks[n-1].endLine+1 == l.finalLine {
			blocks[n-1].endLine = l.finalLine
			blocks[n-1].lines = append(blocks[n-1].lines, l)
			continue
		}
		blocks = append(blocks, blameBlock{commit: l.commit, startLine: l.finalLine, endLine: l.finalLine, lines: []blameLine{l}})
	}
	return blocks
}

// blameRequest describes one `git blame`.
type blameRequest struct {
	revision string // blame the file as it was in this commit; "" means the working tree version
	path     string
	// only blame lines lineStart to lineEnd (1-based, inclusive). 0 means "from the top" and
	// "to the end" respectively, so leaving both at 0 blames the whole file.
	lineStart, lineEnd int
	ignoreWhitespace   bool // -w: a change that only re-indented a line doesn't count
	detectMoves        bool // -M -C: credit lines moved or copied (within or between files) to where they came from
}

// args builds the git command for the request. --porcelain gives output parseBlamePorcelain can read.
func (b blameRequest) args() []string {
	args := []string{"blame", "--porcelain"}
	if b.ignoreWhitespace {
		args = append(args, "-w")
	}
	if b.detectMoves {
		args = append(args, "-M", "-C")
	}
	if b.lineStart > 0 || b.lineEnd > 0 {
		// "-L 5,9" is lines 5 to 9; "-L 5," runs to the end of the file
		start := max(b.lineStart, 1)
		end := ""
		if b.lineEnd > 0 {
			end = strconv.Itoa(b.lineEnd)
		}
		args = append(args, "-L", strconv.Itoa(start)+","+end)
	}
	if b.revision != "" {
		args = append(args, b.revision)
	}
	// "--" tells git that what follows is a file, even if it looks like a branch name
	return append(args, "--", b.path)
}

// blameFile runs the blame described by req and parses the result.
func blameFile(root string, req blameRequest) ([]blameLine, bool) {
	out, ok := git(root, req.args()...)
	if !ok {
		return nil, false
	}
	return parseBlamePorcelain(out), true
}
