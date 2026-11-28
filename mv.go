// mv.go - `ezgit mv`: rename or move a tracked file or folder, and stage that, ready for your next
// commit.
//
//	ezgit mv old.txt new.txt      rename a file
//	ezgit mv notes.txt docs       move it into the docs folder (making docs/notes.txt)
//	ezgit mv Readme.md README.md  change only the capital letters (on Windows, git mv is the reliable way)
//
// Git doesn't actually record renames: each commit is a snapshot, and Git spots a rename afterwards
// when one file disappeared and a very similar one appeared. So renaming in Explorer and then
// staging both sides gives the same result; `git mv` just does it in one step.
package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// sameFileOnDisk reports whether two paths are the same file, which happens on Windows and macOS
// when the names differ only in capital letters (those systems ignore case in file names).
func sameFileOnDisk(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// askPath asks for a path when none was typed on the command line. ok is false if the person quit.
func askPath(question string) (answer string, ok bool) {
	answer, got := prompt(question + ", or 'q' to quit, and press enter")
	answer = strings.TrimSpace(answer)
	if !got || answer == "" || strings.EqualFold(answer, "q") {
		fmt.Println("Quit.")
		return "", false
	}
	return answer, true
}

// runMv is `ezgit mv [from] [to]`. Returns the exit code.
func runMv(args []string) int {
	fs, o := flagsFor("mv", "[from] [to]")
	pos, code, ok := logParseArgs(fs, args, 2)
	if !ok {
		return code
	}
	root := preflight()
	showTip(*o, "Renaming or moving a file this way stages the change straight away. Git doesn't store renames:\n"+
		"it notices them when a file vanished and a very similar one appeared, so the file's history\n"+
		"carries on under the new name (ezgit log follows it across the rename).")

	from, to := "", ""
	if len(pos) > 0 {
		from = strings.TrimSpace(pos[0])
	}
	if len(pos) > 1 {
		to = strings.TrimSpace(pos[1])
	}
	if from == "" {
		if from, ok = askPath("Input the file or folder to rename or move (from the folder you're in)"); !ok {
			return 0
		}
	}

	prefix := currentPrefix()
	src, inside := repoPathFromHere(root, prefix, from)
	if !inside {
		errBlock(fmt.Sprintf("Error: '%s' is outside this repository. Aborting.", from))
		return 1
	}
	if src == "." {
		errBlock("Error: that's the whole repository. To move or rename it, move its folder normally; Git doesn't mind. Aborting.")
		return 1
	}
	// :(literal) makes Git look for exactly this name, even if it contains characters like * or [
	files, listed := trackedFiles(root, "", ":(literal)"+src)
	if !listed {
		errBlock("Error: could not list the tracked files. Aborting.")
		return 1
	}
	if len(files) == 0 {
		return explainNotTracked(root, from, src, "Just rename it normally: Git will simply see a different untracked file, and nothing needs staging.")
	}

	if to == "" {
		if to, ok = askPath("Input its new name, or the folder to move it into"); !ok {
			return 0
		}
	}
	dst, inside := repoPathFromHere(root, prefix, to)
	if !inside {
		errBlock(fmt.Sprintf("Error: '%s' is outside this repository. Git can only move files within it. Aborting.", to))
		return 1
	}

	if dst == src {
		fmt.Printf("'%s' already has that name, so there's nothing to do.\n", src)
		return 0
	}
	srcFull := filepath.Join(root, filepath.FromSlash(src))
	// a change of capital letters only: on Windows both names are the same file, so it's no clash
	caseOnly := src != dst && strings.EqualFold(src, dst) && sameFileOnDisk(srcFull, filepath.Join(root, filepath.FromSlash(dst)))
	final := dst
	if !caseOnly {
		if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(dst))); err == nil && info.IsDir() {
			final = path.Join(dst, path.Base(src)) // moving into an existing folder keeps the name
		}
	}
	if final == src {
		fmt.Printf("'%s' already has that name and place, so there's nothing to do.\n", src)
		return 0
	}
	if strings.HasPrefix(final, src+"/") {
		errBlock(fmt.Sprintf("Error: a folder can't be moved inside itself ('%s' into '%s'). Aborting.", src, final))
		return 1
	}
	finalFull := filepath.Join(root, filepath.FromSlash(final))
	if _, err := os.Lstat(finalFull); err == nil && !caseOnly {
		errBlock(fmt.Sprintf("Error: '%s' already exists, and Git won't overwrite it. Aborting.", final))
		fmt.Println("If it should be replaced, remove it first with: ezgit rm " + quoteArgs([]string{hereRelative(prefix, final)}))
		fmt.Println()
		return 1
	}
	parent := path.Dir(final)
	parentFull := filepath.Join(root, filepath.FromSlash(parent))
	_, parentErr := os.Stat(parentFull)
	needFolder := os.IsNotExist(parentErr)

	hasEdits := false
	if entries, read := readStatus(root); read {
		for _, e := range entries {
			if e.code != "??" && (e.path == src || strings.HasPrefix(e.path, src+"/")) {
				hasEdits = true
			}
		}
	}

	fmt.Println()
	if len(files) == 1 && files[0] == src {
		fmt.Println("Git will rename this file:")
	} else {
		fmt.Printf("Git will move this folder and the %d tracked file(s) in it:\n", len(files))
	}
	say("Cyan", fmt.Sprintf("  %s  ->  %s", src, final))
	if needFolder {
		say("DarkGray", fmt.Sprintf("The folder '%s' doesn't exist yet, so it will be created.", parent))
	}
	if caseOnly {
		say("DarkGray", "Only the capital letters change. Windows treats both names as the same file, so a rename like")
		say("DarkGray", "this made in Explorer often goes unnoticed by Git; git mv records it properly.")
	}
	if hasEdits {
		say("DarkGray", "Changes you haven't committed come along too, staged or not, exactly as they are.")
	}
	fmt.Println()
	if !confirmYes("Go ahead?") {
		fmt.Println("Quit.")
		return 0
	}

	if needFolder {
		if err := os.MkdirAll(parentFull, 0o755); err != nil {
			errBlock(fmt.Sprintf("Error: could not create the folder '%s': %v. Aborting.", parent, err))
			return 1
		}
	}
	mvArgs := []string{"mv", "--", src, final}
	say("DarkGray", "Renaming: "+displayCommand(mvArgs))
	if !runGit(root, mvArgs...) {
		if needFolder {
			_ = os.Remove(parentFull) // tidy up the folder made for it; only removed if it's still empty
		}
		errBlock("Error: git mv failed. Nothing was renamed; Git's message above says why.")
		return 1
	}
	say("Green", fmt.Sprintf("Renamed '%s' to '%s' and staged it.", src, final))
	fmt.Print("It's staged, not committed yet. To commit it, run: ")
	say("Magenta", "ezgit commit")
	fmt.Println("To undo it before committing, rename it back the same way: ezgit mv " + quoteArgs([]string{hereRelative(prefix, final), hereRelative(prefix, src)}))
	return 0
}
