// init.go - `ezgit init`: turn a folder into a new Git repository, with the checks a beginner needs.
//
// `git init` itself is one command, but it is easy to run it in the wrong place: in your home
// folder (so Git starts tracking everything you own) or inside another repository (a repository in
// a repository, which confuses both). ezgit checks for those first, picks a sensible first branch
// name, and tells you what to do next.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// runInitCommand is `ezgit init [-b branch] [folder]`. Returns the exit code.
func runInitCommand(args []string) int {
	fs, o := flagsFor("init", "[folder]")
	branchFlag := fs.String("b", "", "name for the first branch (default: your init.defaultBranch setting, or main)")
	pos, code, ok := logParseArgs(fs, args, 1)
	if !ok {
		return code
	}
	requireGit()
	showTip(*o, "A repository is a folder Git keeps history for. 'init' adds a hidden .git folder where that history lives;\n"+
		"your files aren't touched. After this, ezgit add and ezgit commit save your first snapshot.")

	folder := "."
	if len(pos) > 0 && strings.TrimSpace(pos[0]) != "" {
		folder = strings.TrimSpace(pos[0])
	}
	abs, err := filepath.Abs(folder)
	if err != nil {
		errBlock(fmt.Sprintf("Error: could not work out where '%s' is. Aborting.", folder))
		return 1
	}

	// 1. the safety checks: a file in the way, already a repository, the home folder, nesting
	if info, err := os.Stat(abs); err == nil {
		if !info.IsDir() {
			errBlock(fmt.Sprintf("Error: %s is a file, not a folder. Aborting.", abs))
			return 1
		}
		if root := repoRootAt(abs); root != "" && samePath(root, abs) {
			say("Yellow", fmt.Sprintf("%s is already a Git repository, so there's nothing to do.", abs))
			fmt.Println("To see where it's up to, run:")
			say("Magenta", "ezgit status")
			return 0
		}
	}
	if isHomeDir(abs) {
		say("Yellow", fmt.Sprintf("Warning: %s is your home folder. A repository here would track everything you own.", abs))
		fmt.Println("Usually you want a folder just for the project, e.g. ezgit init my-project")
		if !confirmYes("Make your home folder a repository anyway?") {
			fmt.Println("Quit.")
			return 0
		}
	}
	if !confirmNotNested(abs) {
		fmt.Println("Quit.")
		return 0
	}

	// 2. the first branch's name, checked the way Git checks branch names
	branch, source := firstBranchName(*branchFlag)
	if _, c := gitCode("", "check-ref-format", "--branch", branch); c != 0 || strings.HasPrefix(branch, "-") {
		return usageError(fmt.Sprintf("'%s' isn't a usable branch name, e.g. main", branch))
	}

	// 3. create it
	req := initArgs(branch, folder)
	say("DarkGray", "Creating the repository: "+displayCommand(req))
	if !runGit("", req...) {
		errBlock(fmt.Sprintf("Error: Git could not create a repository in %s. Aborting.", abs))
		return 1
	}
	say("Green", fmt.Sprintf("%s is now a Git repository. Your first branch is '%s' (%s).", abs, branch, source))

	// 4. what next
	warnMissingIdentity(abs)
	fmt.Println()
	fmt.Println("Next steps:")
	if folder != "." {
		say("Magenta", "cd "+quoteArgs([]string{folder}))
	}
	fmt.Println("  Optionally add a .gitignore file listing what Git should never track (build output, secrets, .env files).")
	say("Magenta", "ezgit add")
	say("Magenta", "ezgit commit -m \"First commit\"")
	fmt.Println("  To put it on a server (e.g. a new, empty GitHub repository), then:")
	say("Magenta", "ezgit remote add origin <URL>")
	say("Magenta", "ezgit push")
	return 0
}
