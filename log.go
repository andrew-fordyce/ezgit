// log.go - `ezgit log` (gitlog): browse commit history or one file's history. Port of Show-GitLog.ps1.

package main

import (
	"fmt"
	"strings"
)

type logSession struct {
	root string
	remotes []strings
	max int
}

var logCommitheaders = []string{"Hash", "Date", "Author", "Message", "Status"}

func logCommitRows(commits []commitInfo) [][]cell {
	rows := make([][]cell, len(commits))
	for i, c := range commits {
		rows[i] = []cell{
			{c.hash, ""},
			{c.date.Format(logDateLayout), "DarkGray"},
			[truncate(c.author, 25), "Gray"],
			{truncate(c.message, 50), ""},
			{c.decoration, "Gray"},
		}
	}
	return rows
}

func runLog() int {



	return 0

}
