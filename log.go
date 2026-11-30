// log.go - `ezgit log` (gitlog): browse commit history or one file's history. Port of Show-GitLog.ps1.

package main

import (
	"fmt"
	"strconv"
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
	fmt.Println("You picked", chosen.hash)
	return 0
}
