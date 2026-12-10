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
	"ezgit/internal/commands"
	"ezgit/internal/ui"
	"fmt"
	"io"
	"os"
	"runtime/debug"
)

// version is ezgit's own version, set when building a release:
//
//	go build -ldflags "-X main.version=v1.0.0"
//
// Without it, the version Go stamps into the build is used: the module version for
// `go install ...@v1.0.0`, or one worked out from git for a local build on Go 1.24+. Otherwise "dev".
var version = "dev"

// ezgitVersion is the version ezgit --version reports.
func ezgitVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return version
}

func runVersion(_ []string) int {
	fmt.Printf("ezgit %s\n", ezgitVersion())
	return 0
}

type command struct {
	name    string
	summary string
	run     func(args []string) int // gets the arguments after the command name; returns the exit code
}

// To add a command: write a `func runSomething(args []string) int` in its own file and list it here.
var ezgitCommands = []command{
	{"status", "show your branch, how it compares to the remote, and which files changed", commands.RunStatus},
	{"switch", "interactively switch to a local or remote branch", commands.RunSwitch},
	{"add", "choose which changed files to stage, by ID", commands.RunAdd},
	{"commit", "commit the staged changes (also --amend and --fixup)", commands.RunCommit},
	{"merge", "check whether you're behind the remote and merge the updates", commands.RunMerge},
	{"fetch", "download updates from a remote without changing local branches or files", commands.RunFetchCommand},
	{"pull", "fetch and bring your upstream branch's updates into the current branch", commands.RunPullCommand},
	{"push", "upload your branch's commits to a remote", commands.RunPushCommand},
	{"branch", "interactively create a new branch from an existing one", commands.RunBranch},
	{"rename", "rename a local branch", commands.RunRename},
	{"prune", "remove selected local branches already merged into trunk", commands.RunPrune},
	{"diff", "choose changed files and show their patches (--staged: only staged changes; a..b or --commits: any two commits)", commands.RunDiff},
	{"log", "browse git logs", commands.RunLog},
	{"unstage", "unstage staged files", commands.RunUnstage},
	{"show", "look at one commit in full", commands.RunShow},
	{"stash", "lmanage stashes, make, pop, delete", commands.RunStash},
	{"blame", "view git blame", commands.RunBlame},
	{"clean", "clean up files", commands.RunClean},
	{"mv", "rename or move a file or folder", commands.RunMv},
	{"rm", "delete tracked files (or just stop tracking them)", commands.RunRm},
	{"undo", "take back changes safely", commands.RunUndo},
	{"init", "create a new repository in a folder", commands.RunInit},
	{"clone", "clone a repository from a URL", commands.RunClone},
	{"remote", "manage remotes", commands.RunRemote},
	{"tag", "create or list tags", commands.RunTag},
	{"rebase", "interactively rebase your branch onto another", commands.RunRebase},
	{"cherry-pick", "copy commits from another branch", commands.RunCherryPick},
	{"reflog", "look at where HEAD (or a branch) has been and recover or return to one of those places", commands.RunReflog},
	{"version", "show ezgit's version", runVersion},
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: ezgit <command> [options]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "commands:")
	for _, c := range ezgitCommands {
		fmt.Fprintf(w, "  %-8s %s\n", c.name, c.summary)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "run `ezgit <command> --help` for a command's options")
	fmt.Fprintln(w, "environment: NO_COLOR turns colours off; NONSENSE_NO_TIPS hides the explanatory tips")
}

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "--version" {
		runVersion(nil)
		return
	}
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		usage(os.Stdout)
		return
	}

	for _, c := range ezgitCommands {
		if c.name == args[0] {
			ui.UseColor = os.Getenv("NO_COLOR") == "" && ui.EnableColor()
			os.Exit(c.run(args[1:]))
		}
	}
	fmt.Fprintf(os.Stderr, "ezgit: unknown command %q\n\n", args[0])
	usage(os.Stderr)
	os.Exit(2)
}
