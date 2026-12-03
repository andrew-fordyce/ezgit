// cherrypick.go - `ezgit cherry-pick`: copy commits from another branch onto the one you're on.
package main

import (
	"fmt"
	"strconv"
)

// cherryPickRequest describes one `git cherry-pick`.
type cherryPickRequest struct {
	commits      []string // the commits (or ranges like "a..b") to copy, oldest first
	noCommit     bool     // apply the changes but don't commit, so they can be edited or combined
	mainline     int      // to copy a merge commit, which parent counts as "before" it (1 = first); 0 = not a merge
	recordOrigin bool     // add "(cherry picked from commit ...)" to each new commit message (-x)
}

// problem explains why the request can't run, or returns "" when it is fine.
func (c cherryPickRequest) problem() string {
	switch {
	case len(c.commits) == 0:
		return "choose at least one commit to cherry-pick"
	case c.mainline < 0:
		return "the mainline parent number must be 1 or more"
	}
	return ""
}

// args builds the git command for the request, e.g. ["cherry-pick", "-x", "1a2b3c4"].
// Options come first, then the commits.
func (c cherryPickRequest) args() []string {
	args := []string{"cherry-pick"}
	if c.recordOrigin {
		args = append(args, "-x")
	}
	if c.noCommit {
		args = append(args, "--no-commit")
	}
	if c.mainline > 0 {
		args = append(args, "-m", strconv.Itoa(c.mainline))
	}
	return append(args, c.commits...)
}

func runCherryPick(args []string) int {
	fs, _ := flagsFor("cherry-pick", "[commit...]")
	recordOrigin := fs.Bool("x", false, "end each copy's message with \"(cherry picked from commit ...)\"")
	noCommit := fs.Bool("no-commit", false, "apply the changes but don't commit them")
	mainline := fs.Int("mainline", 0, "to copy a merge commit, which of its parents counts as 'before' (usually 1)")
	// -1: any number of commits can be named, and flags can come before or after them
	pos, code, ok := logParseArgs(fs, args, -1)
	if !ok {
		return code
	}
	root := preflight()

	req := cherryPickRequest{commits: pos, noCommit: *noCommit, mainline: *mainline, recordOrigin: *recordOrigin}
	if p := req.problem(); p != "" {
		return usageError(p)
	}

	cmd := req.args()
	say("DarkGray", "Cherry-picking: "+displayCommand(cmd))
	if !runGit(root, cmd...) {
		// placeholder
		errBlock("Error: git stopped the cherry-pick (conflicts, or something in the way). Check 'git status'.")
		return 1
	}
	say("Green", fmt.Sprintf("Copied %d commit(s).", len(pos)))
	return 0
}
