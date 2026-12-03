// init.go - `ezgit init`: turn a folder into a new Git repository, with the checks a beginner needs.
//
// `git init` itself is one command, but it is easy to run it in the wrong place: in your home
// folder (so Git starts tracking everything you own) or inside another repository (a repository in
// a repository, which confuses both). ezgit checks for those first, picks a sensible first branch
// name, and tells you what to do next.
package main

import "fmt"

func runInit(args []string) int {
	fs, o := flagsFor("init")
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	root := preflight()
	showTip(*o, "Git init creates a new repository in the current folder. ezgit checks that it's not inside another repository or your home folder.")
	if inside, err := isInsideRepo(root); err != nil {
		errBlock(fmt.Sprintf("Error: %v. Aborting.", err))
		return 1
	} else if inside {
		errBlock("Error: this folder is already inside a Git repository. Aborting.")
		return 1
	}
	if root == homeDir() {
		errBlock("Error: this is your home folder. Git would start tracking everything you own. Aborting.")
		return 1
	}
	if _, ok := git(root, "init", "--initial-branch=main"); !ok {
		errBlock("Error: git init failed. Aborting.")
		return 1
	}
	say("Green", "Git repository created in "+root)
	say("DarkGray", "Next, run: ezgit add")
	return 0
}
