// blame.go - `ezgit blame`: find who last changed each line of a file. Port of a Git blame workflow.
//
//	ezgit blame                choose a tracked file, then blame the working-tree version
//	ezgit blame README.md       blame a file matching README.md
//	ezgit blame -L 10,40        only blame lines 10 through 40
//	ezgit blame -w              ignore whitespace-only changes
//	ezgit blame --moves         credit moved or copied lines to their original commit
//	ezgit blame --rev main      blame the file as it existed at main
//
// The file and commit are then used to display blame blocks, with an option to inspect each commit.
package main

import (
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const blameFilePickLimit = 40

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

// args builds the git command for the request. --porcelain gives output parseBlamePorcelain can read
func (r blameRequest) args() []string {
	args := []string{"blame", "--line-porcelain"}

	if r.ignoreWhitespace {
		args = append(args, "-w")
	}
	if r.detectMoves {
		args = append(args, "-M", "-C")
	}
	if r.lineStart > 0 || r.lineEnd > 0 {
		start := ""
		end := ""

		if r.lineStart > 0 {
			start = strconv.Itoa(r.lineStart)
		}
		if r.lineEnd > 0 {
			end = strconv.Itoa(r.lineEnd)
		}
		if start == "" {
			start = "1"
		}
		args = append(args, "-L", start+","+end)
	}
	if r.revision != "" {
		args = append(args, r.revision)
	}
	return append(args, "--", r.path)
}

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
	if c == nil || c.hash == "" {
		return true
	}
	return strings.Trim(c.hash, "0") == ""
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

// printBlame prints each block of lines under the commit that last changed them, e.g.
//
//	1a2b3c4  2026-12-01  andrew-fordyce  add a hello print line
//	  12 | fmt.Println("hello")
func printBlame(blocks []blameBlock) {
	width := 1
	for _, b := range blocks {
		width = max(width, len(strconv.Itoa(b.endLine)))
	}
	for _, b := range blocks {
		printBlameHeader(b.commit)
		for _, l := range b.lines {
			// %*d pads the number to width, so the "|" lines up
			sayInline("DarkGray", fmt.Sprintf("  %*d | ", width, l.finalLine))
			fmt.Println(l.text)
		}
	}
}

// printBlameHeader prints the line that introduces a block: the commit, its date, author and message.
func printBlameHeader(c *blameCommit) {
	if c == nil || c.isUncommitted() {
		say("Yellow", "Not committed yet (your own changes)")
		return
	}
	sayInline("Yellow", shortHash(c.hash)+"  ")
	sayInline("DarkGray", c.author.when.Format("2006-01-02")+"  ")
	sayInline("Cyan", truncate(c.author.name, 25)+"  ")
	say("Gray", truncate(c.summary, 70))
}

// blameShare is one commit's part in a blamed file.
type blameShare struct {
	commit   *blameCommit
	lines    int    // how many of the blamed lines it last changed
	filename string // the file's name in that commit, which differs if it was renamed since
}

// blameShares counts the lines each commit last changed, newest commit first. Lines that aren't
// committed yet are counted separately in uncommitted.
func blameShares(lines []blameLine) (shares []blameShare, uncommitted int) {
	index := map[*blameCommit]int{}
	for _, l := range lines {
		if l.commit == nil || l.commit.isUncommitted() {
			uncommitted++
			continue
		}
		i, seen := index[l.commit]
		if !seen {
			i = len(shares)
			index[l.commit] = i
			shares = append(shares, blameShare{commit: l.commit, filename: l.filename})
		}
		shares[i].lines++
	}
	// SliceStable keeps commits with the same time in file order
	sort.SliceStable(shares, func(a, b int) bool {
		return shares[a].commit.author.when.After(shares[b].commit.author.when)
	})
	return shares, uncommitted
}

// blameFile runs the blame described by req and parses the result.
func blameFile(root string, req blameRequest) ([]blameLine, bool) {
	out, ok := git(root, req.args()...)
	if !ok {
		return nil, false
	}
	return parseBlamePorcelain(out), true
}

// parseLineRange reads the -L option: "10,40" (lines 10 to 40), "10," (line 10 to the end), ",40"
// (the top to line 40), "10-40", or "10" (just line 10). A 0 means "not limited" on that side, so
// "" gives 0, 0: the whole file.
func parseLineRange(s string) (start, end int, problem string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, 0, ""
	}
	bad := fmt.Sprintf("'%s' isn't a line range; use e.g. 10,40 (lines 10 to 40) or 10, (line 10 to the end)", s)
	from, to, isRange := strings.Cut(s, ",")
	if !isRange {
		from, to, isRange = strings.Cut(s, "-")
	}
	// number reads one side of the range; an empty side is allowed and means "not limited"
	number := func(text string) (int, bool) {
		text = strings.TrimSpace(text)
		if text == "" {
			return 0, true
		}
		n, err := strconv.Atoi(text)
		return n, err == nil && n > 0
	}
	start, okStart := number(from)
	end, okEnd := number(to)
	if !isRange {
		end = start
	}
	switch {
	case !okStart || !okEnd || (start == 0 && end == 0):
		return 0, 0, bad
	case end > 0 && start > end:
		return 0, 0, fmt.Sprintf("the line range '%s' ends before it starts", s)
	}
	return start, end, ""
}

// trackedFiles lists the files Git tracks, as slash-separated paths from the repository root: in
// the working tree when revision is "", otherwise as they were in that commit. Optional pathspecs
// (paths from the repository root, folders or patterns such as "*.log") narrow the list to the
// files they cover; with none, every tracked file is listed.
func trackedFiles(root, revision string, pathspecs ...string) ([]string, bool) {
	args := []string{"ls-files", "-z"}
	if revision != "" {
		args = []string{"ls-tree", "-r", "-z", "--name-only", revision}
	}
	if len(pathspecs) > 0 {
		args = append(append(args, "--"), pathspecs...)
	}
	out, ok := git(root, args...)
	if !ok {
		return nil, false
	}
	return logSplitZ(out), true
}

// matchBlameFiles finds the files query refers to. An exact path wins, whether it is written from
// the repository root or from prefix (the folder you're in, e.g. "docs/"). Otherwise every path
// containing query, ignoring case, matches. An empty query matches every file.
func matchBlameFiles(files []string, query, prefix string) []string {
	q := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(query)), "./")
	if q == "" {
		return files
	}
	// path.Clean tidies "docs/../README.md" into "README.md"
	for _, candidate := range []string{path.Clean(prefix + q), path.Clean(q)} {
		for _, f := range files {
			if norm(f) == norm(candidate) {
				return []string{f}
			}
		}
	}
	var out []string
	lower := strings.ToLower(q)
	for _, f := range files {
		if strings.Contains(strings.ToLower(f), lower) {
			out = append(out, f)
		}
	}
	return out
}

// chooseBlameFile turns what was typed into one tracked file, asking the person to choose when
// several match. It returns ok=false with an exit code when there is nothing to blame.
func chooseBlameFile(root, revision, query string) (file string, code int, ok bool) {
	files, listed := trackedFiles(root, revision)
	if !listed {
		errBlock("Error: could not list the tracked files. Aborting.")
		return "", 1, false
	}
	prefix, _ := git("", "rev-parse", "--show-prefix")
	matches := matchBlameFiles(files, query, strings.TrimSpace(prefix))
	where := ""
	if revision != "" {
		where = " in " + revision
	}
	switch len(matches) {
	case 0:
		if query == "" {
			errBlock("Error: there are no tracked files" + where + " to blame.")
			return "", 1, false
		}
		errBlock(fmt.Sprintf("Error: no tracked file%s matches '%s'.", where, query))
		fmt.Println("Blame only works on files Git is tracking, so a new file needs committing first.")
		fmt.Println()
		return "", 1, false
	case 1:
		return matches[0], 0, true
	}

	shown := matches[:min(len(matches), blameFilePickLimit)]
	rows := make([][]cell, len(shown))
	for i, f := range shown {
		rows[i] = []cell{{filepath.FromSlash(f), ""}}
	}
	title := fmt.Sprintf("Tracked files%s (%d):", where, len(matches))
	if query != "" {
		title = fmt.Sprintf("Tracked files%s matching '%s' (%d):", where, query, len(matches))
	}
	table(title, []string{"File"}, rows, true)
	if len(matches) > len(shown) {
		say("DarkGray", fmt.Sprintf("Only the first %d are listed. Add part of the file's name to narrow it down, e.g. ezgit blame readme", len(shown)))
	}
	index, reason, picked := pickIndex(pickerConfig{
		prompt:       "Input the ID of the file to blame, [blank] = default: 1, or 'q' to quit, and press enter",
		defaultIndex: 0,
		count:        len(shown),
	})
	if !picked {
		if reason != "" {
			errBlock("Error: " + reason + ". Aborting.")
			return "", 1, false
		}
		fmt.Println("Quit.")
		return "", 0, false
	}
	return shown[index], 0, true
}

// runBlame shows who last changed each line of a file, then lets the person look at the commits
// involved. Returns the exit code.
func runBlame(args []string) int {
	fs, o := flagsFor("blame", "[file]")
	var lineRange string
	fs.StringVar(&lineRange, "L", "", "only these lines, e.g. 10,40 (or 10, for line 10 to the end)")
	fs.StringVar(&lineRange, "lines", "", "only these lines (same as -L)")
	var ignoreWhitespace bool
	fs.BoolVar(&ignoreWhitespace, "w", false, "ignore changes that only altered whitespace, e.g. re-indenting")
	fs.BoolVar(&ignoreWhitespace, "ignore-whitespace", false, "ignore whitespace-only changes (same as -w)")
	moves := fs.Bool("moves", false, "credit lines that were moved or copied to the commit that first wrote them")
	rev := fs.String("rev", "", "blame the file as it was in this commit, branch or tag")
	pos, code, ok := logParseArgs(fs, args, 1)
	if !ok {
		return code
	}
	start, end, problem := parseLineRange(lineRange)
	if problem != "" {
		return usageError(problem)
	}

	root := preflight()
	showTip(*o, "Blame shows who last changed each line of a file, in which commit, and when.\n"+
		"It's a quick way to find out why a line is the way it is: pick a commit afterwards to see the whole change.")

	// 1. which version, and which file?
	if readHead(root).unborn {
		errBlock("Error: this repository has no commits yet, so there is no history to blame.")
		return 1
	}
	revision := strings.TrimSpace(*rev)
	if revision != "" {
		if !isCommit(root, revision) {
			errBlock(fmt.Sprintf("Error: could not find a commit, branch or tag called '%s'. Aborting.", revision))
			return 1
		}
	}
	query := ""
	if len(pos) > 0 {
		query = pos[0]
		if filepath.IsAbs(query) {
			if rel, err := filepath.Rel(root, query); err == nil {
				query = rel
			}
		}
	}
	file, code, ok := chooseBlameFile(root, revision, query)
	if !ok {
		return code
	}

	// 2. blame it
	req := blameRequest{revision: revision, path: file, lineStart: start, lineEnd: end, ignoreWhitespace: ignoreWhitespace, detectMoves: *moves}
	fmt.Println()
	say("DarkGray", "Finding who last changed each line: "+displayCommand(req.args()))
	lines, ok := blameFile(root, req)
	if !ok {
		runGitQuiet(root, req.args()...) // run it again with Git's error showing, so it can say why
		errBlock(fmt.Sprintf("Error: git could not blame '%s' (its message above says why).", filepath.FromSlash(file)))
		return 1
	}
	if len(lines) == 0 {
		fmt.Println()
		say("Yellow", fmt.Sprintf("'%s' is empty, so there is nothing to blame.", filepath.FromSlash(file)))
		fmt.Println()
		return 0
	}
	fmt.Println()
	title := "Who last changed each line of " + filepath.FromSlash(file)
	if revision != "" {
		title += " (as it was at " + revision + ")"
	}
	say("Gray", title+":")
	printBlame(groupBlame(lines))

	// 3. the commits involved; pick one to see the whole change
	shares, uncommitted := blameShares(lines)
	if uncommitted > 0 {
		fmt.Println()
		say("Yellow", fmt.Sprintf("%d line(s) are changes you haven't committed yet.", uncommitted))
	}
	if len(shares) == 0 {
		fmt.Println()
		return 0
	}
	rows := make([][]cell, len(shares))
	for i, s := range shares {
		rows[i] = []cell{
			{shortHash(s.commit.hash), "Yellow"},
			{s.commit.author.when.Format("2006-01-02"), "DarkGray"},
			{truncate(s.commit.author.name, 25), "Cyan"},
			{strconv.Itoa(s.lines), ""},
			{truncate(s.commit.summary, 60), ""},
		}
	}
	table(fmt.Sprintf("Commits that last changed these lines, newest first (%d):", len(shares)),
		[]string{"Hash", "Date", "Author", "Lines", "Message"}, rows, true)
	for {
		line, got := prompt("Input a commit ID to see what it changed in this file, or press enter to finish")
		answer := strings.TrimSpace(line)
		if !got || answer == "" || strings.EqualFold(answer, "q") {
			fmt.Println()
			return 0
		}
		index, reason, valid := parsePickerIndex(answer, -1, len(shares))
		if !valid {
			errBlock("Error: " + reason + ". Aborting.")
			return 1
		}
		s := shares[index]
		if !showCommit(root, s.commit.hash, s.filename) {
			return 1
		}
		fmt.Println()
	}
}
