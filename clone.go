// clone.go - `ezgit clone`: download a copy of an existing repository (e.g. from GitHub).
//
//	ezgit clone                                   ask for the URL and the folder name
//	ezgit clone https://github.com/you/proj.git   download it into a new folder called proj
//	ezgit clone <url> my-folder                   download it into my-folder instead
//	ezgit clone <url> -b develop                  start on the develop branch instead of the default
//
// Cloning copies every commit and branch, checks out the default branch, and saves the URL as a
// remote called 'origin', so pull and push know where to go afterwards.
package main

import (
	"fmt"
	"path/filepath"
	"strings"
)

// runClone is `ezgit clone [url] [folder] [-b branch]`. Returns the exit code.
func runClone(args []string) int {
	fs, o := flagsFor("clone", "[url] [folder]")
	branchFlag := fs.String("b", "", "check out this branch after cloning instead of the repository's default")
	pos, code, ok := logParseArgs(fs, args, 2)
	if !ok {
		return code
	}
	requireGit()
	showTip(*o, "Cloning downloads a full copy of a repository (every commit and branch) into a new folder on your computer,\n"+
		"and remembers where it came from as the remote 'origin', so ezgit pull and ezgit push work straight away.")

	// 1. what to clone, and where to: from the command line, or asked for
	url, folder := "", ""
	if len(pos) > 0 {
		url = strings.TrimSpace(pos[0])
	}
	if len(pos) > 1 {
		folder = strings.TrimSpace(pos[1])
	}
	if url == "" {
		if url, ok = askCloneURL(); !ok {
			fmt.Println("Quit.")
			return 0
		}
		if folder == "" {
			if folder, ok = askCloneFolder(cloneFolderName(url)); !ok {
				fmt.Println("Quit.")
				return 0
			}
		}
	}
	if folder == "" {
		folder = cloneFolderName(url)
	}
	if folder == "" {
		return usageError(fmt.Sprintf("couldn't work out a folder name from '%s'; give one: ezgit clone <url> <folder>", url))
	}
	abs, err := filepath.Abs(folder)
	if err != nil {
		errBlock(fmt.Sprintf("Error: could not work out where '%s' is. Aborting.", folder))
		return 1
	}

	// 2. the safety checks: something already in the way, or landing inside another repository
	if problem := folderInTheWay(abs); problem != "" {
		errBlock("Error: " + problem + ", so Git can't clone into it.")
		fmt.Println("Pick another folder name, e.g.:")
		say("Magenta", "ezgit clone "+quoteArgs([]string{url, folder + "-2"}))
		return 1
	}
	if !confirmNotNested(abs) {
		fmt.Println("Quit.")
		return 0
	}

	// 3. download it; git's own progress is shown as it goes
	branch := strings.TrimSpace(*branchFlag)
	req := cloneArgs(url, folder, branch)
	say("DarkGray", "Cloning: "+displayCommand(req))
	if !runGit("", req...) {
		errBlock("Error: the clone failed (Git's message above says why).")
		fmt.Println("Common causes: a typo in the URL, a private repository you haven't signed in to,")
		fmt.Println("or no internet connection.")
		if branch != "" {
			fmt.Printf("Also check the repository really has a branch called '%s'.\n", branch)
		}
		return 1
	}

	// 4. what you've got, and what next
	fmt.Println()
	say("Green", fmt.Sprintf("Cloned into %s", abs))
	head := readHead(abs)
	if head.unborn {
		say("Yellow", "The repository is empty (no commits yet), so there are no files to see.")
	} else {
		fmt.Printf("You're on the branch '%s'.\n", head.branch)
		if names := clonedBranches(abs); len(names) > 1 {
			shown := names
			if len(shown) > 10 {
				shown = shown[:10]
			}
			more := ""
			if len(names) > len(shown) {
				more = fmt.Sprintf(" and %d more", len(names)-len(shown))
			}
			fmt.Printf("It has %d branches: %s%s. ezgit switch moves to one of them.\n", len(names), strings.Join(shown, ", "), more)
		}
	}
	warnMissingIdentity(abs)
	fmt.Println()
	fmt.Println("ezgit can't change your terminal's folder for you, so next run:")
	say("Magenta", "cd "+quoteArgs([]string{folder}))
	say("Magenta", "ezgit status")
	return 0
}
