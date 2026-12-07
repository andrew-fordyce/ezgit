// blame.go - `ezgit blame`: shows who last changed each line of a file, in which commit, and when.
//
//	ezgit blame README.md            every line, grouped under the commit that last changed it
//	ezgit blame main.go -L 10,40     only lines 10 to 40 ("10," means line 10 to the end)
//	ezgit blame readme               not an exact path? choose from the tracked files containing "readme"
//	ezgit blame main.go --rev v1.0   the file as it was at v1.0 (any commit, branch or tag)
//	ezgit blame main.go -w --moves   ignore re-indenting, and follow lines moved or copied from elsewhere
//
// After the lines it lists the commits involved, newest first; pick one to see what it changed.
package commands

import (
	"ezgit/internal/git"
	"ezgit/internal/ui"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// blameFilePickLimit is how many matching files the file picker lists.
const blameFilePickLimit = 40

// ---------- choosing the file and lines ----------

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
	out, ok := git.Git(root, args...)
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
			if ui.Norm(f) == ui.Norm(candidate) {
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
		ui.ErrBlock("Error: could not list the tracked files. Aborting.")
		return "", 1, false
	}
	prefix, _ := git.Git("", "rev-parse", "--show-prefix")
	matches := matchBlameFiles(files, query, strings.TrimSpace(prefix))
	where := ""
	if revision != "" {
		where = " in " + revision
	}
	switch len(matches) {
	case 0:
		if query == "" {
			ui.ErrBlock("Error: there are no tracked files" + where + " to blame.")
			return "", 1, false
		}
		ui.ErrBlock(fmt.Sprintf("Error: no tracked file%s matches '%s'.", where, query))
		fmt.Println("Blame only works on files Git is tracking, so a new file needs committing first.")
		fmt.Println()
		return "", 1, false
	case 1:
		return matches[0], 0, true
	}

	shown := matches[:min(len(matches), blameFilePickLimit)]
	rows := make([][]ui.Cell, len(shown))
	for i, f := range shown {
		rows[i] = []ui.Cell{{filepath.FromSlash(f), ""}}
	}
	title := fmt.Sprintf("Tracked files%s (%d):", where, len(matches))
	if query != "" {
		title = fmt.Sprintf("Tracked files%s matching '%s' (%d):", where, query, len(matches))
	}
	ui.Table(title, []string{"File"}, rows, true)
	if len(matches) > len(shown) {
		ui.Say("DarkGray", fmt.Sprintf("Only the first %d are listed. Add part of the file's name to narrow it down, e.g. ezgit blame readme", len(shown)))
	}
	index, reason, picked := ui.PickIndex(ui.PickerConfig{
		Prompt:       "Input the ID of the file to blame, [blank] = default: 1, or 'q' to quit, and press enter",
		DefaultIndex: 0,
		Count:        len(shown),
	})
	if !picked {
		if reason != "" {
			ui.ErrBlock("Error: " + reason + ". Aborting.")
			return "", 1, false
		}
		fmt.Println("Quit.")
		return "", 0, false
	}
	return shown[index], 0, true
}

// ---------- showing the result ----------

// printBlameHeader prints the line that introduces a block: the commit, its date, author and message.
func printBlameHeader(c *git.BlameCommit) {
	if c == nil || c.IsUncommitted() {
		ui.Say("Yellow", "Not committed yet (your own changes)")
		return
	}
	ui.SayInline("Yellow", git.ShortHash(c.Hash)+"  ")
	ui.SayInline("DarkGray", c.Author.When.Format("2006-01-02")+"  ")
	ui.SayInline("Cyan", ui.Truncate(c.Author.Name, 25)+"  ")
	ui.Say("Gray", ui.Truncate(c.Summary, 70))
}

// printBlame prints each block of lines under the commit that last changed them, e.g.
//
//	1a2b3c4  2024-05-01  Jane Doe  Fix the greeting
//	  12 | fmt.Println("hello")
func printBlame(blocks []git.BlameBlock) {
	width := 1
	for _, b := range blocks {
		width = max(width, len(strconv.Itoa(b.EndLine)))
	}
	for _, b := range blocks {
		printBlameHeader(b.Commit)
		for _, l := range b.Lines {
			// %*d pads the number to width, so the "|" lines up
			ui.SayInline("DarkGray", fmt.Sprintf("  %*d | ", width, l.FinalLine))
			fmt.Println(l.Text)
		}
	}
}

// blameShare is one commit's part in a blamed file.
type blameShare struct {
	commit   *git.BlameCommit
	lines    int    // how many of the blamed lines it last changed
	filename string // the file's name in that commit, which differs if it was renamed since
}

// blameShares counts the lines each commit last changed, newest commit first. Lines that aren't
// committed yet are counted separately in uncommitted.
func blameShares(lines []git.BlameLine) (shares []blameShare, unCommitted int) {
	index := map[*git.BlameCommit]int{}
	for _, l := range lines {
		if l.Commit == nil || l.Commit.IsUncommitted() {
			unCommitted++
			continue
		}
		i, seen := index[l.Commit]
		if !seen {
			i = len(shares)
			index[l.Commit] = i
			shares = append(shares, blameShare{commit: l.Commit, filename: l.Filename})
		}
		shares[i].lines++
	}
	// SliceStable keeps commits with the same time in file order
	sort.SliceStable(shares, func(a, b int) bool {
		return shares[a].commit.Author.When.After(shares[b].commit.Author.When)
	})
	return shares, unCommitted
}

// ---------- the command ----------

// runBlame shows who last changed each line of a file, then lets the person look at the commits
// involved. Returns the exit code.
func RunBlame(args []string) int {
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
		return usageError(*o, problem)
	}

	root := preflight()
	showTip(*o, "Blame shows who last changed each line of a file, in which commit, and when.\n"+
		"It's a quick way to find out why a line is the way it is: pick a commit afterwards to see the whole change.")

	// 1. which version, and which file?
	if git.ReadHead(root).Unborn {
		ui.ErrBlock("Error: this repository has no commits yet, so there is no history to blame.")
		return 1
	}
	revision := strings.TrimSpace(*rev)
	if revision != "" {
		if !git.IsCommit(root, revision) {
			ui.ErrBlock(fmt.Sprintf("Error: could not find a commit, branch or tag called '%s'. Aborting.", revision))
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
	req := git.BlameRequest{Revision: revision, Path: file, LineStart: start, LineEnd: end, IgnoreWhitespace: ignoreWhitespace, DetectMoves: *moves}
	fmt.Println()
	ui.Say("DarkGray", "Finding who last changed each line: "+ui.DisplayCommand(req.Args()))
	lines, ok := git.BlameFile(root, req)
	if !ok {
		git.RunGitQuiet(root, req.Args()...) // run it again with Git's error showing, so it can say why
		ui.ErrBlock(fmt.Sprintf("Error: git could not blame '%s' (its message above says why).", filepath.FromSlash(file)))
		return 1
	}
	if len(lines) == 0 {
		fmt.Println()
		ui.Say("Yellow", fmt.Sprintf("'%s' is empty, so there is nothing to blame.", filepath.FromSlash(file)))
		fmt.Println()
		return 0
	}
	fmt.Println()
	title := "Who last changed each line of " + filepath.FromSlash(file)
	if revision != "" {
		title += " (as it was at " + revision + ")"
	}
	ui.Say("Gray", title+":")
	printBlame(git.GroupBlame(lines))

	// 3. the commits involved; pick one to see the whole change
	shares, uncommitted := blameShares(lines)
	if uncommitted > 0 {
		fmt.Println()
		ui.Say("Yellow", fmt.Sprintf("%d line(s) are changes you haven't committed yet.", uncommitted))
	}
	if len(shares) == 0 {
		fmt.Println()
		return 0
	}
	rows := make([][]ui.Cell, len(shares))
	for i, s := range shares {
		rows[i] = []ui.Cell{
			{git.ShortHash(s.commit.Hash), "Yellow"},
			{s.commit.Author.When.Format("2006-01-02"), "DarkGray"},
			{ui.Truncate(s.commit.Author.Name, 25), "Cyan"},
			{strconv.Itoa(s.lines), ""},
			{ui.Truncate(s.commit.Summary, 60), ""},
		}
	}
	ui.Table(fmt.Sprintf("Commits that last changed these lines, newest first (%d):", len(shares)),
		[]string{"Hash", "Date", "Author", "Lines", "Message"}, rows, true)
	for {
		line, got := ui.Prompt("Input a commit ID to see what it changed in this file, or press enter to finish")
		answer := strings.TrimSpace(line)
		if !got || answer == "" || strings.EqualFold(answer, "q") {
			fmt.Println()
			return 0
		}
		index, reason, valid := ui.ParsePickerIndex(answer, -1, len(shares))
		if !valid {
			ui.ErrBlock("Error: " + reason + ". Aborting.")
			return 1
		}
		s := shares[index]
		if !showCommit(root, s.commit.Hash, s.filename) {
			return 1
		}
		fmt.Println()
	}
}
