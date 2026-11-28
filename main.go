// ezgit - easy git. Friendly, interactive wrappers around everyday git commands.
//
//	ezgit init   [folder] [-b branch]
//	ezgit clone  [url] [folder] [-b branch]
//	ezgit status
//	ezgit add [-p]
//	ezgit unstage [-p]
//	ezgit rm [path...] [--cached] [--force]
//	ezgit mv [from] [to]
//	ezgit diff [branch-target] [text-filter]
//	ezgit diff --staged [text-filter]
//	ezgit diff from..to [text-filter] | --commits [text-filter]
//	ezgit log [revision-target] [text-filter] [--on branch] [-G text]
//	ezgit show [commit] [-- path...]
//	ezgit branch [name]
//	ezgit branch -d [name] | -D [name]
//	ezgit rename [new-name]
//	ezgit prune
//	ezgit stash
//	ezgit clean
//	ezgit undo
//	ezgit commit [-a] [-m message] [--amend | --fixup] [--fetch] [--branch-target X] [-n N]
//	ezgit merge  [--fetch] [--branch-target X]
//	ezgit merge  [branch | --pick] [--squash | --no-ff | --ff-only] [--no-commit] [--fetch]
//	ezgit merge  --continue | --abort
//	ezgit fetch  [remote] [branch...] [--all] [--prune] [--tags]
//	ezgit push   [remote] [--force] [--tags]
//	ezgit pull   [--rebase | --merge | --ff-only]
//	ezgit rebase [branch] | -i [base] [-n N]
//	ezgit rebase --continue | --skip | --abort
//	ezgit cherry-pick [commit... | --from branch] [-x] [--no-commit] [--mainline N]
//	ezgit cherry-pick --continue | --skip | --abort
//	ezgit blame  [file] [-L start,end] [--rev X] [-w] [--moves]
//	ezgit reflog [branch] [-n N]
//	ezgit remote [add [name] [url]]
//	ezgit tag    [name [commit]] [-m message]
//	ezgit config [--local] [setting [value]]
//
// Every command also accepts --no-tip and --help.
package main

import (
	"fmt"
	"io"
	"os"
)

type command struct {
	name    string
	summary string
	run     func(args []string) int // gets the arguments after the command name; returns the exit code
}

// To add a command: write a `func runSomething(args []string) int` in its own file and list it here.
var commands = []command{
	{"init", "turn a folder into a new repository (checks you're not in your home folder or another repository)", runInitCommand},
	{"clone", "download a copy of a repository (e.g. from GitHub) into a new folder", runCloneCommand},
	{"status", "show your branch, how it compares to the remote, and which files changed", runStatus},
	{"switch", "interactively switch to a local or remote branch", runSwitch},
	{"branch", "create and switch to a new branch (-d deletes one)", runBranch},
	{"rename", "rename a local branch", runRename},
	{"prune", "delete selected local branches already merged into trunk", runPrune},
	{"add", "choose which changed files to stage, by ID (-p: then pick hunks, parts of files)", runAdd},
	{"unstage", "choose which staged files to remove from the index (-p: then pick hunks)", runUnstage},
	{"rm", "delete tracked files and stage that (--cached: stop tracking but keep them, offers .gitignore)", runRm},
	{"mv", "rename or move a tracked file or folder, and stage that", runMv},
	{"diff", "choose changed files and show their patches (--staged: only staged changes; a..b or --commits: any two commits)", runDiff},
	{"log", "browse commits or a file's history (--on shows another branch, -G finds commits that added/removed text)", runLog},
	{"show", "show one commit in full: message, files and changes", runShowCommand},
	{"stash", "create and manage Git stashes", runStash},
	{"clean", "preview and remove untracked files", runClean},
	{"undo", "restore files, roll back a file, or undo a commit", runUndo},
	{"commit", "commit the staged changes (-a picks files to stage first, -m gives the message; also --amend and --fixup)", runCommit},
	{"merge", "check for drift, or preview and merge a branch (also --continue and --abort)", runMerge},
	{"fetch", "download new commits from a remote and show what changed", runFetchCommand},
	{"push", "preview and upload your branch's commits (publishes new branches)", runPushCommand},
	{"pull", "fetch, preview and bring in your upstream's new commits (also --rebase)", runPullCommand},
	{"rebase", "replay your branch onto another, or tidy your commits with -i (also --continue, --skip, --abort)", runRebaseCommand},
	{"cherry-pick", "copy chosen commits from another branch onto yours (also --continue, --skip, --abort)", runCherryPickCommand},
	{"blame", "show who last changed each line of a file, and see those commits", runBlame},
	{"reflog", "find lost commits and go back to anywhere you've been", runReflogCommand},
	{"remote", "list the remotes (servers) this repository talks to, or add one", runRemoteCommand},
	{"tag", "list tags, or tag a commit (e.g. v1.0) to mark a release", runTagCommand},
	{"config", "see and change common settings: your name and email, pull/push behaviour, and more", runConfigCommand},
}

// usage writes the list of top-level commands and shared environment settings.
func usage(w io.Writer) {
	// Keep top-level help short; command-specific flags are shown by each command.
	fmt.Fprintln(w, "usage: ezgit <command> [options]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "commands:")
	for _, c := range commands {
		fmt.Fprintf(w, "  %-11s %s\n", c.name, c.summary)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "run `ezgit <command> --help` for a command's options")
	fmt.Fprintln(w, "environment: NO_COLOR turns colours off; NONSENSE_NO_TIPS hides the explanatory tips")
}

// main selects a command, configures output, and returns its exit code.
func main() {
	// os.Args includes the executable name, so commands begin at index one.
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		usage(os.Stdout)
		return
	}

	for _, c := range commands {
		if c.name == args[0] {
			// Colour support is decided only after a valid command is found.
			useColor = os.Getenv("NO_COLOR") == "" && enableColor()
			os.Exit(c.run(args[1:]))
		}
	}
	fmt.Fprintf(os.Stderr, "ezgit: unknown command %q\n\n", args[0])
	usage(os.Stderr)
	os.Exit(2)
}
