// log.go - `ezgit log` (gitlog): browse commit history or one file's history. Port of Show-GitLog.ps1.

package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type logSession struct {
	root    string
	remotes []string
	max     int
	target  string
	on      string
	filter  string
	graph   bool
}

var logCommitHeaders = []string{"Hash", "Date", "Author", "Message", "Status"}

type logNameRecord struct{ marker, code, path string }

type logFileRow struct {
	code     string
	date     time.Time
	fileName string
	parent   string
	path     string
	ins      int
	del      int
	binary   bool
}

// rangeHeader describes the range for the table title.
func (s *logSession) rangeHeader() string {
	on := ""
	if s.on != "" {
		on = " (on " + s.on + ")"
	}
	if s.graph {
		return "Graph history vs " + s.target + on
	}
	return "History vs " + s.target + on
}

// tip is the commit whose history is being browsed.
func (s *logSession) tip() string {
	if s.on != "" {
		return s.on
	}
	return "HEAD"
}

func (s *logSession) verifyTarget() bool {
	if !isCommit(s.root, s.target) {
		errBlock(fmt.Sprintf("Error: Revision target '%s' does not resolve to a commit. Aborting.", s.target))
		return false
	}
	return true
}

func logCommitRows(commits []commitInfo) [][]cell {
	rows := make([][]cell, len(commits))
	for i, c := range commits {
		rows[i] = []cell{
			{c.hash, ""},
			{c.date.Format(logDateLayout), "DarkGray"},
			{truncate(c.author, 25), "Gray"},
			{truncate(c.message, 50), ""},
			{c.decoration, "Gray"},
		}
	}
	return rows
}

func chooseCommit(commits []commitInfo) (commitInfo, bool) {
	if len(commits) == 0 {
		return commitInfo{}, false
	}
	index, _, ok := pickIndex(pickerConfig{
		prompt:       "Input commit ID, [blank] = 1, or 'q' to quit",
		defaultIndex: 0,
		count:        len(commits),
	})
	fmt.Println()
	if !ok {
		return commitInfo{}, false
	}
	return commits[index], true
}

// logIsDigits tells us whether a string can be interpreted as a numeric menu choice
func logIsDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// logSplitZ splits NUL delimited git -z output and drops emtpy fields
func logSplitZ(raw string) []string {
	var out []string
	for _, f := range strings.Split(raw, "\x00") {
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

// parseLogNameStatusZ reads --name-status -z output, normal records are two fields, status and path
// renames and copies are three, status, old, new, and we keep the new path
func parseLogNameStatusZ(raw string) []logNameRecord {
	fields := logSplitZ(raw)
	var out []logNameRecord
	for i := 0; i < len(fields); i++ {
		code := fields[i]
		var p string
		if code[0] == 'R' || code[0] == 'C' {
			if i+2 >= len(fields) {
				break
			}
			p = fields[i+2]
			i += 2
		} else {
			if i+1 >= len(fields) {
				break
			}
			p = fields[i+1]
			i++
		}
		out = append(out, logNameRecord{"", code, p})
	}
	return out
}

// parseLogGraphLines reads `git log --graph` output. The art before the hash becomes the
// row's prefix; lines with no commit (pure art) become continuation rows.
func parseLogGraphLines(raw string, remotes []string) []logGraphRow {
	var out []logGraphRow
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if m := logLine.FindStringSubmatch(line); m != nil {
			if cs := parseLogLines([]string{m[2] + "::" + m[3]}, remotes); len(cs) == 1 {
				out = append(out, logGraphRow{prefix: m[1], commitInfo: cs[0]})
				continue
			}
		}
		if strings.TrimSpace(line) != "" {
			out = append(out, logGraphRow{prefix: line, continuation: true})
		}
	}
	return out
}

// logSplitPath splits "a/b/c.go" into ("c.go", "a/b"); root files get parent ".".
func logSplitPath(p string) (name, parent string) {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:], p[:i]
	}
	return p, "."
}

// logSortRows orders by directory, then file name, case-insensitively.
func logSortRows(rows []logFileRow) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := strings.ToLower(rows[i].parent), strings.ToLower(rows[j].parent)
		if a != b {
			return a < b
		}
		return strings.ToLower(rows[i].fileName) < strings.ToLower(rows[j].fileName)
	})
}

// logGitCombined runs git and returns stdout and stderr plus the exit code
func logGitCombined(root string, args ...string) (string, int) {
	out, err := gitCommand(root, args...).CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return string(out), exitErr.ExitCode()
	}
	return string(out), -1 // if git couldn't start
}

// logStatusColor colours the Status column from the full decoration, so a deduped
// 'origin/x' still reads as in sync.
func logStatusColor(rawDecoration string) string {
	d := strings.ToLower(rawDecoration)
	switch {
	case strings.Contains(d, "head ->") && strings.Contains(d, "origin/"):
		return "Green"
	case strings.Contains(d, "head ->"):
		return "Cyan"
	case strings.Contains(d, "origin/"):
		return "Blue"
	}
	return "Gray"
}

// logGraphRow is one line of `git log --graph` output: a commit with graph art before it,
// or a continuation line that only carries graph art.
type logGraphRow struct {
	prefix string
	commitInfo
	continuation bool
}

// logColourArg forces colour on only when ezgit itself is printing colours
func logColourArg() string {
	if useColor {
		return "colour.diff=always"
	}
	return "colour.diff=false"
}

// logWriteHunks prints a diff but skips the file header
// (diff --git / index / --- / +++), starting at the first "@@" line.
func logWriteHunks(raw string) {
	seen := false
	for _, line := range strings.Split(strings.TrimRight(raw, "\r\n"), "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case seen:
			fmt.Println(line)
		case strings.Contains(line, "@@ "):
			seen = true
			fmt.Println(line)
		case strings.Contains(line, "Binary files "):
			fmt.Println(line)
		}
	}
}

// logShowFileDiffs runs git show once per selected file and prints each under a banner.
func logShowFileDiffs(root, hash string, files []logFileRow) bool {
	failed := 0
	fmt.Println()
	fmt.Printf("Executing git show for %d file(s)\n", len(files))
	fmt.Println()
	for i, f := range files {
		ctx := ""
		if len(files) > 1 {
			ctx = fmt.Sprintf(" (file %d of %d)", i+1, len(files))
		}
		say("DarkGray", fmt.Sprintf("Showing changes to %s in commit %s%s: git show --format= %s -- \"%s\"",
			f.fileName, hash, ctx, hash, f.path))

		label := fmt.Sprintf("Changes to %s in commit %s ", f.fileName, hash)
		bar := strings.Repeat("-", max(40, utf8.RuneCountInString(label)))
		say("DarkGray", bar)
		fmt.Println(label)
		say("DarkGray", bar)

		out, code := logGitCombined(root, "-c", logColourArg(), "show", "--format=", hash, "--", f.path)
		logWriteHunks(out)
		if code != 0 {
			failed++
			say("Red", fmt.Sprintf("Failed to show changes for '%s' (git exited with code %d).", f.path, code))
		}
		say("DarkGray", bar)
		if i < len(files)-1 {
			fmt.Println()
		}
	}
	fmt.Println()
	return failed == 0
}

func logFileTable(title string, rows []logFileRow, status func(logFileRow) (string, string)) {
	headers := []string{"Status", "File Name", "+", "-", "Path"}
	cells := make([][]cell, len(rows))
	for i, r := range rows {
		label, color := status(r)
		ins, del := strconv.Itoa(r.ins), strconv.Itoa(r.del)
		if r.binary {
			ins, del = "-", "-"
		}
		cells[i] = []cell{
			{label, color},
			{r.fileName, ""},
			{ins, "DarkGray"},
			{del, "DarkGray"},
			{r.parent, ""},
		}
	}
	table(title, headers, cells, true)
}

// logParseArgs parses flags that appear before, after, or between the positional arguments, everything after
// the -- is positional, a negative maxPos allows any number
func logParseArgs(fs *flag.FlagSet, args []string, maxPos int) (pos []string, code int, ok bool) {
	rest := args
	var afterDash []string
	for i, a := range args {
		if a == "--" {
			rest, afterDash = args[:i], args[i+1:]
			break
		}
	}
	for {
		if err := fs.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, 0, false
			}
			return nil, 2, false
		}
		rest = fs.Args()
		if len(rest) == 0 {
			break
		}
		pos = append(pos, rest[0])
		rest = rest[1:]
	}
	pos = append(pos, afterDash...)
	if maxPos >= 0 && len(pos) > maxPos {
		fmt.Fprintf(os.Stderr, "%s: unexpected argument %q\n", fs.Name(), pos[maxPos])
		return nil, 2, false
	}
	return pos, 0, true
}

// logPathMatcher returns a case-insensitive "contains" matcher. Wildcards * ? [] work.
func logPathMatcher(filter string) func(string) bool {
	if strings.TrimSpace(filter) == "" {
		return func(string) bool { return true }
	}
	re := psWildcard("*" + filter + "*")
	return func(p string) bool { return re.MatchString(p) }
}

// logFilterRows keeps only the rows whose path matches the filter.
func logFilterRows(rows []logFileRow, filter string) []logFileRow {
	match := logPathMatcher(filter)
	var out []logFileRow
	for _, r := range rows {
		if match(r.path) {
			out = append(out, r)
		}
	}
	return out
}

// logShowCommitGraph is a hand-rolled table: the table helper's fixed-width columns can't
// preserve git's ASCII topology, so the art lives in a "Map" column while every commit
// still gets a selectable ID. Continuation rows show only their art.
func logShowCommitGraph(rows []logGraphRow) {
	const hashW, dateW, msgLimit, maxAuthLimit = 10, 21, 50, 25
	count, maxMap, maxAuth, maxMsg, maxStat := 0, 0, 0, 0, 0
	for _, r := range rows {
		maxMap = max(maxMap, utf8.RuneCountInString(r.prefix))
		if r.continuation {
			continue
		}
		count++
		maxAuth = max(maxAuth, utf8.RuneCountInString(r.author))
		maxMsg = max(maxMsg, min(msgLimit, utf8.RuneCountInString(r.message)))
		maxStat = max(maxStat, utf8.RuneCountInString(r.decoration))
	}
	idW := max(2, len(strconv.Itoa(count))) + 2
	mapW := max(4, maxMap)
	authW := max(6, min(maxAuthLimit, maxAuth))
	msgW := max(8, maxMsg)
	statW := max(6, maxStat)
	sep := strings.Repeat("-", idW+mapW+hashW+dateW+(authW+2)+(msgW+2)+statW)

	say("DarkGray", sep)
	say("DarkGray", pad("ID", idW)+pad("Map", mapW)+pad("Hash", hashW)+pad("Date", dateW)+
		pad("Author", authW+2)+pad("Message", msgW+2)+"Status")
	say("DarkGray", sep)
	id := 0
	for _, r := range rows {
		if r.continuation {
			fmt.Println(strings.Repeat(" ", idW) + pad(r.prefix, mapW))
			continue
		}
		id++
		sayInline("DarkGray", pad(strconv.Itoa(id), idW))
		fmt.Print(pad(r.prefix, mapW))
		fmt.Print(pad(r.hash, hashW))
		sayInline("DarkGray", pad(r.date.Format(logDateLayout), dateW))
		author := []rune(r.author)
		if len(author) > authW {
			sayInline("Gray", string(author[:max(0, authW-2)])+"..  ")
		} else {
			sayInline("Gray", pad(r.author, authW+2))
		}
		msg := []rune(r.message)
		if len(msg) > msgLimit {
			fmt.Print(string(msg[:msgLimit-3]) + "...  ")
		} else {
			fmt.Print(pad(r.message, msgW+2))
		}
		say(logStatusColor(r.rawDecoration), r.decoration)
	}
	say("DarkGray", sep)
}

func runLog(args []string) int {
	fs, _ := flagsFor("log", "[revision-target]")
	var maxCommits int
	fs.IntVar(&maxCommits, "n", 20, "maximum commits to show (same as --max-commits)")
	fs.IntVar(&maxCommits, "max-commits", 20, "maximum commits to show")
	onBranch := fs.String("on", "", "browse another branch's history (e.g. --on main) without switching to it")
	var textFilter string
	fs.StringVar(&textFilter, "s", "", "filename filter for the file table; wildcards * ? [] work")
	fs.StringVar(&textFilter, "text-filter", "", "filename filter for the file table (same as -s)")
	pos, code, ok := logParseArgs(fs, args, 2)
	graph := fs.Bool("graph", false, "show the commit graph in commit mode ('g' toggles it)")
	if !ok {
		return code
	}
	if maxCommits < 1 {
		errBlock("Error: MaxCommits must be at least 1. Aborting.")
		return 1
	}

	root := preflight()
	remotes, ok := listRemotes(root)
	if !ok {
		errBlock("Error: could not list configured Git remotes. Aborting.")
		return 1
	}
	s := &logSession{root: root, remotes: remoteNames(remotes), max: maxCommits, graph: *graph}
	if len(pos) > 0 {
		s.target = strings.TrimSpace(pos[0])
	}
	if len(pos) > 1 {
		s.filter = strings.TrimSpace(pos[1])
	}
	if len(pos) > 0 {
		s.target = strings.TrimSpace(pos[0])
	}
	if on := strings.TrimSpace(*onBranch); on != "" {
		if strings.HasPrefix(on, "-") {
			return usageError("--on needs a branch name, e.g. --on main")
		}
		// "main" may only exist as origin/main; resolveMergeTarget finds whichever is there
		ref, found := resolveMergeTarget(root, on, remotes, false)
		if !found {
			errBlock(fmt.Sprintf("Error: there is no branch or commit called '%s'. Aborting.", on))
			return 1
		}
		s.on = ref
	}
	return s.commitMode()
}

func (s *logSession) commitMode() int {
	var rangeArgs []string
	var header string
	diffCount := 0

	switch {
	case s.target == "" && s.on != "":
		rangeArgs = []string{s.on, "-" + strconv.Itoa(s.max)}
		header = "Recent commits on " + s.on
	case s.target == "":
		rangeArgs = []string{"-" + strconv.Itoa(s.max)}
		header = "Recent commits on this branch"
	default:
		if !s.verifyTarget() {
			return 1
		}
		tip := s.tip()
		say("DarkGray", fmt.Sprintf("Counting commits between %s and %s: git rev-list --count %s..%s", s.target, tip, s.target, tip))
		out, ok := git(s.root, "rev-list", "--count", s.target+".."+tip)
		n, err := strconv.Atoi(strings.TrimSpace(out))
		if !ok || err != nil {
			errBlock(fmt.Sprintf("Error: could not count commits between %s and %s. Aborting.", s.target, tip))
			return 1
		}
		diffCount = n
		if n > 0 {
			rangeArgs = []string{s.target + ".." + tip, "-n", strconv.Itoa(min(n, s.max))}
			header = s.rangeHeader()
		} else {
			rangeArgs = []string{tip, "-" + strconv.Itoa(s.max)}
			header = "Recent project history (No diff with " + s.target + ")"
		}
	}

	var chosen commitInfo
	for {
		args := append([]string{"log"}, commitLogArgs()...)
		action, graphEcho := "Retrieving formatted commit history", ""
		if s.graph {
			args = append(args, "--graph", "--topo-order")
			action, graphEcho = "Retrieving visual commit topology and history", "--graph --topo-order "
		}
		args = append(args, rangeArgs...)
		say("DarkGray", fmt.Sprintf("%s: git log --format=%s %s --decorate=short %s%s",
			action, commitLogFormat, commitLogDateEcho, graphEcho, strings.Join(rangeArgs, " ")))
		out, ok := git(s.root, args...)
		if !ok {
			errBlock("Error: git log failed. Aborting.")
			return 1
		}
		if strings.TrimSpace(out) == "" {
			say("Yellow", "No commit history found for the specified range.")
			return 0
		}

		var rows []logGraphRow
		if s.graph {
			rows = parseLogGraphLines(out, s.remotes)
		} else {
			for _, c := range parseLogLines(nonEmptyLines(out), s.remotes) {
				rows = append(rows, logGraphRow{commitInfo: c})
			}
		}
		var commits []commitInfo
		for _, r := range rows {
			if !r.continuation {
				commits = append(commits, r.commitInfo)
			}
		}
		if len(commits) == 0 {
			fmt.Println()
			return 0
		}

		fmt.Println()
		say("Gray", header+":")
		if s.graph {
			logShowCommitGraph(rows)
		} else {
			table("", logCommitHeaders, logCommitRows(commits), true)
		}

		fmt.Println()
		say("DarkGray", "Switches: you can input 'g' to toggle the graph view, 's' to set the file text filter")
		pick, ok := prompt("Input ID of commit to inspect, [blank] = default: 1, a switch, or 'q' to quit, and press enter")
		fmt.Println()
		pick = strings.TrimSpace(pick)
		if !ok || strings.EqualFold(pick, "q") {
			fmt.Println("Quit.")
			fmt.Println()
			return 0
		}
		if strings.EqualFold(pick, "g") {
			s.graph = !s.graph
			if s.target != "" && diffCount > 0 {
				header = s.rangeHeader()
			}
			continue
		}
		if strings.EqualFold(pick, "s") {
			term, _ := prompt("Input a text filter for the changed-files table (matches anywhere in the path), [blank] = no filter, and press enter")
			fmt.Println()
			s.filter = strings.TrimSpace(term)
			if s.filter != "" {
				say("Yellow", fmt.Sprintf("Text filter set to '%s'; it filters the file table of the commit you pick.", s.filter))
			} else {
				say("Yellow", "Text filter cleared.")
			}
			continue
		}
		if pick == "" {
			pick = "1"
		}
		if !logIsDigits(pick) {
			errBlock(fmt.Sprintf("Error: Invalid input '%s'. Input a single commit ID.", pick))
			return 1
		}
		id, err := strconv.Atoi(pick)
		if err != nil || id < 1 || id > len(commits) {
			errBlock(fmt.Sprintf("Error: ID '%s' is out of range (1-%d). Aborting.", pick, len(commits)))
			return 1
		}
		chosen = commits[id-1]
		break
	}
	return s.showCommit(chosen)
}

func (s *logSession) showCommit(chosen commitInfo) int {
	hash := chosen.hash

	say("DarkGray", fmt.Sprintf("Listing files changed in commit %s: git diff-tree --name-status -r %s", hash, hash))
	raw, ok := git(s.root, "diff-tree", "--no-commit-id", "--name-status", "-r", "-z", "-M", "--root", hash)
	if !ok {
		errBlock(fmt.Sprintf("Error: could not retrieve files changed in commit %s. Aborting.", hash))
		return 1
	}
	records := parseLogNameStatusZ(raw)
	if len(records) == 0 {
		say("Yellow", fmt.Sprintf("No file changes found for commit %s.", hash))
		return 0
	}

	say("DarkGray", fmt.Sprintf("Retrieving line-change volume: git diff-tree --numstat -r %s", hash))
	numRaw, ok := git(s.root, "diff-tree", "--no-commit-id", "--numstat", "-r", "-z", "-M", "--root", hash)
	if !ok {
		errBlock(fmt.Sprintf("Error: could not retrieve line change volume for commit %s. Aborting.", hash))
		return 1
	}
	stats := parseGitNumstatZ(numRaw)
	if len(stats) != len(records) {
		errBlock("Error: could not match line-change statistics to all changed files. Aborting.")
		return 1
	}

	// join the two outputs by path
	statByPath := map[string]fileDelta{}
	for _, st := range stats {
		statByPath[st.path] = st
	}
	all := make([]logFileRow, len(records))
	for i, rec := range records {
		name, parent := logSplitPath(rec.path)
		st := statByPath[rec.path]
		all[i] = logFileRow{
			code: rec.code, date: chosen.date, fileName: name, parent: parent,
			path: rec.path, ins: st.ins, del: st.del, binary: st.binary,
		}
	}
	logSortRows(all)

	// a carried filter that matches nothing is dropped so the first table isn't empty
	if s.filter != "" && len(logFilterRows(all, s.filter)) == 0 {
		say("Yellow", fmt.Sprintf("No files changed in %s match '%s'; showing all.", hash, s.filter))
		s.filter = ""
	}

	var selected []logFileRow
	for {
		view := logFilterRows(all, s.filter)
		title := fmt.Sprintf("Files changed in %s (%s)", hash, chosen.message)
		if s.filter != "" {
			title += fmt.Sprintf(" matching text filter: '%s'", s.filter)
			fmt.Println()
			say("Yellow", fmt.Sprintf("File table filtered by text: '%s'. Input 't' and press enter twice to view all files.", s.filter))
		}
		logFileTable(title+":", view, func(r logFileRow) (string, string) { return nameStatus(r.code) })

		say("DarkGray", "Syntax: separate by spaces for the listed IDs, hyphenate for the IDs in a range, prefix IDs with ^ to exclude them e.g. 1-3 5 ^2")
		say("DarkGray", "Switches: you can input 't' to input a new text filter")
		sel, ok := prompt("Input ID(s) of files to view, [blank] = default: 1, 'a' for all, a switch, or 'q' to quit, and press enter")
		sel = strings.TrimSpace(sel)
		if !ok || strings.EqualFold(sel, "q") {
			fmt.Println()
			fmt.Println("Quit.")
			return 0
		}

		// 't' re-filters: a blank term shows everything, a term matching nothing keeps the current list
		if strings.EqualFold(sel, "t") {
			fmt.Println()
			term, _ := prompt("Input a text filter (matches anywhere in the path), [blank] = list all and press enter")
			fmt.Println()
			term = strings.TrimSpace(term)
			if term != "" && len(logFilterRows(all, term)) == 0 {
				say("Yellow", fmt.Sprintf("No changed files match '%s'. Keeping the current list.", term))
				continue
			}
			s.filter = term
			continue
		}

		switch {
		case sel == "":
			selected = view[:1]
		case strings.EqualFold(sel, "a"):
			selected = view
		default:
			ids, reason := resolveSelection(sel, len(view))
			if reason != "" {
				errBlock("Error: " + reason + " Aborting.")
				return 1
			}
			if len(ids) == 0 {
				say("Yellow", "No files remain after exclusions. Quitting.")
				return 0
			}
			for _, id := range ids {
				selected = append(selected, view[id-1])
			}
		}
		break
	}

	if !logShowFileDiffs(s.root, hash, selected) {
		errBlock("Error: One or more selected files could not be shown. Aborting.")
		return 1
	}
	return 0
}
