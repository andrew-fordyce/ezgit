package main

import "fmt"

type stagedRow struct {
	fileChange
	fullState string // the original two column porcelain code
}

var unstageConflictCodes = map[string]bool{
	"UU": true, "AA": true, "DD": true, "UA": true, "AU": true, "UD": true, "DU": true,
}

func parseStagedRows(raw string) []stagedRow {
	var rows []stagedRow
	for _, record := range parseGitNameStatusZ(raw) {
		code := record.code
		if code[0] == ' ' || code == "??" || unstageConflictCodes[code] {
			continue
		}
		rows = append(rows, stagedRow{
			fileChange: fileChange{
				gitPath: gitPath{path: record.path, orig: record.orig},
				code:    string(code[0]) + " ",
			},
			fullState: code,
		})
	}
	return rows
}

func runUnstage(args []string) int {
	fs, o := flagsFor("unstage")
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	root := preflight()
	showTip(*o, "Unstaging takes a file back out of the index, your edits stay on disc as unstaged changes.")

	say("DarkGray", "Checking working tree status: git status")
	raw, ok := git(root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if !ok {
		errBlock("Error: could not retrieve git status. Aborting")
		return 1
	}

	rows := parseStagedRows(raw)
	if len(rows) == 0 {
		fmt.Println("Nothing is staged, nothing to unstage. Aborting.")
		return 0
	}
	for i, r := range rows {
		fmt.Printf("%d %s %s\n", i+1, r.fullState, r.path)
	}

	return 0
}
