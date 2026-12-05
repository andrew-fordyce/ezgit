package git

import (
	"regexp"
	"strings"
	"strconv"
	"time"
)

// Commit contains the Git data needed by commit pickers and tables.
// decoration is the cleaned display form; rawDecoration preserves all refs
// for colouring and other presentation decisions.
type Commit struct {
	Hash          string
	Date          time.Time
	Author        string
	Decoration    string
	RawDecoration string
	Message       string
}

// shortHash shortens a full commit hash to the 7 characters people usually see. Git itself may use
// more when 7 would be ambiguous, so use this for display, not for naming a commit to git.
func shortHash(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}

// ---------- commit log format ----------

// Every commit list (recent commits, log mode, graphs, file history) asks Git
// for this one layout so that parseLogLines can read all of them. The fields
// are hash::date::author::decoration::subject; the subject comes last so it
// may itself contain "::".
const (
	CommitLogFormat   = "%h::%ad::%an::%d::%s"
	commitLogDateArg  = "--date=format:%Y-%m-%d %H:%M:%S"
	CommitLogDateEcho = "--date=format:'%Y-%m-%d %H:%M:%S'" // commitLogDateArg as shown to the user
	// LogDateLayout is how ezgit asks git to write dates (--date=format:%Y-%m-%d %H:%M:%S and
	// %(committerdate:format:...)), in Go's layout notation.
	LogDateLayout = "2006-01-02 15:04:05"
)

// CommitLogArgs returns the `git log` options that produce commitLogFormat
// output. Callers add their own limits, ranges, and paths around them.
func CommitLogArgs() []string {
	return []string{"--format=" + CommitLogFormat, commitLogDateArg, "--decorate=short"}
}

// recentCommitsArgs builds the 'git log' arguments for RecentCommits
func recentCommitsArgs(count int, revRange string, paths []string) []string {
	args := append([]string{"log", "-n", strconv.Itoa(count)}, CommitLogArgs()...)
	if revRange != "" {
		//split on spaces so a caller passes several revisions as git never allows spaces in a branch or tag name
		args = append(args, strings.Fields(revRange)...)
	}
	if len(paths) > 0 {
		args = append(args, "--")
		args = append(args, paths...)
	}
	return args
}

// RecentCommits lists up to n commits, newest first, optionally limited to a revision range
// or to commits that touched a given path(s), an empty repository is not an error, it returns
// no commits, ok is false only if git fails
func RecentCommits(root string, count int, revRange string, paths []string) (commits []Commit, ok bool) {
	if !HasCommits(root) {
		return nil, true
	}
	remoteList, _ := listRemotes(root)
	out, ok := git(root, recentCommitsArgs(count, revRange, paths)...)
	if !ok {
		return nil, false
	}
	return ParseLog(out, remoteNames(remoteList)), true
}

// ---------- recent commits ----------

var (
	logLine       = regexp.MustCompile(`^(.*?)([a-f0-9]{4,40})::(.*)$`)
	decorationCap = regexp.MustCompile(`^\s*\(|\)$`)
)

// noDate stands in for a missing or unreadable date; it sorts after every real date in a newest-first
// list.
var noDate = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)

// parseLogDate reads a date written in logDateLayout, or returns noDate when it can't, so a row with a
// malformed date is still shown instead of being dropped.
func parseLogDate(s string) time.Time {
	t, err := time.Parse(LogDateLayout, strings.TrimSpace(s))
	if err != nil {
		return noDate
	}
	return t
}

// ParseLog reads git log output written with CommitLogArgs, one commit per line, remotes are the 
// remote names, use this to drop the origin/x from a decoration when a local x is there too
func ParseLog(out string, remotes []string) []Commit {
	var commits []Commit
	for _, line := range nonEmptyLines(out) {
		if _, c, ok := ParseLogGraphLine(line, remotes); ok {
			commits = append(commits, c)
		}
	}
	return commits
}

// ParseLogGraphLine reads one line of git log --graph output in the shared log output format, prefix
// is the grpah art before the hash, which is empty without --graph, ok is false for a line that carries
// only graph art
func ParseLogGraphLine(line string, remotes []string) (refix string, c Commit, ok bool) {
	m := logLine.FindStringSubmatch(strings.TrimRight(line, "\r"))
	if m == nil {
		return "", Commit{}, false
	}
	parts := strings.SplitN(m[3], "::", 4)
	// keep malformed dates displayed instead of discarding commit 
	c = Commit{Hash: m[2], Date: parseLogDate(parts[0])}
	if len(parts) > 1 {
		c.Author = strings.TrimSpace(parts[1])
	}
	if len(parts) > 2 {
		c.RawDecoration = decorationCap.ReplaceAllString(strings.TrimSpace(parts[2]), "")
	}
	c.Decoration = dedupeDecoration(c.RawDecoration, remotes)
	if len(parts) > 3 {
		c.Message = strings.TrimSpace(parts[3])
	}
	return m[1], c, true
}

// parseLogLines reads lines in the shared log format "hash::date::author::decoration::subject".
func parseLogLines(lines []string, remotes []string) []Commit {
	var commits []Commit
	for _, line := range lines {
		m := logLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		parts := strings.SplitN(m[3], "::", 4)
		// Keep malformed dates displayable instead of discarding an otherwise useful commit.
		c := commitInfo{hash: m[2], date: parseLogDate(parts[0])}
		if len(parts) > 1 {
			c.author = strings.TrimSpace(parts[1])
		}
		if len(parts) > 2 {
			c.rawDecoration = decorationCap.ReplaceAllString(strings.TrimSpace(parts[2]), "")
		}
		c.decoration = dedupeDecoration(c.rawDecoration, remotes)
		if len(parts) > 3 {
			c.message = strings.TrimSpace(parts[3])
		}
		commits = append(commits, c)
	}
	return commits
}

// hasPrefixFold reports whether s starts with prefix, ignoring case (like PowerShell's -like).
func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// dedupeDecoration drops 'origin/x' from a ref list when a local 'x' is on the same commit, so the
// table doesn't show the same branch name twice.
func dedupeDecoration(raw string, remotes []string) string {
	if raw == "" || len(remotes) == 0 {
		return raw
	}
	var refs []string
	for _, r := range regexp.MustCompile(`,\s*`).Split(raw, -1) {
		if r != "" {
			refs = append(refs, r)
		}
	}
	isRemote := func(name string) (string, bool) {
		for _, rn := range remotes {
			if hasPrefixFold(name, rn+"/") {
				return rn, true
			}
		}
		return "", false
	}

	local := map[string]bool{}
	// Record local branch names first; remote copies can then be removed in one pass.
	for _, r := range refs {
		if hasPrefixFold(r, "tag: ") {
			continue
		}
		name := r
		if hasPrefixFold(name, "HEAD -> ") {
			name = name[len("HEAD -> "):]
		}
		if _, remote := isRemote(name); !remote {
			local[strings.ToLower(name)] = true
		}
	}

	var kept []string
	for _, r := range refs {
		drop := false
		if !hasPrefixFold(r, "tag: ") {
			if rn, remote := isRemote(r); remote && local[strings.ToLower(r[len(rn)+1:])] {
				drop = true
			}
		}
		if !drop {
			kept = append(kept, r)
		}
	}
	return strings.Join(kept, ", ")
}

func recentCommits(root string, count int, revRange string, paths []string) (Commits []Commit, ok bool) {
if !HasCommits(root) {
		return nil, true
	}
	remoteList, _ := listRemotes(root)
	remotes := remoteNames(remoteList)

	args := append([]string{"log", "-n", strconv.Itoa(count)}, CommitLogArgs()...)
	if revRange != "" {
		// split on spaces so a caller can pass several revisions, e.g. "HEAD --not --remotes=origin";
		// Git never allows spaces in branch or tag names, so this can't split a name in two
		args = append(args, strings.Fields(revRange)...)
	}
	if len(paths) > 0 {
		args = append(args, "--")
		args = append(args, paths...)
	}

	echo := fmt.Sprintf("git log -n %d --format=%s %s --decorate=short", count, CommitLogFormat, CommitLogDateEcho)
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

	out, gitOK := git(root, args...)
	if !gitOK {
		return nil, false
	}
	commits = parseLogLines(nonEmptyLines(out), remotes)

	return commits, true
}