// ezgit - easy git. Friendly, interactive wrappers around everyday git commands.
//
//	ezgit status
//	ezgit add
//	ezgit commit [--amend | --fixup] [--fetch] [--branch-target X] [-n N]
//	ezgit merge  [--fetch] [--branch-target X]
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
	{"status", "show your branch, how it compares to the remote, and which files changed", runStatus},
	{"switch", "interactively switch to a local or remote branch", runSwitch},
	{"add", "choose which changed files to stage, by ID", runAdd},
	{"commit", "commit the staged changes (also --amend and --fixup)", runCommit},
	{"merge", "check whether you're behind the remote and merge the updates", runMerge},
	{"fetch", "download updates from a remote without changing local branches or files", runFetchCommand},
	{"pull", "fetch and bring your upstream branch's updates into the current branch", runPullCommand},
	{"push", "upload your branch's commits to a remote", runPushCommand},
	{"branch", "interactively create a new branch from an existing one", runBranch},
	{"rename", "rename a local branch", runRename},
	{"prune", "remove selected local branches already merged into trunk", runPrune},
	{"diff", "choose changed files and show their patches (--staged: only staged changes; a..b or --commits: any two commits)", runDiff},
	{"log", "browse git logs", runLog},
	{"unstage", "unstage staged files", runUnstage},
	{"show", "look at one commit in full", runShow},
	{"stash", "lmanage stashes, make, pop, delete", runStash},
	{"blame", "view git blame", runBlame},
	{"clean", "clean up files", runClean},
	{"mv", "rename or move a file or folder", runMv},
	{"rm", "delete tracked files (or just stop tracking them)", runRm},
	{"undo", "take back changes safely", runUndo},
	{"init", "create a new repository in a folder", runInit},
	{"clone", "clone a repository from a URL", runClone},
	{"remote", "manage remotes", runRemote},
	{"tag", "create or list tags", runTag},
	{"rebase", "interactively rebase your branch onto another", runRebase},
	{"cherry-pick", "copy commits from another branch", runCherryPick},
	{"reflog", "look at where HEAD (or a branch) has been and recover or return to one of those places", runReflog},
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: ezgit <command> [options]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "commands:")
	for _, c := range commands {
		fmt.Fprintf(w, "  %-8s %s\n", c.name, c.summary)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "run `ezgit <command> --help` for a command's options")
	fmt.Fprintln(w, "environment: NO_COLOR turns colours off; NONSENSE_NO_TIPS hides the explanatory tips")
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		usage(os.Stdout)
		return
	}

	for _, c := range commands {
		if c.name == args[0] {
			useColor = os.Getenv("NO_COLOR") == "" && enableColor()
			os.Exit(c.run(args[1:]))
		}
	}
	fmt.Fprintf(os.Stderr, "ezgit: unknown command %q\n\n", args[0])
	usage(os.Stderr)
	os.Exit(2)
}
