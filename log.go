// log.go - `ezgit log` (gitlog): browse commit history or one file's history. Port of Show-GitLog.ps1.

package main

import (
	"fmt"
	"strings"
)

type logSession struct {
	root    string
	remotes []string
	max     int
}

var logCommitheaders = []string{"Hash", "Date", "Author", "Message", "Status"}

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

func runLog() int {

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
	say("DarkGray", "Retrieving commit history: git "+strings.Join(args, " "))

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

	chosen, ok := chooseCommit(commits)
	if !ok {
		return 0
	}
	fmt.Println("Your choice: ", chosen.hash)
	return 0
}
