// init.go - `ezgit init`: turn a folder into a new Git repository, with the checks a beginner needs.
//
//	ezgit init               make the current folder a repository
//	ezgit init my-project    make (or create) the folder my-project a repository
//	ezgit init -b trunk      name the first branch 'trunk' instead of your default (normally main)
//
// `git init` itself is one command, but it is easy to run it in the wrong place: in your home
// folder (so Git starts tracking everything you own) or inside another repository (a repository in
// a repository, which confuses both). ezgit checks for those first, picks a sensible first branch
// name, and tells you what to do next.
package commands

import (
	gitpkg "ezgit/internal/git"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"ezgit/internal/ui"
)

// requireGit stops with an explanation when git isn't installed (or isn't on the PATH).
func requireGit() {
	if _, err := exec.LookPath("git"); err != nil {
		ui.Fail("Error: 'git' command not found in this session PATH. Aborting.",
			"Install Git and/or restart your terminal so 'git' is available, then try again.")
	}
}

// repoRootAt returns the top folder of the repository that dir is inside, or "" when it isn't in
// one. dir must exist (git -C needs a real folder to start from).
func repoRootAt(dir string) string {
	out, code := gitpkg.ExitCode(dir, "rev-parse", "--show-toplevel")
	if code != 0 {
		return ""
	}
	return strings.TrimSpace(out)
}

// nearestExistingDir walks up from path until it finds a folder that exists, so we can ask Git
// about a folder that init or clone is about to create.
func nearestExistingDir(path string) string {
	for {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return path
		}
		parent := filepath.Dir(path)
		if parent == path {
			return path // reached the top of the drive
		}
		path = parent
	}
}

// samePath reports whether two paths name the same folder. Git prints paths with forward slashes,
// and Windows ignores the case of folder names, so both are smoothed out before comparing.
func samePath(a, b string) bool {
	a, b = filepath.Clean(filepath.FromSlash(a)), filepath.Clean(filepath.FromSlash(b))
	if os.PathSeparator == '\\' {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// isHomeDir reports whether path is the person's home folder (C:\Users\you, /home/you, ...).
func isHomeDir(path string) bool {
	home, err := os.UserHomeDir()
	return err == nil && samePath(home, path)
}

// confirmNotNested warns when folder would end up inside an existing repository and asks whether to
// carry on. It returns true when it's fine to continue.
func confirmNotNested(folder string) bool {
	outer := repoRootAt(nearestExistingDir(folder))
	if outer == "" {
		return true
	}
	fmt.Println()
	ui.Say("Yellow", fmt.Sprintf("Warning: %s is inside another Git repository (%s).", folder, filepath.FromSlash(outer)))
	fmt.Println("A repository inside a repository is usually a mistake: the outer one sees the inner folder as a")
	fmt.Println("single mystery entry and won't track its files. Normally you'd pick a folder outside it.")
	return confirmYes("Carry on anyway?")
}

// warnMissingIdentity reminds the person to set their name and email, which Git refuses to commit
// without. root is the repository to check (its own settings count as well as the global ones).
func warnMissingIdentity(root string) {
	var missing []string
	for _, key := range []string{"user.name", "user.email"} {
		if out, _ := gitpkg.Output(root, "config", "--get", key); strings.TrimSpace(out) == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) == 0 {
		return
	}
	fmt.Println()
	ui.Say("Yellow", fmt.Sprintf("Note: %s isn't set yet, and Git needs it before you can commit. Set it once with:", strings.Join(missing, " and ")))
	for _, key := range missing {
		example := "\"Your Name\""
		if key == "user.email" {
			example = "you@example.com"
		}
		ui.Say("Magenta", fmt.Sprintf("ezgit config %s %s", key, example))
	}
}

// initArgs is `git init -b <branch> -- <folder>`. "--" stops a folder name starting with "-" being
// read as an option.
func initArgs(branch, folder string) []string {
	return []string{"init", "-b", branch, "--", folder}
}

// firstBranchName picks the first branch's name: -b if given, else the person's
// init.defaultBranch setting, else main (Git's own fallback is still 'master' on many installs).
func firstBranchName(flag string) (name, source string) {
	if name = strings.TrimSpace(flag); name != "" {
		return name, "from -b"
	}
	if out, _ := gitpkg.Output("", "config", "--get", "init.defaultBranch"); strings.TrimSpace(out) != "" {
		return strings.TrimSpace(out), "your init.defaultBranch setting"
	}
	return "main", "ezgit's default; change it for good with: ezgit config init.defaultBranch <name>"
}

// runInitCommand is `ezgit init [-b branch] [folder]`. Returns the exit code.
func runInit(args []string) int {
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
		ui.ErrBlock(fmt.Sprintf("Error: could not work out where '%s' is. Aborting.", folder))
		return 1
	}

	// 1. the safety checks: a file in the way, already a repository, the home folder, nesting
	if info, err := os.Stat(abs); err == nil {
		if !info.IsDir() {
			ui.ErrBlock(fmt.Sprintf("Error: %s is a file, not a folder. Aborting.", abs))
			return 1
		}
		if root := repoRootAt(abs); root != "" && samePath(root, abs) {
			ui.Say("Yellow", fmt.Sprintf("%s is already a Git repository, so there's nothing to do.", abs))
			fmt.Println("To see where it's up to, run:")
			ui.Say("Magenta", "ezgit status")
			return 0
		}
	}
	if isHomeDir(abs) {
		ui.Say("Yellow", fmt.Sprintf("Warning: %s is your home folder. A repository here would track everything you own.", abs))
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
	if _, c := gitpkg.ExitCode("", "check-ref-format", "--branch", branch); c != 0 || strings.HasPrefix(branch, "-") {
		return usageError(fmt.Sprintf("'%s' isn't a usable branch name, e.g. main", branch))
	}

	// 3. create it
	req := initArgs(branch, folder)
	ui.Say("DarkGray", "Creating the repository: "+ui.DisplayCommand(req))
	if !gitpkg.Run("", req...) {
		ui.ErrBlock(fmt.Sprintf("Error: Git could not create a repository in %s. Aborting.", abs))
		return 1
	}
	ui.Say("Green", fmt.Sprintf("%s is now a Git repository. Your first branch is '%s' (%s).", abs, branch, source))

	// 4. what next
	warnMissingIdentity(abs)
	fmt.Println()
	fmt.Println("Next steps:")
	if folder != "." {
		ui.Say("Magenta", "cd "+quoteArgs([]string{folder}))
	}
	fmt.Println("  Optionally add a .gitignore file listing what Git should never track (build output, secrets, .env files).")
	ui.Say("Magenta", "ezgit add")
	ui.Say("Magenta", "ezgit commit -m \"First commit\"")
	fmt.Println("  To put it on a server (e.g. a new, empty GitHub repository), then:")
	ui.Say("Magenta", "ezgit remote add origin <URL>")
	ui.Say("Magenta", "ezgit push")
	return 0
}
