// pull.go - `ezgit pull`: brings the new commits from your branch's upstream into your branch.
//
//	ezgit pull               choose fast-forward, merge, or rebase, then pull
//	ezgit pull --rebase      replay your commits on top of the upstream instead of merging
//	ezgit pull --merge       merge even if `git config pull.rebase` says to rebase
//	ezgit pull --ff-only     only update if your branch has no commits of its own
//
// `git pull` is really `git fetch` followed by `git merge` (or `git rebase`). This command runs
// those steps one at a time so it can show what is coming in before anything changes.
package commands

import (
	"ezgit/internal/git"
	"ezgit/internal/ui"
	"fmt"
	"strings"
)

// pullRebaseConfigured reads `git config pull.rebase`: true (or merges/interactive) means a plain
// `git pull` rebases, so ezgit does the same unless told otherwise.
func pullRebaseConfigured(root string) bool {
	out, _ := git.Git(root, "config", "--get", "pull.rebase")
	switch strings.ToLower(strings.TrimSpace(out)) {
	case "true", "merges", "m", "interactive", "i":
		return true
	}
	return false
}

// pullFFOnlyConfigured reads `git config pull.ff`: "only" means never create a merge commit.
func pullFFOnlyConfigured(root string) bool {
	out, _ := git.Git(root, "config", "--get", "pull.ff")
	return strings.EqualFold(strings.TrimSpace(out), "only")
}

// runPullCommand fetches the current branch's upstream and brings its new commits in, explaining
// each step. Returns the exit code.
func RunPullCommand(args []string) int {
	fs, o := flagsFor("pull")
	rebase := fs.Bool("rebase", false, "replay your commits on top of the upstream instead of creating a merge commit")
	merge := fs.Bool("merge", false, "create a merge commit when both sides have new commits (the default, unless git config pull.rebase is set)")
	ffOnly := fs.Bool("ff-only", false, "only update if your branch has no commits of its own (never merge or rebase)")
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	if *rebase && *merge {
		return usageError(*o, "--rebase and --merge can't be used together: pick one way to combine the commits")
	}
	if *ffOnly && (*rebase || *merge) {
		return usageError(*o, "--ff-only can't be combined with --rebase or --merge: it never combines diverged commits")
	}

	root := preflight()
	showTip(*o, "Pulling brings the new commits from the remote branch you track (your upstream) into your branch.\n"+
		"It is a fetch followed by a merge (or a rebase). This command shows what is coming in before changing anything.")

	// 1. we need a branch with commits, nothing half-finished, and an upstream to pull from
	head := git.ReadHead(root)
	switch {
	case head.Detached:
		ui.ErrBlock("Error: you are not on a branch (detached HEAD), so there is no upstream to pull from.")
		fmt.Println("Go back to a branch with `ezgit switch`, then pull.")
		fmt.Println()
		return 1
	case head.Unborn:
		ui.ErrBlock("Error: this branch has no commits yet. To start from a remote branch, use `ezgit switch` and pick it.")
		return 1
	}
	if !refuseDuringOperation(root, "pulling") {
		return 1
	}
	branch, tracking := currentBranchTracking(root)
	if !tracking.HasUpstream() {
		ui.ErrBlock(fmt.Sprintf("Error: '%s' isn't tracking a remote branch, so there is nothing to pull from.", branch))
		fmt.Println("If this is a new branch, publish it with `ezgit push`.")
		fmt.Println("To bring in a different branch, use `ezgit merge <branch>` instead.")
		fmt.Println()
		return 1
	}
	if tracking.Gone {
		ui.ErrBlock(fmt.Sprintf("Error: '%s' tracks '%s', which no longer exists on the remote.", branch, tracking.Upstream))
		fmt.Println("It was probably merged and deleted: tidy up with `ezgit prune`, or publish this branch again with `ezgit push`.")
		fmt.Println()
		return 1
	}
	upstream := tracking.Upstream

	if len(args) == 0 {
		configured := "fast-forward, then merge"
		if pullFFOnlyConfigured(root) {
			configured = "fast-forward only"
		} else if pullRebaseConfigured(root) {
			configured = "rebase"
		}
		choice, got := ui.Prompt(fmt.Sprintf("Input 'f' for fast-forward only, 'm' to merge, 'r' to rebase, [blank] = %s, or 'q' to quit, and press enter", configured))
		if !got || strings.EqualFold(strings.TrimSpace(choice), "q") {
			fmt.Println("Quit.")
			return 0
		}
		switch strings.ToLower(strings.TrimSpace(choice)) {
		case "":
		case "f":
			*ffOnly = true
		case "m":
			*merge = true
		case "r":
			*rebase = true
		default:
			ui.ErrBlock(fmt.Sprintf("Error: Invalid pull option '%s'. Aborting.", choice))
			return 1
		}
	}

	// 2. fetch, then compare
	fmt.Println()
	if !runFetch(root, "Fetching the latest commits", fetchRequest{remote: tracking.Remote(), quiet: true}) {
		ui.ErrBlock("Error: the fetch failed. Check your network connection and access to the remote, then try again.")
		return 1
	}
	ahead, behind, ok := git.AheadBehind(root, "HEAD", upstream)
	if !ok {
		ui.ErrBlock(fmt.Sprintf("Error: could not compare '%s' with '%s'. Aborting.", branch, upstream))
		return 1
	}
	if behind == 0 {
		fmt.Println()
		ui.Say("Green", fmt.Sprintf("Already up to date: '%s' has no new commits.", upstream))
		if ahead > 0 {
			fmt.Printf("You have %d commit(s) that aren't on '%s' yet. Share them with `ezgit push`.\n", ahead, upstream)
		}
		fmt.Println()
		return 0
	}

	// 3. decide how to combine: fast-forward if we can, else merge or rebase
	useRebase := *rebase || (!*merge && !*ffOnly && pullRebaseConfigured(root))
	onlyFF := *ffOnly || (!*rebase && !*merge && pullFFOnlyConfigured(root))
	if ahead > 0 && onlyFF {
		ui.ErrBlock(fmt.Sprintf("Error: can't fast-forward: '%s' has %d commit(s) of its own and '%s' has %d new commit(s).", branch, ahead, upstream, behind))
		fmt.Println("Run `ezgit pull --merge` to join them with a merge commit, or `ezgit pull --rebase` to replay yours on top.")
		fmt.Println()
		return 1
	}

	// 4. preview, then make sure uncommitted changes won't get in the way
	if !previewMerge(root, upstream, behind) {
		return 1
	}
	dirty, clash, problem := git.MergeOverlap(root, upstream)
	if problem != "" {
		ui.ErrBlock("Error: " + problem + " Aborting.")
		return 1
	}
	if len(clash) > 0 {
		fmt.Println()
		ui.Say("Yellow", fmt.Sprintf("Pull blocked: you have uncommitted changes in %d file(s) that '%s' also changes (flagged above).", len(clash), upstream))
		fmt.Println("Commit them (ezgit commit) or put them aside (ezgit stash), then run this again.")
		fmt.Println()
		return 1
	}
	rebasing := useRebase && ahead > 0
	if rebasing {
		// git rebase refuses to start with changes to tracked files (new, untracked files are fine)
		for _, e := range dirty {
			if e.Code != "??" {
				fmt.Println()
				ui.Say("Yellow", "Rebase blocked: you have uncommitted changes, and a rebase needs a clean working tree.")
				fmt.Println("Commit them (ezgit commit) or put them aside (ezgit stash), then run this again.")
				fmt.Println()
				return 1
			}
		}
	}

	fmt.Println()
	switch {
	case ahead == 0:
		ui.Say("Gray", fmt.Sprintf("Fast-forward: '%s' has no commits of its own, so it will simply move up to match '%s'.", branch, upstream))
	case rebasing:
		ui.Say("Gray", fmt.Sprintf("Rebase: your %d commit(s) will be replayed, one by one, on top of '%s'. This gives a straight-line history, but rewrites your commits (new hashes).", ahead, upstream))
	default:
		ui.Say("Gray", fmt.Sprintf("Merge commit: '%s' has %d commit(s) of its own and '%s' has %d new commit(s), so Git will create a merge commit that joins them.", branch, ahead, upstream, behind))
	}
	fmt.Println()
	if !confirmYes(fmt.Sprintf("Pull %d commit(s) from '%s' into '%s'?", behind, upstream, branch)) {
		fmt.Println("Quit. Your branch was not changed (the fetch did update your view of the remote).")
		fmt.Println()
		return 0
	}

	// 5. combine
	if rebasing {
		args := rebaseRequest{upstream: upstream}.args()
		ui.Say("DarkGray", "Replaying your commits on top of the upstream: "+ui.DisplayCommand(args))
		if !git.RunGit(root, args...) {
			return explainRebaseStop(root)
		}
		fmt.Println()
		ui.Say("Green", fmt.Sprintf("Rebased '%s' onto '%s'.", branch, upstream))
	} else {
		// ahead == 0 means HEAD is an ancestor of upstream, so a fast-forward is always possible
		req := mergeRequest{branch: upstream, ffOnly: ahead == 0}
		if runMergeRequest(root, req) != mergeDone {
			return 1
		}
	}

	// 6. where does that leave us? (after a merge or rebase you have commits to push)
	reportTrackingAfterFetch(root)
	fmt.Println()
	return 0
}
