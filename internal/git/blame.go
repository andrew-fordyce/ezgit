package git

import (
	"strconv"
	"strings"
	"time"
)

// ---------- blame ----------

// blameCommit is a commit that last changed one or more lines of a blamed file. It is shared
// by all of that commit's lines.
type BlameCommit struct {
	Hash              string
	Author, committer Person
	Summary           string // the commit subject
	boundary          bool   // the oldest commit blame looked at; lines may be older still
}

// BlameLine is one line of the file and the commit it came from.
type BlameLine struct {
	Commit    *BlameCommit
	origLine  int    // line number in that commit
	FinalLine int    // line number in the blamed version of the file
	Filename  string // the file's name in that commit, which differs after a rename
	Text      string
}

// parseBlamePorcelain reads `git blame --porcelain` (or --line-porcelain) output. Git describes
// each commit in full only the first time it appears, so later lines reuse the same BlameCommit.
func parseBlamePorcelain(raw string) []BlameLine {
	var lines []BlameLine
	commits := map[string]*BlameCommit{}
	var current *BlameCommit
	var pending BlameLine
	filenames := map[string]string{} // latest filename seen for each commit
	expectHeader := true

	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "\t") {
			pending.Text = line[1:]
			pending.Commit = current
			if current != nil {
				pending.Filename = filenames[current.Hash]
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
				current = &BlameCommit{Hash: fields[0]}
				commits[fields[0]] = current
			}
			pending = BlameLine{}
			pending.origLine, _ = strconv.Atoi(fields[1])
			pending.FinalLine, _ = strconv.Atoi(fields[2])
			expectHeader = false
			continue
		}
		if current == nil {
			continue
		}
		key, value, _ := strings.Cut(line, " ")
		switch key {
		case "author":
			current.Author.Name = value
		case "author-mail":
			current.Author.Email = strings.Trim(value, "<>")
		case "author-time":
			current.Author.When = UnixTime(value)
		case "author-tz":
			current.Author.When = current.Author.When.In(parseGitZone(value))
		case "committer":
			current.committer.Name = value
		case "committer-mail":
			current.committer.Email = strings.Trim(value, "<>")
		case "committer-time":
			current.committer.When = UnixTime(value)
		case "committer-tz":
			current.committer.When = current.committer.When.In(parseGitZone(value))
		case "summary":
			current.Summary = value
		case "boundary":
			current.boundary = true
		case "filename":
			filenames[current.Hash] = value
		}
	}
	return lines
}

// unixTime reads seconds since 1970, as blame reports times.
func UnixTime(seconds string) time.Time {
	n, err := strconv.ParseInt(seconds, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// IsUncommitted reports whether these lines aren't in any commit yet. When the working tree
// version is blamed, Git gives such lines the all-zero hash "0000000000000000000000000000000000000000".
func (c *BlameCommit) IsUncommitted() bool {
	return c != nil && c.Hash != "" && strings.Trim(c.Hash, "0") == ""
}

// blameBlock is a run of neighbouring lines that came from the same commit, which is how blame
// is usually shown: the commit once, then its lines.
type BlameBlock struct {
	Commit             *BlameCommit
	startLine, EndLine int // first and last line numbers in the blamed file (inclusive)
	Lines              []BlameLine
}

// groupBlame joins neighbouring lines from the same commit into blocks, in file order.
func GroupBlame(lines []BlameLine) []BlameBlock {
	var blocks []BlameBlock
	for _, l := range lines {
		// carry on the last block only if it's the same commit and this line follows straight on
		if n := len(blocks); n > 0 && blocks[n-1].Commit == l.Commit && blocks[n-1].EndLine+1 == l.FinalLine {
			blocks[n-1].EndLine = l.FinalLine
			blocks[n-1].Lines = append(blocks[n-1].Lines, l)
			continue
		}
		blocks = append(blocks, BlameBlock{Commit: l.Commit, startLine: l.FinalLine, EndLine: l.FinalLine, Lines: []BlameLine{l}})
	}
	return blocks
}

// blameRequest describes one `git blame`.
type BlameRequest struct {
	Revision string // blame the file as it was in this commit; "" means the working tree version
	Path     string
	// only blame lines lineStart to lineEnd (1-based, inclusive). 0 means "from the top" and
	// "to the end" respectively, so leaving both at 0 blames the whole file.
	LineStart, LineEnd int
	IgnoreWhitespace   bool // -w: a change that only re-indented a line doesn't count
	DetectMoves        bool // -M -C: credit lines moved or copied (within or between files) to where they came from
}

// args builds the git command for the request. --porcelain gives output parseBlamePorcelain can read.
func (b BlameRequest) Args() []string {
	args := []string{"blame", "--porcelain"}
	if b.IgnoreWhitespace {
		args = append(args, "-w")
	}
	if b.DetectMoves {
		args = append(args, "-M", "-C")
	}
	if b.LineStart > 0 || b.LineEnd > 0 {
		// "-L 5,9" is lines 5 to 9; "-L 5," runs to the end of the file
		start := max(b.LineStart, 1)
		end := ""
		if b.LineEnd > 0 {
			end = strconv.Itoa(b.LineEnd)
		}
		args = append(args, "-L", strconv.Itoa(start)+","+end)
	}
	if b.Revision != "" {
		args = append(args, b.Revision)
	}
	// "--" tells git that what follows is a file, even if it looks like a branch name
	return append(args, "--", b.Path)
}

// blameFile runs the blame described by req and parses the result.
func BlameFile(root string, req BlameRequest) ([]BlameLine, bool) {
	out, ok := Git(root, req.Args()...)
	if !ok {
		return nil, false
	}
	return parseBlamePorcelain(out), true
}
