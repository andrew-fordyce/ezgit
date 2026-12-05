// clone.go - `ezgit clone`: download a copy of an existing repository (e.g. from GitHub).
//
//	ezgit clone                                   ask for the URL and the folder name
//	ezgit clone https://github.com/you/proj.git   download it into a new folder called proj
//	ezgit clone <url> my-folder                   download it into my-folder instead
//	ezgit clone <url> -b develop                  start on the develop branch instead of the default
//
// Cloning copies every commit and branch, checks out the default branch, and saves the URL as a
// remote called 'origin', so pull and push know where to go afterwards.
package commands

import (
	gitpkg "ezgit/internal/git"
	"ezgit/internal/ui"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// cloneFolderName works out the folder Git would create for a URL: the last part of the address,
// without a trailing ".git". So https://github.com/you/proj.git, git@github.com:you/proj.git and
// C:\code\proj all give "proj". It returns "" when there's nothing usable.
func cloneFolderName(url string) string {
	name := strings.TrimRight(strings.TrimSpace(url), `/\`)
	name = strings.TrimSuffix(name, ".git")
	name = strings.TrimRight(name, `/\`)
	// the name starts after the last / or \ (paths) or : (the git@host:path style)
	if i := strings.LastIndexAny(name, `/\:`); i >= 0 {
		name = name[i+1:]
	}
	return name
}

// cloneArgs is `git clone [-b branch] -- <url> <folder>`. "--" stops a URL or folder starting with
// "-" being read as an option.
func cloneArgs(url, folder, branch string) []string {
	args := []string{"clone"}
	if branch != "" {
		args = append(args, "-b", branch)
	}
	return append(args, "--", url, folder)
}

// folderInTheWay explains why a folder can't be cloned into ("" when it's fine). Git only clones
// into a folder that doesn't exist yet or is completely empty.
func folderInTheWay(abs string) string {
	info, err := os.Stat(abs)
	if err != nil {
		return "" // doesn't exist yet: Git will create it
	}
	if !info.IsDir() {
		return fmt.Sprintf("%s is a file", abs)
	}
	if entries, err := os.ReadDir(abs); err != nil || len(entries) > 0 {
		return fmt.Sprintf("the folder %s already exists and isn't empty", abs)
	}
	return ""
}

// clonedBranches lists the branches the new copy knows about on origin (without origin/HEAD,
// which only points at the default branch).
func clonedBranches(root string) []string {
	out, _ := gitpkg.Output(root, "for-each-ref", "--format=%(refname:short)", "refs/remotes/origin")
	var names []string
	for _, n := range gitpkg.NonEmptyLines(out) {
		n = strings.TrimSpace(n)
		if strings.Contains(n, "/") && !strings.HasSuffix(n, "/HEAD") {
			names = append(names, n)
		}
	}
	return names
}

// askCloneURL asks for the address to clone. ok is false when the person quits.
func askCloneURL() (string, bool) {
	fmt.Println("The URL is on the repository's page (GitHub: the green 'Code' button), e.g.")
	fmt.Println("https://github.com/someone/project.git or git@github.com:someone/project.git")
	line, got := ui.Prompt("Input the URL to clone, or 'q' (or blank) to quit, and press enter")
	fmt.Println()
	url := strings.TrimSpace(line)
	if !got || url == "" || strings.EqualFold(url, "q") {
		return "", false
	}
	return url, true
}

// askCloneFolder asks which folder to clone into, offering the name from the URL.
func askCloneFolder(suggestion string) (string, bool) {
	text := "Input the folder to clone into"
	if suggestion != "" {
		text += fmt.Sprintf(", [blank] = %s", suggestion)
	}
	line, got := ui.Prompt(text + ", or 'q' to quit, and press enter")
	fmt.Println()
	folder := strings.TrimSpace(line)
	if !got || strings.EqualFold(folder, "q") {
		return "", false
	}
	if folder == "" {
		folder = suggestion
	}
	return folder, folder != ""
}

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
		ui.ErrBlock(fmt.Sprintf("Error: could not work out where '%s' is. Aborting.", folder))
		return 1
	}

	// 2. the safety checks: something already in the way, or landing inside another repository
	if problem := folderInTheWay(abs); problem != "" {
		ui.ErrBlock("Error: " + problem + ", so Git can't clone into it.")
		fmt.Println("Pick another folder name, e.g.:")
		ui.Say("Magenta", "ezgit clone "+quoteArgs([]string{url, folder + "-2"}))
		return 1
	}
	if !confirmNotNested(abs) {
		fmt.Println("Quit.")
		return 0
	}

	// 3. download it; git's own progress is shown as it goes
	branch := strings.TrimSpace(*branchFlag)
	req := cloneArgs(url, folder, branch)
	ui.Say("DarkGray", "Cloning: "+ui.DisplayCommand(req))
	if !gitpkg.Run("", req...) {
		ui.ErrBlock("Error: the clone failed (Git's message above says why).")
		fmt.Println("Common causes: a typo in the URL, a private repository you haven't signed in to,")
		fmt.Println("or no internet connection.")
		if branch != "" {
			fmt.Printf("Also check the repository really has a branch called '%s'.\n", branch)
		}
		return 1
	}

	// 4. what you've got, and what next
	fmt.Println()
	ui.Say("Green", fmt.Sprintf("Cloned into %s", abs))
	head := readHead(abs)
	if head.unborn {
		ui.Say("Yellow", "The repository is empty (no commits yet), so there are no files to see.")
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
	ui.Say("Magenta", "cd "+quoteArgs([]string{folder}))
	ui.Say("Magenta", "ezgit status")
	return 0
}
