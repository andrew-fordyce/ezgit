package main

import (
	"fmt"
	"strings"
)

func runShow(args []string) int {
	fs, _ := flagsFor("show", "[commit]")
	pos, code, ok := logParseArgs(fs, args, 1)
	if !ok {
		return code
	}

	root := preflight()

	if len(pos) == 0 {
		return usageError("Name a commit to show, eg: ezgit show HEAD")
	}
	revision := strings.TrimSpace(pos[0])

	if !isCommit(root, revision) {
		errBlock(fmt.Sprintf("Error: could not find the commit '%s'. Aborting."))
		return 1
	}
	if !showCommit(root, revision) {
		return 1
	}
	fmt.Println()
	return 0
}
