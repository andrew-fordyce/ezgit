// log.go - `ezgit log` (gitlog): browse commit history or one file's history. Port of Show-GitLog.ps1.

package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

type logSession struct {
	root    string
	remotes []string
	max     int
}

var logCommitheaders = []string{"Hash", "Date", "Author", "Message", "Status"}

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

func runLog(args []string) int {

	fs, _ := flagsFor("log", "")
	var maxCommits int
	fs.IntVar(&maxCommits, "n", 20, "maximum commits to show")
	// if err := fs.Parse(args); err != nil {
	// 	return 1
	// }
	if maxCommits < 1 {
		errBlock("Error: maxCommits must be at least 1. Aborting")
		return 1
	}

	root := preflight()
	remotes, ok := listRemotes(root)
	if !ok {
		errBlock("Error: could not get configured Git remote. Aborting,")
		return 1
	}
	s := logSession{root: root, remotes: remoteNames(remotes), max: maxCommits}
	return s.commitMode()

}

func (s *logSession) commitMode() int {

	args := append([]string{"log"}, commitLogArgs()...)
	args = append(args, fmt.Sprintf("-%d", s.max))
	say("DarkGray", "Retrieving commit history: "+displayCommand(args))

	out, ok := git(s.root, args...)
	if !ok {
		errBlock("Error: git log failed. Aborting")
		return 1
	}
	commits := parseLogLines(nonEmptyLines(out), s.remotes)
	if len(commits) == 0 {
		say("Yellow", "Warning: no commit history found.")
		return 0
	}
	table("Recent commits", logCommitheaders, logCommitRows(commits), true)

	fmt.Println()
	pick, ok := prompt("Input ID of commit to inspect, [blank] = default: 1, or 'q' to quit, and press enter")
	fmt.Println()
	pick = strings.TrimSpace(pick)

	// handle quit
	if !ok || strings.EqualFold(pick, "q") {
		fmt.Println("Quit.")
		return 0
	}
	// blank default pick
	if pick == "" {
		pick = "1"
	}
	// not a number
	if !logIsDigits(pick) {
		errBlock(fmt.Sprintf("Error: invlalid input '%s', input a single commit ID", pick))
		return 1
	}
	// not in range
	id, err := strconv.Atoi(pick)
	if err != nil || id < 1 || id > len(commits) {
		errBlock(fmt.Sprintf("Error: ID '%s' is out of range (1-%d). Aborting.", pick, len(commits)))
		return 1
	}
	chosen := commits[id-1]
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
	rows := make([]logFileRow, len(records))
	for i, rec := range records {
		name, parent := logSplitPath(rec.path)
		st := statByPath[rec.path]
		rows[i] = logFileRow{
			code: rec.code, date: chosen.date, fileName: name, parent: parent,
			path: rec.path, ins: st.ins, del: st.del, binary: st.binary,
		}
	}
	logSortRows(rows)

	title := fmt.Sprintf("Files changed in %s (%s):", hash, chosen.message)
	logFileTable(title, rows, func(r logFileRow) (string, string) { return nameStatus(r.code) })
	return 0
}
