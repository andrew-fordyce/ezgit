// rm.go - `ezgit rm`: delete tracked files (or just stop tracking them) and stage that, ready for
// your next commit.
//
//	ezgit rm old.txt            delete old.txt and stage the deletion
//	ezgit rm docs/drafts        delete a folder and every tracked file in it
//	ezgit rm --cached .env      stop tracking .env but keep it on your computer (offers .gitignore)
//	ezgit rm --force notes.txt  delete it even though it has changes that were never committed
//
// Deleting a file in Explorer and then staging that is exactly the same as `git rm`; this does both
// in one go, shows what will be removed first, and explains what it means for everyone else.
// rm.go - `ezgit rm`: delete tracked files (or just stop tracking them) and stage that.
package main

import (
	"fmt"
	"strings"
)

// rmRequest is one `git rm`: what was typed, and every tracked file that covers.
type rmRequest struct {
	paths     []string // what was typed, as paths from the repository root
	typed     []string // the same paths as typed, from the folder you're in (for commands shown to you)
	files     []string // every tracked file those paths cover, each listed once
	recursive bool     // true when a path is a folder or pattern (so `git rm` would need -r)
}

// args is the git command that does the removal. The file list is fed in on standard input
// (--pathspec-from-file) so thousands of files can't overflow the command line, and
// --literal-pathspecs makes git take each name exactly as written: without it, a file called
// "a[1].txt" would also match "a1.txt".
func (r rmRequest) args(dryRun bool) []string {
	args := []string{"--literal-pathspecs", "rm", "--pathspec-from-file=-", "--pathspec-file-nul"}
	if dryRun {
		args = append(args, "-n") // report what would happen, change nothing
	}
	return args
}

// input is the file list for --pathspec-file-nul: every name followed by a NUL character.
func (r rmRequest) input() string {
	return strings.Join(r.files, "\x00") + "\x00"
}

// shownCommand is the git command as you would type it yourself for the same paths.
func (r rmRequest) shownCommand(dryRun bool) string {
	args := []string{"rm"}
	if dryRun {
		args = append(args, "-n")
	}
	if r.recursive {
		args = append(args, "-r")
	}
	return displayCommand(append(append(args, "--"), r.typed...))
}

// explainRmRefusal turns git's refusal (from the dry run) into plain English and the ways forward.
func explainRmRefusal(r rmRequest, gitSaid string) int {
	errBlock("Error: Git refused to remove these files. Nothing was changed.")
	for _, line := range nonEmptyLines(gitSaid) {
		say("DarkGray", "  "+line)
	}
	fmt.Println()
	paths := quoteArgs(r.typed)
	explained := false
	if strings.Contains(gitSaid, "local modifications") {
		explained = true
		fmt.Println("Some of these files have changes you haven't committed. Removing them would lose those")
		fmt.Println("changes for good, so Git stops you. Your options:")
		fmt.Println("  - keep the changes: commit them first (ezgit commit) or put them aside (ezgit stash), then try again")
		fmt.Println("  - throw the changes away and remove anyway: ezgit rm --force " + paths)
	}
	if strings.Contains(gitSaid, "staged content different") {
		explained = true
		fmt.Println("Some of these files have staged changes that match neither the file on your computer nor")
		fmt.Println("your last commit, so removing them would lose something either way. Your options:")
		fmt.Println("  - unstage those changes first (ezgit unstage), then try again")
		fmt.Println("  - throw the staged changes away and remove anyway: ezgit rm --force " + paths)
	}
	if !explained {
		fmt.Println("Read Git's message above for the reason.")
	}
	fmt.Println()
	return 1
}

func runRm(args []string) int {
	fs, o := flagsFor("rm", "[path...]")
	// git needs -r for folders; ezgit always lists a folder's files first, so -r is just accepted
	fs.Bool("r", false, "accepted for familiarity: folders are always allowed (their files are listed first)")
	typed, code, ok := logParseArgs(fs, args, -1)
	if !ok {
		return code
	}
	root := preflight()
	showTip(*o, "Removing a file deletes it from your computer and stages that deletion for your next commit,\n"+
		"exactly as if you'd deleted it in Explorer and then staged it.")

	if len(typed) == 0 {
		answer, got := prompt("Input the file or folder to remove (from the folder you're in), or 'q' to quit, and press enter")
		answer = strings.TrimSpace(answer)
		if !got || answer == "" || strings.EqualFold(answer, "q") {
			fmt.Println("Quit.")
			return 0
		}
		typed = []string{answer}
	}

	// work out every tracked file the typed paths cover, each listed once
	req := rmRequest{}
	prefix := currentPrefix()
	seen := map[string]bool{}
	for _, t := range typed {
		if strings.TrimSpace(t) == "" {
			return usageError("an empty path was given; name the file or folder to remove")
		}
		p, inside := repoPathFromHere(root, prefix, t)
		if !inside {
			errBlock(fmt.Sprintf("Error: '%s' is outside this repository. Aborting.", t))
			return 1
		}
		files, listed := trackedFiles(root, "", ":(literal)"+p)
		if listed && len(files) == 0 {
			files, listed = trackedFiles(root, "", p)
		}
		if !listed {
			errBlock("Error: could not list the tracked files. Aborting.")
			return 1
		}
		if len(files) == 0 {
			return explainNotTracked(root, t, p, "There's nothing for Git to remove. If you don't want it, delete it normally.\n"+
				"To clear out every untracked file at once, run: ezgit clean")
		}
		if len(files) > 1 || files[0] != p {
			req.recursive = true // a folder or pattern
		}
		req.paths = append(req.paths, p)
		req.typed = append(req.typed, strings.TrimSpace(t))
		for _, f := range files {
			if !seen[f] {
				seen[f] = true
				req.files = append(req.files, f)
			}
		}
	}

	// the dry run makes git do all its safety checks without touching anything
	say("DarkGray", "Checking Git is happy to remove them: "+req.shownCommand(true))
	if out, fine := gitInput(root, req.input(), req.args(true)...); !fine {
		return explainRmRefusal(req, out)
	}

	fmt.Println()
	fmt.Println("These tracked files will be deleted from your computer, and the deletion staged:")
	for _, f := range req.files {
		fmt.Println("  " + f)
	}
	fmt.Println()
	if !confirmYes(fmt.Sprintf("Remove %d file(s)?", len(req.files))) {
		fmt.Println("Quit.")
		return 0
	}

	say("DarkGray", "Removing: "+req.shownCommand())
	if out, done := gitInput(root, req.input(), req.args()...); !done {
		errBlock("Error: git rm failed. Aborting.")
		for _, line := range nonEmptyLines(out) {
			say("DarkGray", "  "+line)
		}
		return 1
	}
	say("Green", fmt.Sprintf("Removed %d file(s) and staged the deletion.", len(req.files)))
	return 0
}
