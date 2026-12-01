// fetch.go - `ezgit fetch`: download new commits, branches and tags without touching your branches.
package main

import (
	"fmt"
	"slices"
	"strings"
)

// fetchRequest describes one `git fetch`. The zero value is a plain `git fetch`, which fetches
// the current branch's upstream remote (or origin).
type fetchRequest struct {
	remote   string   // which remote to fetch; ignored when all is true
	refspecs []string // optional branches to fetch from remote, e.g. "main"
	all      bool     // --all: fetch every remote
	prune    bool     // --prune: delete remote-tracking branches that no longer exist on the remote
	tags     bool     // --tags: fetch every tag, not only those pointing into fetched history
	quiet    bool     // --quiet: hide Git's progress output
}

// args turns the request into git arguments. Options come before the remote name, because
// anything after the remote is treated as a refspec.
func (f fetchRequest) args() []string {
	args := []string{"fetch"}
	if f.all {
		args = append(args, "--all")
	}
	if f.prune {
		args = append(args, "--prune")
	}
	if f.tags {
		args = append(args, "--tags")
	}
	if f.quiet {
		args = append(args, "--quiet")
	}
	// --all and a remote name can't be combined, so --all wins
	if !f.all && f.remote != "" {
		args = append(args, f.remote)
		args = append(args, f.refspecs...)
	}
	return args
}

// runFetch prints what is about to run (prefixed with why), then runs it with git's own output
// visible. It returns whether the fetch succeeded; each caller decides if a failure is fatal.
func runFetch(root, purpose string, f fetchRequest) bool {
	args := f.args()
	say("DarkGray", purpose+": "+displayCommand(args))
	return runGit(root, args...)
}

func runFetchCommand(args []string) int {
	fs, o := flagsFor("fetch", "[remote] [branch...]")
	all := fs.Bool("all", false, "fetch from every remote")
	prune := fs.Bool("prune", false, "also delete remote-tracking branches that were deleted on the remote")
	tags := fs.Bool("tags", false, "fetch every tag from the remote")
	// -1 allows any number of positional arguments (a remote, then branches)
	pos, code, ok := parseFlagsPos(fs, args, -1)
	if !ok {
		return code
	}
	if *all && len(pos) > 0 {
		return usageError("--all fetches every remote, so it can't be combined with a remote name")
	}

	root := preflight()
	showTip(*o, "Fetching downloads new commits, branches and tags from a remote, but never changes your own branches or files.\n"+
		"This command fetches, lists what arrived, and tells you whether your branch is now behind.")

	remotes, ok := listRemotes(root)
	if !ok {
		errBlock("Error: could not list the configured remotes. Aborting.")
		return 1
	}
	if len(remotes) == 0 {
		errBlock("Error: this repository has no remotes, so there is nowhere to fetch from.")
		fmt.Println("To connect it to a repository on a server, run:")
		say("Magenta", "git remote add origin <repository-url>")
		fmt.Println()
		return 1
	}

	req := fetchRequest{all: *all, prune: *prune, tags: *tags}
	if len(pos) > 0 {
		req.remote, req.refspecs = pos[0], pos[1:]
		if !slices.Contains(remoteNames(remotes), req.remote) {
			errBlock(fmt.Sprintf("Error: there is no remote called '%s'. Configured remotes: %s.",
				req.remote, strings.Join(remoteNames(remotes), ", ")))
			return 1
		}
	} else if !req.all {
		// fall back to the default for now
		req.remote = chooseFetchRemote(remotes, "")
		req.all = req.remote == ""
	}

	target := "every remote"
	if !req.all {
		target = req.remote
	}
	fmt.Println()
	if !runFetch(root, "Fetching from "+target, req) {
		errBlock("Error: the fetch failed. Check your network connection and access to the remote, then try again.")
		return 1
	}
	fmt.Println()
	return 0
}

// chooseFetchRemote picks the remote for a fetch with no remote named: the remote your branch
// tracks, otherwise the default remote (origin, or the only remote). It returns "" when neither
// exists, meaning the caller should fetch every remote.
func chooseFetchRemote(remotes []remoteInfo, upstreamRemote string) string {
	names := remoteNames(remotes)
	if upstreamRemote != "" && slices.Contains(names, upstreamRemote) {
		return upstreamRemote
	}
	// pickDefaultRemote guesses "origin" even when it doesn't exist, so double-check it
	if guess := pickDefaultRemote(remotes); slices.Contains(names, guess) {
		return guess
	}
	return ""
}
