package git

import (
	"strconv"
	"strings"
	"time"
)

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
