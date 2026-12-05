// log.go - `ezgit log` (gitlog): browse commit history or one file's history. Port of Show-GitLog.ps1.
//
//	ezgit log                      recent commits on this branch: pick one, then the file(s) it changed
//	ezgit log develop --graph      graph of the commits HEAD has that develop doesn't
//	ezgit log origin/main -n 5     the last 5 commits your branch has that origin/main doesn't
//	ezgit log --on main            recent commits on main, without switching to it
//	ezgit log origin/main --on dev the commits dev has that origin/main doesn't
//	ezgit log --file -s stash      file mode: files whose path contains "stash", then one file's history
//	ezgit log -s "*stash*"         commit mode: the chosen commit's file table is filtered to "stash"
//	ezgit log -G "banana"          only commits that added or removed a line containing "banana"
//
// (git log -g, lowercase, walks the reflog instead; ezgit has that as its own command: ezgit reflog.)
//
// There are two modes. Commit mode lists commits (optionally as a graph); picking one lists the files
// it changed, and you pick one or more of those to see their diffs. File mode lists tracked and
// untracked files; picking one lists the commits that changed it (following renames), and you pick
// one to see the file's diff at that commit. 'f' and 'c' switch between the modes in a flat loop. The
// text filter never switches modes: it filters whichever file table you are looking at.
package commands

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// file mode asks for an optional filter before building a table bigger than this
	logFileFilterThreshold = 100
)

type logNameRecord struct{ marker, code, path string }

// logGraphRow is one line of `git log --graph` output: a commit with the graph art before it, or a
// continuation line that only carries graph art.
type logGraphRow struct {
	prefix string
	commitInfo
	continuation bool
}

// logFileRow is one row of a file table (a commit's changed files, or file mode's file list).
type logFileRow struct {
	code        string // name-status code from a commit/range (A, M, D, R100...)
	currentCode string // two-letter working-tree status (file mode without a target)
	date        time.Time
	fileName    string
	parent      string
	path        string
	ins, del    int
	binary      bool
	untracked   bool
}

type logSession struct {
	root    string
	remotes []string
	target  string
	on      string // --on: browse this branch's history instead of HEAD's ("" = HEAD)
	filter  string
	max     int
	graph   bool
	search  string // -G: only commits whose changes added or removed a line matching this ("" = all)
}

// tip is the commit whose history is being browsed: the --on branch, or HEAD (where you are).
func (s *logSession) tip() string {
	if s.on != "" {
		return s.on
	}
	return "HEAD"
}

// chooseCommit is also used by undo's commit picker.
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

// ---------- parsers ----------

// logSplitZ splits NUL-delimited git output, dropping empty fields.
func logSplitZ(raw string) []string {
	var out []string
	for _, f := range strings.Split(raw, "\x00") {
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

// parseLogNameStatusZ reads `--name-status -z` output into ordered records, resolving renames and
// copies to their new path. With a markerPrefix (e.g. "C=" from --format=C=...%x00) each record
// carries the most recent marker value. git log puts a newline between commits, so status and
// marker fields are trimmed of leading line breaks; path fields are kept exactly.
func parseLogNameStatusZ(raw, markerPrefix string) []logNameRecord {
	fields := logSplitZ(raw)
	var out []logNameRecord
	marker := ""
	for i := 0; i < len(fields); i++ {
		field := strings.TrimLeft(fields[i], "\r\n")
		if field == "" {
			continue
		}
		if markerPrefix != "" && strings.HasPrefix(field, markerPrefix) {
			marker = field[len(markerPrefix):]
			continue
		}
		code := field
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
		out = append(out, logNameRecord{marker, code, p})
	}
	return out
}

// parseLogGraphLines reads `git log --graph` output in the shared log format. The graph art before
// the hash becomes the row's prefix; lines with no commit (pure graph art) are continuation rows.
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

// logPathMatcher returns a PowerShell `-like "*filter*"` matcher (case-insensitive; * ? [] wildcards).
func logPathMatcher(filter string) func(string) bool {
	if strings.TrimSpace(filter) == "" {
		return func(string) bool { return true }
	}
	re := psWildcard("*" + filter + "*")
	return func(p string) bool { return re.MatchString(p) }
}

// logFilterPaths applies a user path filter while retaining Git's path spelling.
func logFilterPaths(paths []string, filter string) []string {
	match := logPathMatcher(filter)
	var out []string
	for _, p := range paths {
		if match(p) {
			out = append(out, p)
		}
	}
	return out
}

// logFilterRows filters file rows using the same matching rules as path arguments.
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

// logSplitPath splits a repo-relative (forward-slash) path into file name and parent ("." at the root).
func logSplitPath(p string) (name, parent string) {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:], p[:i]
	}
	return p, "."
}

// logSortRows orders file rows by directory and then by file name.
func logSortRows(rows []logFileRow) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := strings.ToLower(rows[i].parent), strings.ToLower(rows[j].parent)
		if a != b {
			return a < b
		}
		return strings.ToLower(rows[i].fileName) < strings.ToLower(rows[j].fileName)
	})
}

// logIsDigits reports whether a string can be interpreted as a numeric menu choice.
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

// logStatusColor colours the Status column from the full decoration, so a deduped 'origin/x'
// still reads as in sync.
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

var logCommitHeaders = []string{"Hash", "Date", "Author", "Message", "Status"}

// logCommitRows converts commit metadata into cells for the shared table renderer.
func logCommitRows(commits []commitInfo) [][]cell {
	rows := make([][]cell, len(commits))
	for i, c := range commits {
		rows[i] = []cell{
			{c.hash, ""},
			{c.date.Format(logDateLayout), "DarkGray"},
			{truncate(c.author, 25), "Gray"},
			{truncate(c.message, 50), ""},
			{c.decoration, logStatusColor(c.rawDecoration)},
		}
	}
	return rows
}

// ---------- rendering ----------

// logShowCommitGraph is a hand-rolled table for the graph view: the table helper's fixed-width
// columns can't preserve git's ASCII topology, so this keeps the graph art in a "Map" column while
// still giving every commit a selectable ID. Continuation rows show only their graph art.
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
			if strings.TrimSpace(r.prefix) != "" {
				fmt.Println(strings.Repeat(" ", idW) + pad(r.prefix, mapW))
			}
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

// logFileTable prints a file table. withStats adds the +/- line-volume columns.
func logFileTable(title string, rows []logFileRow, withStats bool, status func(logFileRow) (string, string)) {
	latest := noDate
	for _, r := range rows {
		if r.date.After(latest) {
			latest = r.date
		}
	}
	headers := []string{"Status", "Latest Commit", "File Name"}
	if withStats {
		headers = append(headers, "+", "-")
	}
	headers = append(headers, "Path")
	cells := make([][]cell, len(rows))
	for i, r := range rows {
		label, color := status(r)
		dateText, dateColor := r.date.Format(logDateLayout), "Gray"
		if r.date.Equal(latest) {
			dateColor = "Cyan"
		}
		if r.untracked {
			dateText = "-"
		}
		row := []cell{{label, color}, {dateText, dateColor}, {r.fileName, ""}}
		if withStats {
			ins, del := strconv.Itoa(r.ins), strconv.Itoa(r.del)
			if r.binary {
				ins, del = "-", "-"
			}
			row = append(row, cell{ins, "DarkGray"}, cell{del, "DarkGray"})
		}
		cells[i] = append(row, cell{r.parent, ""})
	}
	table(title, headers, cells, true)
}

// logGitCombined runs git in root and returns stdout and stderr together (like PowerShell's 2>&1).
func logGitCombined(root string, args ...string) (string, int) {
	out, err := gitCommand(root, args...).CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return string(out), exitErr.ExitCode()
	}
	return string(out), -1
}

// logColorArg supplies the color option supported by the installed Git version.
func logColorArg() string {
	if useColor {
		return "color.diff=always"
	}
	return "color.diff=false"
}

// logWriteHunks prints only the hunk body (and binary notices) of a diff, skipping the file header.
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

// logShowFileDiffs renders each file's diff at a commit with git show.
func logShowFileDiffs(root, hash string, files []logFileRow, scope []string, scopeText string) bool {
	failed := 0
	fmt.Println()
	fmt.Printf("Executing git show for %d file(s)\n", len(files))
	fmt.Println()
	for i, f := range files {
		ctx := ""
		if len(files) > 1 {
			ctx = fmt.Sprintf(" (file %d of %d)", i+1, len(files))
		}
		viewCmd := fmt.Sprintf("git show %s %s -- \"%s\"", scopeText, hash, f.path)
		label := fmt.Sprintf("Changes to %s in commit %s ", f.fileName, hash)
		bar := strings.Repeat("-", max(40, utf8.RuneCountInString(label)))
		say("DarkGray", fmt.Sprintf("Showing changes to %s in commit %s%s: %s", f.fileName, hash, ctx, viewCmd))
		say("DarkGray", bar)
		fmt.Println(label)
		say("DarkGray", bar)
		args := append([]string{"-c", logColorArg(), "show"}, scope...)
		out, code := logGitCombined(root, append(args, hash, "--", f.path)...)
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

// ---------- showing one commit ----------

// showCommit prints one commit for a person to read: who made it and when, its full message, the
// files it changed, then the changes themselves. Naming paths limits the changes shown (not the
// file list) to those files. It returns false, after printing an error, if git failed.
func showCommit(root, revision string, paths ...string) bool {
	detail, ok := readCommitDetail(root, revision)
	if !ok {
		errBlock(fmt.Sprintf("Error: could not read the commit '%s'.", revision))
		return false
	}
	when := detail.author.when
	fmt.Println()
	say("Cyan", "Commit "+detail.shortHash+": "+detail.subject)
	fmt.Printf("Author: %s <%s>, %s (%s)\n", detail.author.name, detail.author.email, when.Format(logDateLayout), elapsed(when))
	if detail.decoration != "" {
		fmt.Println("Branches and tags pointing here: " + detail.decoration)
	}
	if detail.isMerge() {
		fmt.Printf("This is a merge commit joining %d lines of history; its changes are shown compared with the first (the branch merged into).\n", len(detail.parents))
	}
	if detail.body != "" {
		fmt.Println()
		for _, line := range strings.Split(detail.body, "\n") {
			say("Gray", "    "+strings.TrimRight(line, "\r"))
		}
	}

	if len(detail.files) > 0 {
		rows := make([][]cell, len(detail.files))
		for i, f := range detail.files {
			label, color := nameStatus(f.code)
			ins, del := "+"+strconv.Itoa(f.ins), "-"+strconv.Itoa(f.del)
			if f.binary {
				ins, del = "binary", ""
			}
			rows[i] = []cell{{filepath.FromSlash(f.path), ""}, {label, color}, {ins, "Green"}, {del, "Red"}}
		}
		table(fmt.Sprintf("Files changed (%d):", len(detail.files)), []string{"File", "Change", "Added", "Removed"}, rows, false)
	}

	// --format= hides the header already printed above; -m --first-parent makes a merge show the
	// same changes as the file list instead of only the lines where both sides were combined.
	args := []string{"-c", logColorArg(), "show", "--format="}
	if detail.isMerge() {
		args = append(args, "-m", "--first-parent")
	}
	args = append(append(args, detail.hash, "--"), paths...)
	out, code := logGitCombined(root, args...)
	if strings.TrimSpace(out) != "" {
		fmt.Println()
		fmt.Println(strings.TrimRight(out, "\r\n"))
	}
	if code != 0 {
		say("Red", fmt.Sprintf("Error: could not show the changes (git exited with code %d).", code))
		return false
	}
	return true
}

// ---------- command ----------

// logParseArgs parses flags that may appear before, between or after the positional arguments
// (so `ezgit log develop --graph` works). Everything after "--" is positional. A negative maxPos
// means any number of positional arguments is allowed.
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

// runLog selects the requested log mode and starts its interactive session.
func runLog(args []string) int {
	fs, o := flagsFor("log", "[revision-target] [text-filter]")
	fileMode := fs.Bool("file", false, "start in file mode (pick a file, then one of its commits)")
	graph := fs.Bool("graph", false, "show the commit graph in commit mode ('g' toggles it)")
	var maxCommits int
	fs.IntVar(&maxCommits, "n", 20, "maximum commits to show (same as --max-commits)")
	fs.IntVar(&maxCommits, "max-commits", 20, "maximum commits to show")
	var textFilter string
	fs.StringVar(&textFilter, "s", "", "filename filter for the file table; wildcards * ? [] work")
	fs.StringVar(&textFilter, "text-filter", "", "filename filter for the file table (same as -s)")
	onBranch := fs.String("on", "", "browse another branch's history (e.g. --on main) without switching to it")
	// -G and --search are two names for the same setting, like -n and --max-commits above
	var search string
	fs.StringVar(&search, "G", "", "only commits that added or removed a line matching this text (a regular expression)")
	fs.StringVar(&search, "search", "", "only commits that added or removed a line matching this text (same as -G)")
	// lowercase -g is git's "walk the reflog" option, which ezgit has as its own command
	reflogWalk := fs.Bool("g", false, "git log -g walks the reflog; in ezgit use 'ezgit reflog' instead")
	pos, code, ok := logParseArgs(fs, args, 2)
	if !ok {
		return code
	}
	if *reflogWalk {
		return usageError("'git log -g' (walk the reflog) is its own command here: run 'ezgit reflog'.\n" +
			"Did you mean -G \"text\"? That finds the commits that added or removed some text.")
	}
	search = strings.TrimSpace(search)
	if strings.HasPrefix(search, "-") {
		return usageError("-G needs the text to search for, e.g. -G \"banana\"")
	}

	root := preflight()
	remotes, ok := listRemotes(root)
	if !ok {
		errBlock("Error: could not list configured Git remotes. Aborting.")
		return 1
	}
	if maxCommits < 1 {
		errBlock("Error: MaxCommits must be at least 1. Aborting.")
		return 1
	}
	s := &logSession{root: root, remotes: remoteNames(remotes), max: maxCommits, graph: *graph, search: search}
	s.filter = strings.TrimSpace(textFilter)
	if len(pos) > 0 {
		s.target = strings.TrimSpace(pos[0])
	}
	if len(pos) > 1 {
		s.filter = strings.TrimSpace(pos[1])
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

	showTip(*o, "The log shows your commit history: who changed what, when, and why.\n"+
		"This command displays your recent commits in a readable table, or the history of specific files "+
		"without needing to remember git log formatting flags.\n"+
		"Press 'f' at the commit table (or pass --file) for a more detailed view of individual file "+
		"histories; 'c' at the file table switches back.")

	// mode switches loop here rather than nesting calls, so bouncing between modes stays flat
	mode := "Commit"
	if *fileMode {
		mode = "File"
	}
	for {
		var next string
		var rc int
		if mode == "Commit" {
			next, rc = s.commitMode()
		} else {
			next, rc = s.fileMode()
		}
		if next == "" {
			return rc
		}
		mode = next
	}
}

// rangeHeader describes the revision range currently shown by the session.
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

// searchArgs returns the git log arguments for -G (nothing when no search was asked for). -G keeps
// only commits whose diff added or removed a line matching the text, so a commit that merely moved
// the text inside a line it also changed still counts, but one that never touched it does not.
func (s *logSession) searchArgs() []string {
	if s.search == "" {
		return nil
	}
	return []string{"-G", s.search}
}

// searchEcho is searchArgs as it appears in the echoed command, with a trailing space ("" if none).
func (s *logSession) searchEcho() string {
	if s.search == "" {
		return ""
	}
	return quoteArgs(s.searchArgs()) + " "
}

// searchHeader is the phrase added to a table header when -G is in use ("" if not).
func (s *logSession) searchHeader() string {
	if s.search == "" {
		return ""
	}
	return fmt.Sprintf(" that added or removed '%s'", s.search)
}

// verifyTarget checks that an explicitly requested revision or path can be resolved.
func (s *logSession) verifyTarget() bool {
	if !isCommit(s.root, s.target) {
		errBlock(fmt.Sprintf("Error: Revision target '%s' does not resolve to a commit. Aborting.", s.target))
		return false
	}
	return true
}

// logQuit returns the common result for a user-initiated log exit.
func logQuit() (string, int) {
	fmt.Println()
	fmt.Println("Quit.")
	fmt.Println()
	return "", 0
}

// commitMode lists commits (table or graph) and lets the person pick one. It returns the next mode
// to switch to, or "" with an exit code when the command is done.
func (s *logSession) commitMode() (string, int) {
	var rangeArgs []string
	var header string
	diffCount := 0
	if s.target == "" && s.on != "" {
		rangeArgs = []string{s.on, "-" + strconv.Itoa(s.max)}
		header = "Recent commits on " + s.on
	} else if s.target == "" {
		out, ok := git(s.root, "rev-parse", "--abbrev-ref", "HEAD")
		branch := strings.TrimSpace(out)
		if !ok || branch == "" {
			errBlock("Error: could not resolve the current branch. Aborting.")
			return "", 1
		}
		rangeArgs = []string{"-" + strconv.Itoa(s.max)}
		if branch == "HEAD" {
			branch = "current branch"
		}
		header = "Recent commits on " + branch
	} else {
		if !s.verifyTarget() {
			return "", 1
		}
		tip := s.tip()
		say("DarkGray", fmt.Sprintf("Counting commits between %s and %s: git rev-list --count %s..%s", s.target, tip, s.target, tip))
		out, ok := git(s.root, "rev-list", "--count", s.target+".."+tip)
		n, err := strconv.Atoi(strings.TrimSpace(out))
		if !ok || err != nil {
			errBlock(fmt.Sprintf("Error: could not count commits between %s and %s. Aborting.", s.target, tip))
			return "", 1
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
	header += s.searchHeader()

	var chosen commitInfo
	for {
		args := append([]string{"log"}, commitLogArgs()...)
		action, graphEcho := "Retrieving formatted commit history", ""
		if s.graph {
			args = append(args, "--graph", "--topo-order")
			action, graphEcho = "Retrieving visual commit topology and history", "--graph --topo-order "
		}
		args = append(args, s.searchArgs()...)
		args = append(args, rangeArgs...)
		say("DarkGray", fmt.Sprintf("%s: git log --format=%s %s --decorate=short %s%s%s",
			action, commitLogFormat, commitLogDateEcho, graphEcho, s.searchEcho(), strings.Join(rangeArgs, " ")))
		out, ok := git(s.root, args...)
		if !ok {
			errBlock("Error: git log failed. Aborting.")
			return "", 1
		}
		if strings.TrimSpace(out) == "" {
			if s.search != "" {
				say("Yellow", fmt.Sprintf("No commits in this range added or removed '%s'.", s.search))
				say("DarkGray", "-G is case-sensitive and reads the text as a regular expression (so . * [ ] are special); try a shorter piece of it.")
				return "", 0
			}
			say("Yellow", "No commit history found for the specified range.")
			return "", 0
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
			return "", 0
		}

		fmt.Println()
		say("Gray", header+":")
		if s.graph {
			logShowCommitGraph(rows)
		} else {
			table("", logCommitHeaders, logCommitRows(commits), true)
		}

		fmt.Println()
		say("DarkGray", "Switches: you can input 'f' for file mode, 'g' to toggle the graph view, 's' to set the file text filter")
		pick, ok := prompt("Input ID of commit to inspect, [blank] = default: 1, a switch, or 'q' to quit, and press enter")
		fmt.Println()
		pick = strings.TrimSpace(pick)
		if !ok || strings.EqualFold(pick, "q") {
			fmt.Println("Quit.")
			fmt.Println()
			return "", 0
		}
		if strings.EqualFold(pick, "g") {
			s.graph = !s.graph
			if s.target != "" && diffCount > 0 {
				header = s.rangeHeader() + s.searchHeader()
			}
			continue
		}
		if strings.EqualFold(pick, "f") {
			fmt.Println("Switched to File mode.")
			return "File", 0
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
			return "", 1
		}
		id, err := strconv.Atoi(pick)
		if err != nil || id < 1 || id > len(commits) {
			errBlock(fmt.Sprintf("Error: ID '%s' is out of range (1-%d). Aborting.", pick, len(commits)))
			return "", 1
		}
		chosen = commits[id-1]
		break
	}
	return s.showCommit(chosen)
}

// showCommit lists what a commit changed, lets the person pick file(s) (filtered by the text
// filter, re-filterable with 't'), and shows their diffs.
func (s *logSession) showCommit(chosen commitInfo) (string, int) {
	hash := chosen.hash
	// A merge lists nothing by default, so compare it explicitly with its first parent: diff-tree
	// silently ignores --first-parent, so the parent hash is passed instead, which keeps this list to
	// files that `git show -m --first-parent` can actually display. A root commit needs --root.
	parents, ok := commitParents(s.root, hash)
	if !ok {
		errBlock(fmt.Sprintf("Error: could not resolve parents for commit %s. Aborting.", hash))
		return "", 1
	}
	isMerge := len(parents) > 1
	treeScope := []string{"--root"}
	showScope, showScopeText := []string{"--format="}, "--format="
	if isMerge {
		treeScope = []string{parents[0]}
		showScope, showScopeText = []string{"--format=", "-m", "--first-parent"}, "--format= -m --first-parent"
	}

	say("DarkGray", fmt.Sprintf("Listing files changed in commit %s: git diff-tree --name-status -r %s", hash, hash))
	nsArgs := append([]string{"diff-tree", "--no-commit-id", "--name-status", "-r", "-z", "-M"}, treeScope...)
	raw, ok := git(s.root, append(nsArgs, hash)...)
	if !ok {
		errBlock(fmt.Sprintf("Error: could not retrieve files changed in commit %s. Aborting.", hash))
		return "", 1
	}
	records := parseLogNameStatusZ(raw, "")
	if len(records) == 0 {
		say("Yellow", fmt.Sprintf("No file changes found for commit %s.", hash))
		fmt.Println()
		return "", 0
	}

	say("DarkGray", fmt.Sprintf("Retrieving line-change volume for changed files: git diff-tree --numstat -r %s", hash))
	numArgs := append([]string{"diff-tree", "--no-commit-id", "--numstat", "-r", "-z", "-M"}, treeScope...)
	numRaw, ok := git(s.root, append(numArgs, hash)...)
	if !ok {
		errBlock(fmt.Sprintf("Error: could not retrieve line change volume for commit %s. Aborting.", hash))
		return "", 1
	}
	stats := parseGitNumstatZ(numRaw)
	// name-status and numstat list the same files; a count mismatch means a parse problem
	if len(stats) != len(records) {
		errBlock(fmt.Sprintf("Error: could not match line-change statistics to all changed files in commit %s. Aborting.", hash))
		return "", 1
	}
	statByPath := map[string]fileDelta{}
	for _, st := range stats {
		statByPath[st.path] = st
	}
	all := make([]logFileRow, len(records))
	for i, rec := range records {
		name, parent := logSplitPath(rec.path)
		st := statByPath[rec.path]
		all[i] = logFileRow{code: rec.code, date: chosen.date, fileName: name, parent: parent, path: rec.path,
			ins: st.ins, del: st.del, binary: st.binary}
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
		logFileTable(title+":", view, true, func(r logFileRow) (string, string) { return nameStatus(r.code) })

		say("DarkGray", "Syntax: separate by spaces for the listed IDs, hyphenate for the IDs in a range, prefix IDs with ^ to exclude them e.g. 1-3 5 ^2")
		say("DarkGray", "Switches: you can input 't' to input a new text filter")
		sel, ok := prompt("Input ID(s) of files to view, [blank] = default: 1, 'a' for all, a switch, or 'q' to quit, and press enter")
		sel = strings.TrimSpace(sel)
		if !ok || strings.EqualFold(sel, "q") {
			return logQuit()
		}
		// 't' re-filters; a blank term shows all, a term that matches nothing keeps the current list
		if strings.EqualFold(sel, "t") || strings.EqualFold(sel, "s") {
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
				return "", 1
			}
			if len(ids) == 0 {
				fmt.Println()
				say("Yellow", "No files remain after exclusions. Quitting.")
				fmt.Println()
				return "", 0
			}
			for _, id := range ids {
				selected = append(selected, view[id-1])
			}
		}
		break
	}

	if isMerge {
		fmt.Println()
		say("DarkGray", fmt.Sprintf("Commit %s is a merge; showing its changes against the first parent.", hash))
	}
	if !logShowFileDiffs(s.root, hash, selected, showScope, showScopeText) {
		errBlock("Error: One or more selected files could not be shown. Aborting.")
		return "", 1
	}
	return "", 0
}

// fileMode lists tracked and untracked files (or, with a target, the files changed in
// target..HEAD), lets the person pick one, then shows its history and a diff at a chosen commit.
func (s *logSession) fileMode() (string, int) {
	untracked := map[string]bool{}
	current := map[string]string{}
	var rangeArgs []string
	rangeText := ""
	tip := s.tip()
	if s.target != "" {
		rangeArgs = []string{s.target + ".." + tip}
		rangeText = s.target + ".." + tip + " "
	} else if s.on != "" {
		rangeArgs = []string{s.on}
		rangeText = s.on + " "
	}

	var all []string
	if s.target != "" {
		if !s.verifyTarget() {
			return "", 1
		}
		say("DarkGray", fmt.Sprintf("Finding files changed vs %s: git log %s..%s --name-status -M", s.target, s.target, tip))
		raw, ok := git(s.root, "log", s.target+".."+tip, "--format=", "--name-status", "-z", "-M")
		if !ok {
			errBlock(fmt.Sprintf("Error: could not retrieve files changed vs %s. Aborting.", s.target))
			return "", 1
		}
		seen := map[string]bool{}
		for _, rec := range parseLogNameStatusZ(raw, "") {
			if !seen[rec.path] {
				seen[rec.path] = true
				all = append(all, rec.path)
			}
		}
		if len(all) == 0 {
			say("Yellow", fmt.Sprintf("No files changed between %s and %s.", s.target, tip))
			fmt.Println()
			return "", 0
		}
	} else if s.on != "" {
		// another branch's files: what its latest commit contains (your working folder isn't involved)
		say("DarkGray", fmt.Sprintf("Finding files on %s: git ls-tree -r --name-only %s", s.on, s.on))
		raw, ok := git(s.root, "ls-tree", "-r", "--name-only", "-z", s.on)
		if !ok {
			errBlock(fmt.Sprintf("Error: could not list the files on %s. Aborting.", s.on))
			return "", 1
		}
		all = logSplitZ(raw)
	} else {
		say("DarkGray", "Finding tracked files: git ls-files")
		say("DarkGray", "Finding untracked files: git ls-files --others --exclude-standard")
		tracked, ok := git(s.root, "ls-files", "-z")
		if !ok {
			errBlock("Error: git ls-files failed while retrieving tracked files. Aborting.")
			return "", 1
		}
		others, ok := git(s.root, "ls-files", "-z", "--others", "--exclude-standard")
		if !ok {
			errBlock("Error: git ls-files --others failed while retrieving untracked files. Aborting.")
			return "", 1
		}
		seen := map[string]bool{}
		for _, p := range logSplitZ(tracked) {
			if !seen[p] {
				seen[p] = true
				all = append(all, p)
			}
		}
		for _, p := range logSplitZ(others) {
			untracked[p] = true
			if !seen[p] {
				seen[p] = true
				all = append(all, p)
			}
		}
		say("DarkGray", "Checking working tree status: git status")
		st, ok := readStatus(s.root)
		if !ok {
			errBlock("Error: could not inspect working tree status. Aborting.")
			return "", 1
		}
		for _, e := range st {
			current[e.path] = e.code
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return strings.ToLower(all[i]) < strings.ToLower(all[j]) })

	matched := logFilterPaths(all, s.filter)
	// listing (and log-walking) every file of a large repo is slow, so offer a filter first
	if s.filter == "" && len(all) > logFileFilterThreshold {
		for {
			fmt.Println()
			term, ok := prompt(fmt.Sprintf("%d files found. Input a text filter to filter (matches anywhere in the path), "+
				"[blank] = list all matches, or 'q' to quit, and press enter", len(all)))
			fmt.Println()
			term = strings.TrimSpace(term)
			if !ok || strings.EqualFold(term, "q") {
				fmt.Println("Quit.")
				fmt.Println()
				return "", 0
			}
			if term == "" {
				break
			}
			filtered := logFilterPaths(all, term)
			if len(filtered) == 0 {
				say("Yellow", fmt.Sprintf("No files match '%s'.", term))
				continue
			}
			matched, s.filter = filtered, term
			break
		}
	}
	if len(matched) == 0 {
		say("Yellow", fmt.Sprintf("No files match '%s'.", s.filter))
		fmt.Println()
		return "", 0
	}

	hasHistory := hasCommits(s.root)

	// rows are cached across re-filters, so only newly revealed files cost a log walk
	cache := map[string]logFileRow{}
	var fixed logFileRow
	for {
		var toBuild []string
		need := map[string]bool{}
		for _, p := range matched {
			if _, ok := cache[p]; !ok {
				toBuild = append(toBuild, p)
				need[p] = true
			}
		}
		trackedTarget := 0
		for _, p := range toBuild {
			if !untracked[p] {
				trackedTarget++
			}
		}
		untrackedTarget := len(toBuild) - trackedTarget
		dates, codes, stats := map[string]time.Time{}, map[string]string{}, map[string]fileDelta{}

		if trackedTarget > 0 && hasHistory {
			say("DarkGray", fmt.Sprintf("Retrieving latest commit and status for %d tracked file(s): git log %s--name-status -z -M", trackedTarget, rangeText))
			args := append(append([]string{"log"}, rangeArgs...), commitLogDateArg, "--format=C=%ad%x00", "--name-status", "-z", "-M")
			raw, ok := git(s.root, args...)
			if !ok {
				errBlock("Error: could not retrieve file commit/status information. Aborting.")
				return "", 1
			}
			for _, rec := range parseLogNameStatusZ(raw, "C=") {
				if need[rec.path] {
					if _, done := dates[rec.path]; !done {
						dates[rec.path], codes[rec.path] = parseLogDate(rec.marker), rec.code
					}
				}
				if len(dates) >= trackedTarget {
					break
				}
			}
			// +/- volumes only appear in compare mode
			if s.target != "" {
				say("DarkGray", fmt.Sprintf("Retrieving line-change volume for %d tracked file(s): git log %s--numstat -z -M", trackedTarget, rangeText))
				args := append(append([]string{"log"}, rangeArgs...), "--format=", "--numstat", "-z", "-M")
				raw, ok := git(s.root, args...)
				if !ok {
					errBlock("Error: could not retrieve file line-change statistics. Aborting.")
					return "", 1
				}
				for _, st := range parseGitNumstatZ(raw) {
					if _, done := stats[st.path]; need[st.path] && !done {
						stats[st.path] = st
					}
					if len(stats) >= trackedTarget {
						break
					}
				}
			}
		}

		if len(toBuild) > 0 {
			what := fmt.Sprintf("%d tracked file(s)", trackedTarget)
			if untrackedTarget > 0 {
				what = fmt.Sprintf("%d file(s) (%d tracked, %d untracked)", len(toBuild), trackedTarget, untrackedTarget)
			}
			say("DarkGray", "Building table for "+what)
		}
		for _, p := range toBuild {
			name, parent := logSplitPath(p)
			row := logFileRow{code: "M", currentCode: current[p], date: noDate, fileName: name, parent: parent,
				path: p, untracked: untracked[p]}
			if c, ok := codes[p]; ok {
				row.code = c
			}
			if d, ok := dates[p]; ok {
				row.date = d
			}
			if st, ok := stats[p]; ok {
				row.ins, row.del, row.binary = st.ins, st.del, st.binary
			}
			cache[p] = row
		}

		rows := make([]logFileRow, len(matched))
		for i, p := range matched {
			rows[i] = cache[p]
		}
		logSortRows(rows)

		title := "Tracked and untracked files"
		if s.target != "" {
			title = "Files changed vs " + s.target
		} else if s.on != "" {
			title = "Files on " + s.on
		}
		if s.filter != "" {
			title += fmt.Sprintf(" matching text filter: '%s'", s.filter)
			fmt.Println()
			say("Yellow", fmt.Sprintf("File table filtered by text: '%s'. Input 't' and press enter twice to view all files.", s.filter))
		}
		logFileTable(title+":", rows, s.target != "", func(r logFileRow) (string, string) {
			switch {
			case r.untracked:
				return "Untracked", "Green"
			case s.target != "":
				return nameStatus(r.code)
			case r.currentCode != "":
				return describe(r.currentCode)
			}
			return "Unmodified", "DarkGray"
		})

		// default to the most recently committed file
		defaultID, latest := 1, noDate
		for i, r := range rows {
			if r.date.After(latest) {
				defaultID, latest = i+1, r.date
			}
		}
		say("DarkGray", "Switches: you can input 't' to input a new text filter, 'c' for commit mode")
		pick, ok := prompt(fmt.Sprintf("Input ID of the file to see its history, [blank] = default: %d, a switch, or 'q' to quit, and press enter", defaultID))
		pick = strings.TrimSpace(pick)
		if !ok || strings.EqualFold(pick, "q") {
			return logQuit()
		}
		if strings.EqualFold(pick, "c") {
			fmt.Println()
			fmt.Println("Switched to Commit mode.")
			return "Commit", 0
		}
		if strings.EqualFold(pick, "t") || strings.EqualFold(pick, "s") {
			fmt.Println()
			term, _ := prompt("Input a text filter (matches anywhere in the path), [blank] = list all, and press enter")
			term = strings.TrimSpace(term)
			next := logFilterPaths(all, term)
			if len(next) == 0 {
				say("Yellow", fmt.Sprintf("No files match '%s'. Keeping the current list.", term))
				continue
			}
			matched, s.filter = next, term
			continue
		}
		fmt.Println()
		if pick == "" {
			pick = strconv.Itoa(defaultID)
		}
		if !logIsDigits(pick) {
			errBlock(fmt.Sprintf("Error: Invalid input '%s'. Input a single file ID.", pick))
			return "", 1
		}
		id, err := strconv.Atoi(pick)
		if err != nil || id < 1 || id > len(rows) {
			errBlock(fmt.Sprintf("Error: ID '%s' is out of range (1-%d). Aborting.", pick, len(rows)))
			return "", 1
		}
		fixed = rows[id-1]
		break
	}

	if fixed.untracked {
		return s.showUntracked(fixed)
	}
	return s.showFileHistory(fixed, rangeArgs, rangeText)
}

// showUntracked renders an untracked file's whole contents as an add-diff against /dev/null.
func (s *logSession) showUntracked(f logFileRow) (string, int) {
	diffCmd := fmt.Sprintf("git diff --no-index -- /dev/null \"%s\"", f.path)
	fmt.Println()
	say("DarkGray", f.path+" is untracked (no commit history); showing its working-tree contents.")
	say("DarkGray", "Showing untracked file: "+diffCmd)
	label := fmt.Sprintf("Untracked file %s (working tree) ", f.fileName)
	bar := strings.Repeat("-", max(40, utf8.RuneCountInString(label)))
	say("DarkGray", bar)
	fmt.Println(label)
	say("DarkGray", bar)
	// --no-index exits 1 when the files differ, which they always do against /dev/null
	out, code := logGitCombined(s.root, "-c", logColorArg(), "diff", "--no-index", "--", "/dev/null", f.path)
	if code < 0 || code > 1 {
		errBlock("Error: could not read untracked file diff. Aborting.")
		return "", 1
	}
	logWriteHunks(out)
	say("DarkGray", bar)
	fmt.Println()
	return "", 0
}

// showFileHistory lists the commits that changed a file (following renames, scoped to the target
// range if any) and shows the file's diff at the chosen commit, using the path it had there.
func (s *logSession) showFileHistory(f logFileRow, rangeArgs []string, rangeText string) (string, int) {
	n := strconv.Itoa(s.max)
	// -G (if given) goes into both queries so they list the same commits and pathAt lines up
	rangeArgs = append(s.searchArgs(), rangeArgs...)
	rangeText = s.searchEcho() + rangeText
	say("DarkGray", fmt.Sprintf("Retrieving history for %s: git log --follow -n %s --format=\"%s\" %s --decorate=short %s-- \"%s\"",
		f.path, n, commitLogFormat, commitLogDateEcho, rangeText, f.path))
	args := append(append([]string{"log", "--follow", "-n", n}, commitLogArgs()...), rangeArgs...)
	out, ok := git(s.root, append(args, "--", f.path)...)
	if !ok {
		errBlock("Error: could not load the file's commit history. Aborting.")
		return "", 1
	}
	commits := parseLogLines(nonEmptyLines(out), s.remotes)

	say("DarkGray", fmt.Sprintf("Retrieving path history for %s: git log --follow -n %s --format=\"C=%%h%%x00\" --name-status -z -M %s-- \"%s\"",
		f.path, n, rangeText, f.path))
	nsArgs := append([]string{"log", "--follow", "-n", n, "--format=C=%h%x00", "--name-status", "-z", "-M"}, rangeArgs...)
	nsRaw, ok := git(s.root, append(nsArgs, "--", f.path)...)
	if !ok {
		errBlock("Error: could not retrieve the file's path history. Aborting.")
		return "", 1
	}
	pathAt := map[string]string{}
	for _, rec := range parseLogNameStatusZ(nsRaw, "C=") {
		if rec.marker != "" {
			pathAt[rec.marker] = rec.path
		}
	}

	if len(commits) == 0 {
		scope := ""
		if s.target != "" {
			scope = " in " + s.target + ".." + s.tip()
		} else if s.on != "" {
			scope = " on " + s.on
		}
		say("Yellow", fmt.Sprintf("No commit history found for %s%s%s.", f.path, scope, s.searchHeader()))
		fmt.Println()
		return "", 0
	}
	header := "History of " + f.path
	if s.target != "" {
		header += " vs " + s.target
	}
	header += s.searchHeader()
	fmt.Println()
	say("Gray", header+":")
	table("", logCommitHeaders, logCommitRows(commits), true)

	// blank defaults to the most recently dated commit
	defaultID := 1
	for i, c := range commits {
		if c.date.After(commits[defaultID-1].date) {
			defaultID = i + 1
		}
	}
	fmt.Println()
	pick, ok := prompt(fmt.Sprintf("Input ID of commit to inspect, [blank] = default: %d, or 'q' to quit, and press enter", defaultID))
	pick = strings.TrimSpace(pick)
	if !ok || strings.EqualFold(pick, "q") {
		return logQuit()
	}
	if pick == "" {
		pick = strconv.Itoa(defaultID)
	}
	if !logIsDigits(pick) {
		errBlock(fmt.Sprintf("Error: Invalid input '%s'. Input a single commit ID.", pick))
		return "", 1
	}
	id, err := strconv.Atoi(pick)
	if err != nil || id < 1 || id > len(commits) {
		errBlock(fmt.Sprintf("Error: ID '%s' is out of range (1-%d). Aborting.", pick, len(commits)))
		return "", 1
	}
	hash := commits[id-1].hash

	parents, ok := commitParents(s.root, hash)
	if !ok {
		errBlock(fmt.Sprintf("Error: could not inspect commit %s. Aborting.", hash))
		return "", 1
	}
	showScope, showScopeText := []string{"--format="}, "--format="
	switch {
	case len(parents) > 1:
		showScope, showScopeText = []string{"--format=", "-m", "--first-parent"}, "--format= -m --first-parent"
		fmt.Println()
		say("DarkGray", fmt.Sprintf("Commit %s is a merge; showing its changes against the first parent.", hash))
	case len(parents) == 0:
		showScope, showScopeText = []string{"--format=", "--root"}, "--format= --root"
		fmt.Println()
		say("DarkGray", fmt.Sprintf("Commit %s is the root commit; showing the file as a new file.", hash))
	}
	path := f.path
	if p, ok := pathAt[hash]; ok {
		path = p
	}
	name, parent := logSplitPath(path)
	file := logFileRow{path: path, fileName: name, parent: parent}
	if !logShowFileDiffs(s.root, hash, []logFileRow{file}, showScope, showScopeText) {
		errBlock("Error: The selected file could not be shown. Aborting.")
		return "", 1
	}
	return "", 0
}

// recentCommits lists recent commits, optionally limited to a revision range or to commits that
// touched given paths, and prints them as a table when a title is given. An empty repository is
// not an error: it returns no commits. ok is false only if git failed (an error is printed).
// to do: split the terminal presentation from this repo query out to the ui package
func recentCommits(root string, count int, title, revRange string, paths []string) (commits []commitInfo, ok bool) {
	if !hasCommits(root) {
		return nil, true
	}
	remoteList, _ := listRemotes(root)
	remotes := remoteNames(remoteList)

	args := append([]string{"log", "-n", strconv.Itoa(count)}, commitLogArgs()...)
	if revRange != "" {
		// split on spaces so a caller can pass several revisions, e.g. "HEAD --not --remotes=origin";
		// Git never allows spaces in branch or tag names, so this can't split a name in two
		args = append(args, strings.Fields(revRange)...)
	}
	if len(paths) > 0 {
		args = append(args, "--")
		args = append(args, paths...)
	}

	echo := fmt.Sprintf("git log -n %d --format=%s %s --decorate=short", count, commitLogFormat, commitLogDateEcho)
	if revRange != "" {
		echo += " " + revRange
	}
	if len(paths) > 0 {
		var shown []string
		for _, p := range paths[:min(3, len(paths))] {
			shown = append(shown, `"`+p+`"`)
		}
		more := ""
		if len(paths) > 3 {
			more = fmt.Sprintf(" ... (+%d more)", len(paths)-3)
		}
		echo += " -- " + strings.Join(shown, " ") + more
	}
	say("DarkGray", "Retrieving recent commits: "+echo)

	out, gitOK := git(root, args...)
	if !gitOK {
		fmt.Println()
		say("Red", "Error: could not retrieve recent commits. Aborting.")
		fmt.Println()
		return nil, false
	}
	commits = parseLogLines(nonEmptyLines(out), remotes)

	if title != "" && len(commits) > 0 {
		// Decorations are coloured by where the commit is referenced; the displayed
		// decoration has already been simplified by parseLogLines.
		say("Gray", title)
		rows := make([][]cell, len(commits))
		for i, c := range commits {
			raw := strings.ToLower(c.rawDecoration)
			color := "Gray"
			switch {
			case strings.Contains(raw, "head ->") && strings.Contains(raw, "origin/"):
				color = "Green"
			case strings.Contains(raw, "head ->"):
				color = "Cyan"
			case strings.Contains(raw, "origin/"):
				color = "Blue"
			}
			rows[i] = []cell{
				{c.hash, ""},
				{c.date.Format(logDateLayout), "DarkGray"},
				{truncate(c.message, 50), ""},
				{c.decoration, color},
			}
		}
		table("", []string{"Hash", "Date", "Message", "Status"}, rows, true)
	}
	return commits, true
}
