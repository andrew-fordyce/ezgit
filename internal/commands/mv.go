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
package commands

import (
	"ezgit/internal/git"
	"ezgit/internal/ui"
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
	answer, got := ui.Prompt(question + ", or 'q' to quit, and press enter")
	answer = strings.TrimSpace(answer)
	if !got || answer == "" || strings.EqualFold(answer, "q") {
		fmt.Println("Quit.")
		return "", false
	}
	return answer, true
}

// repoPathFromHere turns a path typed relative to the folder you're in (prefix is that folder, from
// `git rev-parse --show-prefix`, e.g. "docs/") or an absolute path into a slash-separated path from
// the repository root, which is where ezgit runs git. ok is false for a path outside the repository.
func repoPathFromHere(root, prefix, typed string) (string, bool) {
	p := strings.TrimSpace(typed)
	if rootedNoVolume(p) {
		// e.g. "\folder\file" typed on Windows: rooted on the current drive, not a name relative to
		// here. filepath.IsAbs would call that relative, since it requires a drive letter too.
		p = filepath.VolumeName(root) + p
	}
	if filepath.IsAbs(p) {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return "", false
		}
		p = filepath.ToSlash(rel)
	} else {
		p = prefix + filepath.ToSlash(p)
	}
	// path.Clean tidies "docs/../a.txt" into "a.txt"; anything still starting ".." is outside
	p = path.Clean(p)
	if p == ".." || strings.HasPrefix(p, "../") {
		return "", false
	}
	return p, true
}

// rootedNoVolume reports whether p is rooted (starts with a path separator) but names no drive or
// server, such as "\folder\file" on Windows: on that platform, filepath.IsAbs says that's not
// absolute, but it's still fixed to the current drive's root rather than the folder you're in.
func rootedNoVolume(p string) bool {
	return len(p) > 0 && os.IsPathSeparator(p[0]) && filepath.VolumeName(p) == ""
}

// currentPrefix is the folder you're in, from the repository root ("" at the root, else e.g. "docs/").
func currentPrefix() string {
	prefix, _ := git.Git("", "rev-parse", "--show-prefix")
	return strings.TrimSpace(prefix)
}

// hereRelative is the opposite of repoPathFromHere: a path from the repository root, rewritten
// from the folder you're in (prefix), so a suggested command can be copied and run as shown.
func hereRelative(prefix, repoPath string) string {
	if prefix == "" {
		return repoPath
	}
	rel, err := filepath.Rel(filepath.FromSlash(prefix), filepath.FromSlash(repoPath))
	if err != nil {
		return repoPath
	}
	return filepath.ToSlash(rel)
}

// explainNotTracked says why Git found nothing at a path: either nothing is there at all, or it's
// there but Git has never tracked it (then hint says what to do instead). Returns the exit code.
func explainNotTracked(root, typed, repoPath, hint string) int {
	ui.ErrBlock(fmt.Sprintf("Error: Git isn't tracking anything at '%s'. Aborting.", typed))
	if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(repoPath))); err == nil {
		fmt.Println("It's on your computer, but Git has never tracked it (it's untracked or ignored).")
		fmt.Println(hint)
	} else {
		fmt.Println("Check the spelling, and that the path is written from the folder you're in.")
		fmt.Println("To list every file Git tracks, run: git ls-files")
	}
	fmt.Println()
	return 1
}

// runMv is `ezgit mv [from] [to]`. Returns the exit code.
func RunMv(args []string) int {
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
		ui.ErrBlock(fmt.Sprintf("Error: '%s' is outside this repository. Aborting.", from))
		return 1
	}
	if src == "." {
		ui.ErrBlock("Error: that's the whole repository. To move or rename it, move its folder normally; Git doesn't mind. Aborting.")
		return 1
	}
	// :(literal) makes Git look for exactly this name, even if it contains characters like * or [
	files, listed := trackedFiles(root, "", ":(literal)"+src)
	if !listed {
		ui.ErrBlock("Error: could not list the tracked files. Aborting.")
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
		ui.ErrBlock(fmt.Sprintf("Error: '%s' is outside this repository. Git can only move files within it. Aborting.", to))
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
		ui.ErrBlock(fmt.Sprintf("Error: a folder can't be moved inside itself ('%s' into '%s'). Aborting.", src, final))
		return 1
	}
	finalFull := filepath.Join(root, filepath.FromSlash(final))
	if _, err := os.Lstat(finalFull); err == nil && !caseOnly {
		ui.ErrBlock(fmt.Sprintf("Error: '%s' already exists, and Git won't overwrite it. Aborting.", final))
		fmt.Println("If it should be replaced, remove it first with: ezgit rm " + quoteArgs([]string{hereRelative(prefix, final)}))
		fmt.Println()
		return 1
	}
	parent := path.Dir(final)
	parentFull := filepath.Join(root, filepath.FromSlash(parent))
	_, parentErr := os.Stat(parentFull)
	needFolder := os.IsNotExist(parentErr)

	hasEdits := false
	if entries, read := git.ReadStatus(root); read {
		for _, e := range entries {
			if e.Code != "??" && (e.Path == src || strings.HasPrefix(e.Path, src+"/")) {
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
	ui.Say("Cyan", fmt.Sprintf("  %s  ->  %s", src, final))
	if needFolder {
		ui.Say("DarkGray", fmt.Sprintf("The folder '%s' doesn't exist yet, so it will be created.", parent))
	}
	if caseOnly {
		ui.Say("DarkGray", "Only the capital letters change. Windows treats both names as the same file, so a rename like")
		ui.Say("DarkGray", "this made in Explorer often goes unnoticed by Git; git mv records it properly.")
	}
	if hasEdits {
		ui.Say("DarkGray", "Changes you haven't committed come along too, staged or not, exactly as they are.")
	}
	fmt.Println()
	if !confirmYes("Go ahead?") {
		fmt.Println("Quit.")
		return 0
	}

	if needFolder {
		if err := os.MkdirAll(parentFull, 0o755); err != nil {
			ui.ErrBlock(fmt.Sprintf("Error: could not create the folder '%s': %v. Aborting.", parent, err))
			return 1
		}
	}
	mvArgs := []string{"mv", "--", src, final}
	ui.Say("DarkGray", "Renaming: "+ui.DisplayCommand(mvArgs))
	if !git.RunGit(root, mvArgs...) {
		if needFolder {
			_ = os.Remove(parentFull) // tidy up the folder made for it; only removed if it's still empty
		}
		ui.ErrBlock("Error: git mv failed. Nothing was renamed; Git's message above says why.")
		return 1
	}
	ui.Say("Green", fmt.Sprintf("Renamed '%s' to '%s' and staged it.", src, final))
	fmt.Print("It's staged, not committed yet. To commit it, run: ")
	ui.Say("Magenta", "ezgit commit")
	fmt.Println("To undo it before committing, rename it back the same way: ezgit mv " + quoteArgs([]string{hereRelative(prefix, final), hereRelative(prefix, src)}))
	return 0
}
