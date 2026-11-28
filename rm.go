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
package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// rmListLimit is how many files are listed before the rest are summed up as "... and N more".
const rmListLimit = 30

// rmRequest is one `git rm`: what was typed, and every tracked file that covers.
type rmRequest struct {
	paths     []string // what was typed, as paths from the repository root (folders and patterns allowed)
	typed     []string // the same paths as typed, from the folder you're in (for commands shown to you)
	files     []string // every tracked file those paths cover, each listed once
	recursive bool     // true when a path is a folder or pattern (so `git rm` would need -r)
	cached    bool     // stop tracking, but leave the files on disk
	force     bool     // remove even when that loses changes that were never committed
}

// args is the git command that does the removal (dryRun: -n, only report what would go). The file
// list is fed in on standard input (--pathspec-from-file) so thousands of files can't overflow the
// command line, and --literal-pathspecs makes Git take each name exactly as written: without it, a
// file called "a[1].txt" would also match "a1.txt".
func (r rmRequest) args(dryRun bool) []string {
	args := []string{"--literal-pathspecs", "rm", "--pathspec-from-file=-", "--pathspec-file-nul"}
	if dryRun {
		args = append(args, "-n")
	}
	if r.cached {
		args = append(args, "--cached")
	}
	if r.force {
		args = append(args, "-f")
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
	if r.cached {
		args = append(args, "--cached")
	}
	if r.force {
		args = append(args, "-f")
	}
	return displayCommand(append(append(args, "--"), r.typed...))
}

// repoPathFromHere turns a path typed relative to the folder you're in (prefix is that folder, from
// `git rev-parse --show-prefix`, e.g. "docs/") or an absolute path into a slash-separated path from
// the repository root, which is where ezgit runs git. ok is false for a path outside the repository.
func repoPathFromHere(root, prefix, typed string) (string, bool) {
	p := strings.TrimSpace(typed)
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

// currentPrefix is the folder you're in, from the repository root ("" at the root, else e.g. "docs/").
func currentPrefix() string {
	prefix, _ := git("", "rev-parse", "--show-prefix")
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
	errBlock(fmt.Sprintf("Error: Git isn't tracking anything at '%s'. Aborting.", typed))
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
		if !r.cached {
			fmt.Println("  - keep the files on your computer and just stop tracking them: ezgit rm --cached " + paths)
		}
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

// gitignoreEntry is the .gitignore line that matches exactly this path from the repository root:
// the leading "/" stops it matching files of the same name in other folders, and a trailing "/"
// marks a folder. exact escapes the characters .gitignore treats as a pattern (* ? [ \), for a
// real file name rather than a pattern someone typed such as "*.log".
func gitignoreEntry(repoPath string, dir, exact bool) string {
	entry := repoPath
	if exact {
		entry = strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(entry)
	}
	entry = "/" + entry
	if dir {
		entry += "/"
	}
	return entry
}

// appendGitignore adds lines to the .gitignore at the repository root, creating it if needed.
func appendGitignore(root string, lines []string) error {
	file := filepath.Join(root, ".gitignore")
	existing, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	text := ""
	if len(existing) > 0 && !strings.HasSuffix(string(existing), "\n") {
		text = "\n" // finish the last line so ours start on a line of their own
	}
	text += strings.Join(lines, "\n") + "\n"
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// offerGitignore runs after `rm --cached`: for each path that .gitignore doesn't already cover, it
// shows the line that would ignore it and offers to add those lines (and stage .gitignore, so it
// goes into the same commit). Returns the exit code.
func offerGitignore(root string, paths []string) int {
	var entries []string
	for _, p := range paths {
		// check-ignore exits 0 when the path is already ignored; --no-index checks the rules alone
		if _, code := gitCode(root, "check-ignore", "-q", "--no-index", "--", p); code == 0 {
			continue
		}
		// a path that exists as typed is a real name; one that doesn't is a pattern such as "*.log"
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(p)))
		entries = append(entries, gitignoreEntry(p, err == nil && info.IsDir(), err == nil))
	}
	if len(entries) == 0 {
		say("DarkGray", ".gitignore already covers them, so Git won't suggest adding them again.")
		return 0
	}
	fmt.Println()
	fmt.Println("They now show up as untracked files, and could easily be added again by accident.")
	fmt.Println("These .gitignore lines would make Git ignore them:")
	for _, e := range entries {
		say("Cyan", "  "+e)
	}
	fmt.Println()
	if !confirmYes("Add these lines to .gitignore?") {
		fmt.Println("Okay, .gitignore is unchanged. You can add the lines yourself later.")
		return 0
	}
	if err := appendGitignore(root, entries); err != nil {
		errBlock("Error: could not update .gitignore: " + err.Error())
		return 1
	}
	say("DarkGray", "Staging .gitignore so it goes into the same commit: git add -- .gitignore")
	if !runGit(root, "add", "--", ".gitignore") {
		errBlock("Error: .gitignore was updated but Git could not stage it. Run: ezgit add")
		return 1
	}
	say("Green", "Added to .gitignore and staged it.")
	return 0
}

// runRm is `ezgit rm [path...] [--cached] [--force]`. Returns the exit code.
func runRm(args []string) int {
	fs, o := flagsFor("rm", "[path...]")
	cached := fs.Bool("cached", false, "stop tracking the files but keep them on your computer")
	var force bool
	fs.BoolVar(&force, "f", false, "remove even if the files have changes that were never committed (those changes are lost)")
	fs.BoolVar(&force, "force", false, "the same as -f")
	// git needs -r for folders; ezgit always lists a folder's files first, so -r is just accepted
	fs.Bool("r", false, "accepted for familiarity: folders are always allowed (their files are listed first)")
	typed, code, ok := logParseArgs(fs, args, -1)
	if !ok {
		return code
	}
	root := preflight()
	if *cached {
		showTip(*o, "--cached makes Git stop tracking files but leaves them on your computer: the usual fix for\n"+
			"something that should never have been committed, such as .env, node_modules or build output.\n"+
			"Your next commit records them as deleted, and older commits still contain them.")
	} else {
		showTip(*o, "Removing a file deletes it from your computer and stages that deletion for your next commit,\n"+
			"exactly as if you'd deleted it in Explorer and then staged it. Git refuses when a file has\n"+
			"changes you haven't committed, so until you commit, everything removed can be brought back.")
	}

	if len(typed) == 0 {
		answer, got := prompt("Input the file or folder to remove (from the folder you're in), or 'q' to quit, and press enter")
		answer = strings.TrimSpace(answer)
		if !got || answer == "" || strings.EqualFold(answer, "q") {
			fmt.Println("Quit.")
			return 0
		}
		typed = []string{answer}
	}

	req := rmRequest{cached: *cached, force: force}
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
		// an exact name wins (so "a[1].txt" is just that file); otherwise it's treated as a pattern like "*.log"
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
			req.recursive = true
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

	// the dry run makes Git do all its safety checks without touching anything
	say("DarkGray", "Checking Git is happy to remove them: "+req.shownCommand(true))
	if out, fine := gitInput(root, req.input(), req.args(true)...); !fine {
		return explainRmRefusal(req, out)
	}

	codes := map[string]string{}
	if entries, read := readStatus(root); read {
		for _, e := range entries {
			codes[e.path] = e.code
		}
	}
	title := "These tracked files will be deleted from your computer, and the deletion staged:"
	if req.cached {
		title = "Git will stop tracking these files (they stay on your computer):"
	}
	var rows [][]cell
	alreadyGone, withChanges := 0, 0
	for i, f := range req.files {
		label, color := "Unchanged", "DarkGray"
		if c, changed := codes[f]; changed {
			label, color = describe(c)
			if c[1] == 'D' {
				alreadyGone++
			} else {
				withChanges++
			}
		}
		if i < rmListLimit {
			rows = append(rows, []cell{{label, color}, {filepath.Base(filepath.FromSlash(f)), ""}, {filepath.Dir(filepath.FromSlash(f)), "DarkGray"}})
		}
	}
	fmt.Println()
	table(title, []string{"Status", "File Name", "Path"}, rows, false)
	if len(req.files) > rmListLimit {
		say("DarkGray", fmt.Sprintf("... and %d more (%d files in total).", len(req.files)-rmListLimit, len(req.files)))
	}
	if alreadyGone > 0 && !req.cached {
		say("DarkGray", "Files marked Deleted are already gone from your computer; this just stages their deletion.")
	}
	fmt.Println()

	if req.cached {
		say("Yellow", "Three things to know before you stop tracking files:")
		fmt.Println("  1. When others pull this commit, Git deletes these files from their computers (it records them as deleted).")
		fmt.Println("     Let your team know, so anyone who needs their copy can back it up first.")
		fmt.Println("  2. Older commits still contain them. If one holds a password or key, change that password or key.")
		fmt.Println("  3. Unless .gitignore covers them, they'll show up as untracked and can easily be added again.")
		fmt.Println()
	}

	question := fmt.Sprintf("Remove %d file(s)?", len(req.files))
	if req.cached {
		question = fmt.Sprintf("Stop tracking %d file(s)?", len(req.files))
	}
	if req.force && withChanges > 0 {
		if req.cached {
			say("Yellow", fmt.Sprintf("Warning: --force drops the staged changes in %d file(s). The files on your computer are kept.", withChanges))
		} else {
			say("Yellow", fmt.Sprintf("Warning: --force throws away the uncommitted changes in %d file(s) for good. They can't be brought back.", withChanges))
		}
		answer, got := prompt("Type 'remove' exactly to go ahead, or anything else to cancel, and press enter")
		fmt.Println()
		if !got || !strings.EqualFold(strings.TrimSpace(answer), "remove") {
			fmt.Println("Quit.")
			return 0
		}
	} else if !confirmYes(question) {
		fmt.Println("Quit.")
		return 0
	}

	say("DarkGray", "Removing: "+req.shownCommand(false))
	if out, done := gitInput(root, req.input(), req.args(false)...); !done {
		errBlock("Error: git rm failed. Aborting.")
		for _, line := range nonEmptyLines(out) {
			say("DarkGray", "  "+line)
		}
		return 1
	}

	if req.cached {
		say("Green", fmt.Sprintf("Git no longer tracks %d file(s); they're still on your computer.", len(req.files)))
		if code := offerGitignore(root, req.paths); code != 0 {
			return code
		}
	} else {
		say("Green", fmt.Sprintf("Removed %d file(s) and staged the deletion.", len(req.files)))
	}
	fmt.Print("It's staged, not committed yet. To commit it, run: ")
	say("Magenta", "ezgit commit")
	if hasCommits(root) {
		restore := []string{"restore", "--staged"}
		if !req.cached {
			restore = []string{"restore", "--source=HEAD", "--staged", "--worktree"}
		}
		fmt.Println("Changed your mind? Until you commit, this puts them back as they were in your last commit:")
		say("DarkGray", "  "+displayCommand(append(append(restore, "--"), req.typed...)))
	}
	return 0
}
