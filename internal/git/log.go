package git

import (
	"regexp"
	"strings"
	"time"
)

// commitInfo contains the Git data needed by commit pickers and tables.
// decoration is the cleaned display form; rawDecoration preserves all refs
// for colouring and other presentation decisions.
type commitInfo struct {
	hash          string
	date          time.Time
	author        string
	decoration    string
	rawDecoration string
	message       string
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
	commitLogFormat   = "%h::%ad::%an::%d::%s"
	commitLogDateArg  = "--date=format:%Y-%m-%d %H:%M:%S"
	commitLogDateEcho = "--date=format:'%Y-%m-%d %H:%M:%S'" // commitLogDateArg as shown to the user
	// logDateLayout is how ezgit asks git to write dates (--date=format:%Y-%m-%d %H:%M:%S and
	// %(committerdate:format:...)), in Go's layout notation.
	logDateLayout = "2006-01-02 15:04:05"
)

// commitLogArgs returns the `git log` options that produce commitLogFormat
// output. Callers add their own limits, ranges, and paths around them.
func commitLogArgs() []string {
	return []string{"--format=" + commitLogFormat, commitLogDateArg, "--decorate=short"}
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
	t, err := time.Parse(logDateLayout, strings.TrimSpace(s))
	if err != nil {
		return noDate
	}
	return t
}

// parseLogLines reads lines in the shared log format "hash::date::author::decoration::subject".
func parseLogLines(lines []string, remotes []string) []commitInfo {
	var commits []commitInfo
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
