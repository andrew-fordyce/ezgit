// pull.go - `ezgit pull`: bring the new commits from your upstream into your branch.
package main

import "fmt"

func runPullCommand(args []string) int {
	fs, o := flagsFor("pull")
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}

	root := preflight()
	showTip(*o, "Pulling brings the new commits from the remote branch you track (your upstream) into your branch.\n"+
		"It is a fetch followed by a merge (or a rebase). This command shows what is coming in before changing anything.")

	// 1. we need a branch with commits, nothing half-finished, and an upstream to pull from
	head := readHead(root)
	switch {
	case head.detached:
		errBlock("Error: you are not on a branch (detached HEAD), so there is no upstream to pull from.")
		fmt.Println("Go back to a branch with `ezgit switch`, then pull.")
		fmt.Println()
		return 1
	case head.unborn:
		errBlock("Error: this branch has no commits yet. To start from a remote branch, use `ezgit switch` and pick it.")
		return 1
	}
	if !refuseDuringOperation(root, "pulling") {
		return 1
	}
	branch, tracking := currentBranchTracking(root)
	if !tracking.hasUpstream() {
		errBlock(fmt.Sprintf("Error: '%s' isn't tracking a remote branch, so there is nothing to pull from.", branch))
		fmt.Println("If this is a new branch, publish it with `ezgit push`.")
		fmt.Println("To bring in a different branch, use `ezgit merge <branch>` instead.")
		fmt.Println()
		return 1
	}
	if tracking.gone {
		errBlock(fmt.Sprintf("Error: '%s' tracks '%s', which no longer exists on the remote.", branch, tracking.upstream))
		fmt.Println("It was probably merged and deleted: tidy up with `ezgit prune`, or publish this branch again with `ezgit push`.")
		fmt.Println()
		return 1
	}
	upstream := tracking.upstream

	// 2. fetch, then compare
	fmt.Println()
	if !runFetch(root, "Fetching the latest commits", fetchRequest{remote: tracking.remote(), quiet: true}) {
		errBlock("Error: the fetch failed. Check your network connection and access to the remote, then try again.")
		return 1
	}
	ahead, behind, ok := aheadBehind(root, "HEAD", upstream)
	if !ok {
		errBlock(fmt.Sprintf("Error: could not compare '%s' with '%s'. Aborting.", branch, upstream))
		return 1
	}
	if behind == 0 {
		fmt.Println()
		say("Green", fmt.Sprintf("Already up to date: '%s' has no new commits.", upstream))
		if ahead > 0 {
			fmt.Printf("You have %d commit(s) that aren't on '%s' yet. Share them with `ezgit push`.\n", ahead, upstream)
		}
		fmt.Println()
		return 0
	}

	// placeholder
	fmt.Printf("'%s' is %d commit(s) behind '%s' (you are %d ahead).\n", branch, behind, upstream, ahead)
	return 0
}
