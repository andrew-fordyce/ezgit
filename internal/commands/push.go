// push.go - `ezgit push`: uploads the commits on your current branch to a remote, so they are
// backed up and your team can see them.
//
//	ezgit push               choose a remote and push the current branch
//	ezgit push upstream      push to a different remote
//	ezgit push --force       replace the remote branch with yours (uses the safer --force-with-lease)
//	ezgit push --tags        also push your tags
//
// Before pushing it fetches, previews the commits that will go up, and refuses (unless --force)
// when the remote has commits you don't have yet, pointing you at `ezgit pull` instead.
package commands

import (
	gitpkg "ezgit/internal/git"
	"ezgit/internal/ui"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// pushPreviewLimit is how many outgoing commits the preview lists.
const pushPreviewLimit = 20

// ---------- building and running a push ----------

// pushRequest describes one `git push`. Like fetchRequest, it is built by every caller in the same
// way so the command shown to the person always matches what runs.
type pushRequest struct {
	remote         string   // which remote to push to, e.g. "origin"
	refspecs       []string // what to push, e.g. "HEAD" (the current branch, under the same name)
	setUpstream    bool     // -u: remember remote/branch as the branch's upstream for later push/pull
	forceWithLease bool     // --force-with-lease: overwrite the remote branch, but only if nobody else pushed since we last fetched
	tags           bool     // --tags: also push every tag
	quiet          bool     // --quiet: hide Git's progress output
}

// args turns the request into git arguments. Options come before the remote, as with fetch.
func (p pushRequest) args() []string {
	args := []string{"push"}
	if p.setUpstream {
		args = append(args, "-u")
	}
	if p.forceWithLease {
		args = append(args, "--force-with-lease")
	}
	if p.tags {
		args = append(args, "--tags")
	}
	if p.quiet {
		args = append(args, "--quiet")
	}
	if p.remote != "" {
		args = append(args, p.remote)
		args = append(args, p.refspecs...)
	}
	return args
}

// runPush prints what is about to run (prefixed with why), then runs it with Git's own messages
// visible. It returns whether the push succeeded.
func runPush(root, purpose string, p pushRequest) bool {
	args := p.args()
	ui.Say("DarkGray", purpose+": "+ui.DisplayCommand(args))
	return gitpkg.Run(root, args...)
}

// ---------- helpers ----------

// remoteBranchExists reports whether the remote-tracking branch remote/branch exists locally, i.e.
// whether the branch was on the remote when we last fetched.
func remoteBranchExists(root, remote, branch string) bool {
	return refExists(root, "refs/remotes/"+remote+"/"+branch)
}

// warnUncommitted reminds the person that a push or pull only deals with commits: files they have
// changed but not committed stay on their computer.
func warnUncommitted(root string) {
	if dirty, ok := readStatus(root); ok && len(dirty) > 0 {
		fmt.Println()
		ui.Say("Yellow", fmt.Sprintf("Note: you have %d file(s) with uncommitted changes. Only commits are pushed, so these stay on your computer.", len(dirty)))
		fmt.Println("If they should go too, commit them first (ezgit commit) and run this again.")
	}
}

// ---------- the command ----------

// runPushCommand pushes the current branch, explaining each step. Returns the exit code.
func runPushCommand(args []string) int {
	fs, o := flagsFor("push", "[remote]")
	force := fs.Bool("force", false, "replace the remote branch with yours, discarding commits on it that you don't have (uses --force-with-lease)")
	tags := fs.Bool("tags", false, "also push your tags")
	pos, code, ok := logParseArgs(fs, args, 1)
	if !ok {
		return code
	}

	root := preflight()
	showTip(*o, "Pushing uploads the commits on your branch to a remote, so they are backed up and others can see them.\n"+
		"Only commits are pushed: changes you haven't committed stay on your computer.")

	// 1. we need a branch with at least one commit
	head := readHead(root)
	switch {
	case head.detached:
		ui.ErrBlock("Error: you are not on a branch (detached HEAD), so there is no branch to push.")
		fmt.Println("Create a branch for this work with `ezgit branch`, or go back to one with `ezgit switch`.")
		fmt.Println()
		return 1
	case head.unborn:
		ui.ErrBlock("Error: this branch has no commits yet, so there is nothing to push. Make a first commit with `ezgit commit`.")
		return 1
	}
	branch := head.branch

	// 2. which remote? the one named, else the one the branch tracks, else the default remote
	remotes, ok := listRemotes(root)
	if !ok {
		ui.ErrBlock("Error: could not list the configured remotes. Aborting.")
		return 1
	}
	if len(remotes) == 0 {
		ui.ErrBlock("Error: this repository has no remotes, so there is nowhere to push to.")
		fmt.Println("To connect it to a repository on a server, run:")
		ui.Say("Magenta", "git remote add origin <repository-url>")
		fmt.Println()
		return 1
	}
	_, tracking := currentBranchTracking(root)
	remote := ""
	if len(pos) > 0 {
		remote = pos[0]
		if !slices.Contains(remoteNames(remotes), remote) {
			ui.ErrBlock(fmt.Sprintf("Error: there is no remote called '%s'. Configured remotes: %s.",
				remote, strings.Join(remoteNames(remotes), ", ")))
			return 1
		}
	} else if len(args) == 0 {
		suggested := tracking.remote()
		if suggested == "" {
			suggested = chooseFetchRemote(remotes, "")
		}
		var quit bool
		remote, _, quit, ok = chooseRemoteInteractively(remotes, suggested, "push to", false)
		if !ok {
			if quit {
				fmt.Println("Quit.")
				return 0
			}
			return 1
		}
		option, got := ui.Prompt("Input 'n' for a normal push, 't' to push tags too, 'f' to force with lease, 'b' for force with lease plus tags, or 'q' to quit, and press enter")
		if !got || strings.EqualFold(strings.TrimSpace(option), "q") {
			fmt.Println("Quit.")
			return 0
		}
		switch strings.ToLower(strings.TrimSpace(option)) {
		case "n", "":
		case "t":
			*tags = true
		case "f":
			*force = true
		case "b":
			*force, *tags = true, true
		default:
			ui.ErrBlock(fmt.Sprintf("Error: Invalid push option '%s'. Aborting.", option))
			return 1
		}
	} else if remote = chooseFetchRemote(remotes, tracking.remote()); remote == "" {
		ui.ErrBlock(fmt.Sprintf("Error: there are several remotes and none is called origin, so name the one to push to, e.g. `ezgit push %s`.", remotes[0].name))
		return 1
	}
	target := remote + "/" + branch

	// 3. fetch first, so the comparison below uses what is on the remote right now
	fmt.Println()
	if !runFetch(root, "Checking "+remote+" for new commits", fetchRequest{remote: remote, quiet: true}) {
		ui.Say("Yellow", "Warning: the fetch failed, so the comparison below may be out of date. Git will still refuse an unsafe push.")
	}
	_, tracking = currentBranchTracking(root)

	// The upstream is only set when the branch doesn't already track something that still
	// exists, so pushing somewhere else once doesn't silently change where it normally goes.
	req := pushRequest{
		remote:         remote,
		refspecs:       []string{"HEAD"},
		setUpstream:    !tracking.hasUpstream() || tracking.gone,
		forceWithLease: *force,
		tags:           *tags,
	}
	if tracking.hasUpstream() && !tracking.gone && tracking.upstream != target {
		fmt.Println()
		ui.Say("Yellow", fmt.Sprintf("Note: '%s' tracks '%s', but this pushes to '%s' (Git pushes to a branch with the same name). Its upstream won't change.",
			branch, tracking.upstream, target))
	}

	// 4. work out what will be sent, and stop early if it can't or needn't be pushed
	fmt.Println()
	if !remoteBranchExists(root, remote, branch) {
		// A brand-new branch: everything not already on the remote goes up.
		newCommits := "HEAD --not --remotes=" + remote
		out, _ := gitpkg.Output(root, "rev-list", "--count", "HEAD", "--not", "--remotes="+remote)
		count, _ := strconv.Atoi(strings.TrimSpace(out)) // 0 if git failed: the preview is only a courtesy
		if count > 0 {
			shown := min(count, pushPreviewLimit)
			if _, ok := recentCommits(root, shown, fmt.Sprintf("Commits not on %s yet (%d):", remote, count), newCommits, nil); !ok {
				return 1
			}
		}
		ui.Say("Gray", fmt.Sprintf("'%s' isn't on %s yet. Pushing will create '%s' there and set it as this branch's upstream, so later pushes and pulls know where to go.",
			branch, remote, target))
		req.forceWithLease = false // nothing on the remote to overwrite
	} else {
		ahead, behind, ok := aheadBehind(root, "HEAD", target)
		if !ok {
			ui.ErrBlock(fmt.Sprintf("Error: could not compare '%s' with '%s'. Aborting.", branch, target))
			return 1
		}
		if behind > 0 && !*force {
			ui.Say("Yellow", fmt.Sprintf("Push blocked: '%s' has %d commit(s) that you don't have yet.", target, behind))
			fmt.Println("Git would reject the push, because it would throw those commits away. Bring them in first by running:")
			ui.Say("Magenta", "ezgit pull")
			fmt.Println("Then push again. (If you really mean to replace them, use --force.)")
			fmt.Println()
			return 1
		}
		if ahead == 0 && behind == 0 {
			if !req.setUpstream && !req.tags {
				ui.Say("Green", fmt.Sprintf("Nothing to push: '%s' is up to date with '%s'.", branch, target))
				fmt.Println()
				return 0
			}
			if req.setUpstream {
				ui.Say("Gray", fmt.Sprintf("Your commits are already on '%s'. Pushing will set it as this branch's upstream, so later pushes and pulls know where to go.", target))
			}
		} else if ahead > 0 {
			shown := min(ahead, pushPreviewLimit)
			title := fmt.Sprintf("Commits to push to %s (%d):", target, ahead)
			if ahead > shown {
				title = fmt.Sprintf("The newest %d of %d commits to push to %s:", shown, ahead, target)
			}
			if _, ok := recentCommits(root, shown, title, target+"..HEAD", nil); !ok {
				return 1
			}
		}
		if behind > 0 {
			// --force with commits on the remote that we don't have: show exactly what will be lost
			fmt.Println()
			if _, ok := recentCommits(root, min(behind, pushPreviewLimit),
				fmt.Sprintf("Commits on %s that the force push will DISCARD (%d):", target, behind), "HEAD.."+target, nil); !ok {
				return 1
			}
			ui.Say("Red", fmt.Sprintf("Warning: force pushing replaces '%s' with your branch. The %d commit(s) above will be removed from it, for everyone.", target, behind))
			ui.Say("Gray", "--force-with-lease is used, so Git still refuses if someone pushes again before you do.")
		} else if *force {
			ui.Say("DarkGray", "--force isn't needed here: nothing on the remote would be lost, so this is a normal push.")
			req.forceWithLease = false
		}
	}
	warnUncommitted(root)

	// 5. confirm, then push
	fmt.Println()
	question := fmt.Sprintf("Push '%s' to %s?", branch, remote)
	if req.forceWithLease {
		question = fmt.Sprintf("Force push '%s' to %s, discarding the commits listed above?", branch, remote)
	}
	if !confirmYes(question) {
		fmt.Println("Quit. Nothing was pushed.")
		fmt.Println()
		return 0
	}
	if !runPush(root, "Pushing "+branch+" to "+remote, req) {
		fmt.Println()
		ui.Say("Red", "Error: the push failed (Git's message above says why).")
		fmt.Println("If the remote has new commits you don't have, bring them in with `ezgit pull`, then push again.")
		fmt.Println("Otherwise check your network connection and that you have permission to push to this repository.")
		fmt.Println()
		return 1
	}

	fmt.Println()
	ui.Say("Green", fmt.Sprintf("Pushed '%s' to '%s'.", branch, target))
	if req.setUpstream {
		fmt.Printf("'%s' now tracks '%s', so `ezgit push` and `ezgit pull` will use it from now on.\n", branch, target)
	}
	fmt.Println()
	return 0
}
