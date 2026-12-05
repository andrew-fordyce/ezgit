package git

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
