// show.go - `ezgit show`: look at one commit in full: who made it and when, its message, the files
// it changed and the changes themselves.
//
//	ezgit show                 choose one of your recent commits
//	ezgit show 1a2b3c4         show that commit (a branch, tag or HEAD~2 works too)
//	ezgit show v1.0 -- app.go  only show the changes to app.go
//
// The display itself is showCommit in log.go, which `ezgit log` uses too.
package main

import (
	"fmt"
	"path/filepath"
	"strings"
)

// showListLimit is how many recent commits are listed to choose from.
const showListLimit = 20

// repoRelativePaths turns paths typed relative to the current folder into paths relative to the
// repository root, which is where ezgit runs git. Paths outside the repository are left as typed.
func repoRelativePaths(root string, paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = p
		abs, err := filepath.Abs(p)
		if err != nil {
			continue
		}
		if rel, err := filepath.Rel(root, abs); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			out[i] = filepath.ToSlash(rel)
		}
	}
	return out
}

// runShowCommand is `ezgit show [commit] [-- path...]`. Returns the exit code.
func runShowCommand(args []string) int {
	fs, o := flagsFor("show", "[commit] [-- path...]")
	limit := fs.Int("n", showListLimit, "how many recent commits to list when no commit is named")
	// everything after "--" is a path; split it off first so it isn't mistaken for the commit
	var paths []string
	for i, a := range args {
		if a == "--" {
			args, paths = args[:i], args[i+1:]
			break
		}
	}
	pos, code, ok := logParseArgs(fs, args, 1)
	if !ok {
		return code
	}
	if *limit < 1 {
		return usageError("-n must be at least 1")
	}

	root := preflight()
	showTip(*o, "A commit is a saved snapshot of your project. This shows one commit in full: who made it and when,\n"+
		"its whole message, the files it changed, and the changes themselves (+ lines added, - lines removed).")

	revision := ""
	if len(pos) == 1 {
		revision = strings.TrimSpace(pos[0])
	} else {
		if readHead(root).unborn {
			fmt.Println()
			fmt.Println("There are no commits yet, so there is nothing to show.")
			fmt.Println()
			return 0
		}
		commits, ok := recentCommits(root, *limit, "Recent commits:", "", nil)
		if !ok {
			return 1
		}
		picked, ok := chooseCommit(commits)
		if !ok {
			fmt.Println("Quit.")
			fmt.Println()
			return 0
		}
		revision = picked.hash
	}

	// ^{commit} accepts anything that leads to a commit (a hash, branch, tag) and nothing else
	if !isCommit(root, revision) {
		errBlock(fmt.Sprintf("Error: could not find a commit called '%s'. Check the hash, branch or tag name (ezgit log lists commits). Aborting.", revision))
		return 1
	}
	if !showCommit(root, revision, repoRelativePaths(root, paths)...) {
		return 1
	}
	fmt.Println()
	return 0
}
