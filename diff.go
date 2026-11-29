package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// terminal viewer for diffs
//
// with no target branch, it selects the current working tree and defaults to uncommitted changes vs head, a clean
// tree defaults to the auto selected trunk branch. The chosen comparison is announced before discovery, in the
// first draft we just compare to HEAD to get it working
//
// discovery: finds all changed files
// selection: displays a numbered list of all changed files
// review and execution: performs a git diff on the selected file(s)

func runDiff(args []string) int {

	root := preflight()
	// need to actually use the root var to make it compile, doing the preflight is worthwhile even if we dont use the var
	say("DarkGray", root)

	// first draft we just compare HEAD to the trunk, say variable so that it compiles
	target := "HEAD"
	say("DarkGray", target)

	say("DarkGray", "Discovering local changes: git diff --name-status HEAD")
	diffNameStatusZ, ok := git(root, "diff", "--name-status", "-z", "HEAD")
	if !ok {
		errBlock("Error: git diff --name-status -z HEAD could not run")
	}

	// delete this later
	fmt.Printf(diffNameStatusZ)

	// need a data structure for the file delta that git diff splits out
	type fileDelta struct {
		code         string
		path         string
		orig         string
		ins          int
		del          int
		binary       bool
		date         time.Time
		status       string
		statusColour string
		fileName     string
		dir          string
	}

	// step through the diff -z split on the nul value \x00
	diffNameStatusZSplit := strings.Split(diffNameStatusZ, "\x00")
	var files []fileDelta
	for i := 0; i < len(diffNameStatusZSplit); {
		if diffNameStatusZSplit[i] == "" {
			i++
			continue
		}
		code := diffNameStatusZSplit[i]
		i++
		if i >= len(diffNameStatusZSplit) {
			break
		}
		orig := ""
		path := diffNameStatusZSplit[i]
		i++
		if strings.HasPrefix(code, "R") || strings.HasPrefix(code, "C") {
			if i >= len(diffNameStatusZSplit) {
				break
			}
			orig, path = path, diffNameStatusZSplit[i]
			i++
		}
		files = append(files, fileDelta{code: code, path: path, orig: orig})
	}

	// for debugging
	for i := 0; i < len(files); i++ {
		fmt.Printf("File %d:\n", i+1)
		fmt.Printf("  Code: %s\n", files[i].code)
		fmt.Printf("  Path: %s\n", files[i].path)
		fmt.Printf("  Original: %s\n", files[i].orig)
		fmt.Printf("  Insertions: %d\n", files[i].ins)
		fmt.Printf("  Deletions: %d\n", files[i].del)
		fmt.Printf("  Binary: %t\n", files[i].binary)
		fmt.Printf("  Date: %s\n", files[i].date)
		fmt.Printf("  Status: %s\n", files[i].status)
		fmt.Printf("  Status colour: %s\n", files[i].statusColour)
		fmt.Printf("  Filename: %s\n", files[i].fileName)
		fmt.Printf("  Directory: %s\n", files[i].dir)
	}

	// table view
	hasFiles := len(files) > 0
	if hasFiles {
		rows := make([][]cell, len(files))
		for i, f := range files {
			plus := strconv.Itoa(f.ins)
			minus := strconv.Itoa(f.del)
			if f.binary {
				plus = "-"
				minus = "-"
			}
			rows[i] = []cell{{f.status, ""}, {f.date.Format(logDateLayout), ""}, {f.fileName, ""}, {plus, ""}, {minus, ""}, {f.dir, ""}}
		}
		table("test title", []string{"Status", "date", "File Name", "+", "-", "Path"}, rows, true)
	}
	println("Input id of file to diff, or 'q' to quit, and press enter")
	selection, err := stdin.ReadString('\n')
	if err != nil && selection == "" {
		fmt.Println()
	}
	selection = strings.TrimRight(selection, "\r\n")
	if !stdinIsTerminal {
		fmt.Println(selection)
	}
	if selection == "q" {
		println("Quit.")
		println("")
		return 0
	}

	return 0

}
