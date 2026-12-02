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
	prefix := currentPrefix()
	var files []string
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
		// an exact name wins (so "a[1].txt" is just that file); otherwise treat it as a pattern like "*.log"
		found, listed := trackedFiles(root, "", ":(literal)"+p)
		if listed && len(found) == 0 {
			found, listed = trackedFiles(root, "", p)
		}
		if !listed {
			errBlock("Error: could not list the tracked files. Aborting.")
			return 1
		}
		if len(found) == 0 {
			return explainNotTracked(root, t, p, "There's nothing for Git to remove. If you don't want it, delete it normally.\n"+
				"To clear out every untracked file at once, run: ezgit clean")
		}
		for _, f := range found {
			if !seen[f] {
				seen[f] = true
				files = append(files, f)
			}
		}
	}

	fmt.Println()
	fmt.Println("These tracked files will be deleted from your computer, and the deletion staged:")
	for _, f := range files {
		fmt.Println("  " + f)
	}
	fmt.Println()
	if !confirmYes(fmt.Sprintf("Remove %d file(s)?", len(files))) {
		fmt.Println("Quit.")
		return 0
	}

	cmd := append([]string{"rm", "--"}, files...)
	say("DarkGray", "Removing: "+displayCommand(cmd))
	if !runGit(root, cmd...) {
		errBlock("Error: git rm failed. Aborting.")
		return 1
	}
	say("Green", fmt.Sprintf("Removed %d file(s) and staged the deletion.", len(files)))
	return 0
}
