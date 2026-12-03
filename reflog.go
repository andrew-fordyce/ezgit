// reflog.go - `ezgit reflog`: Git's safety net. Lists everywhere HEAD (or a branch) has been, and
// lets you get back to any of those places.
package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const reflogListLimit = 30

type reflogEntry struct {
	hash     string
	selector string
	when     time.Time
	action   string
	detail   string
	subject  string
}

const reflogFormat = "%H%x00%gd%x00%gs%x00%s"

func reflogArgs(ref string, count int) []string {
	// build ["log", "-g", "--no-color", "--date=unix", "--format=" + reflogFormat, "-n", count, ref, "--"].
	return nil
}

func parseReflog(raw, ref string) []reflogEntry {
	// split lines on '\n' (trim '\r') and '\x00'; skip short/empty hash lines;
	// populate selector ("<ref>@{<i>}"), unixTime from "%gd", and split action/detail on ": ".
	return nil
}

func readReflog(root, ref string, count int) (entries []reflogEntry, ok bool) {
	// run reflogArgs via git(root, ...) and pass output to parseReflog.
	return nil, false
}

func (e reflogEntry) describe() string {
	// map action/kind ("commit", "checkout", "reset", "merge", "pull", "rebase", etc.) to plain text.
	return e.action
}

func commitsOffBranches(root string, hashes []string) (off map[string]bool, ok bool) {
	// run rev-list <hashes...> --not --all -- and mark hashes not reachable from any ref.
	return nil, false
}

// ---------- acting on an entry ----------

// reflogNewBranch puts a new branch at the entry's commit, so it is safe again (and easy to find).
// Nothing about the current branch changes.
func reflogNewBranch(root string, e reflogEntry) int {
	suggested := "recovered-" + shortHash(e.hash)
	name, got := prompt(fmt.Sprintf("Input a name for the new branch, [blank] = default: %s, or 'q' to quit, and press enter", suggested))
	name = normalizedBranchName(name)
	switch {
	case !got || strings.EqualFold(name, "q"):
		fmt.Println("Quit. Nothing was changed.")
		fmt.Println()
		return 0
	case name == "":
		name = suggested
	}
	if _, c := gitCode(root, "check-ref-format", "--branch", name); c != 0 {
		errBlock(fmt.Sprintf("Error: '%s' isn't a valid branch name. Aborting.", name))
		return 1
	}
	if refExists(root, "refs/heads/"+name) {
		errBlock(fmt.Sprintf("Error: a branch called '%s' already exists. Choose another name. Aborting.", name))
		return 1
	}
	args := []string{"branch", name, e.hash}
	say("DarkGray", "Creating the branch: "+displayCommand(args))
	if !runGit(root, args...) {
		errBlock(fmt.Sprintf("Error: git could not create the branch '%s'. Aborting.", name))
		return 1
	}
	fmt.Println()
	say("Green", fmt.Sprintf("Created the branch '%s' at %s (%s).", name, shortHash(e.hash), e.subject))
	fmt.Println("Your current branch hasn't changed. To start working on the new one, run:")
	say("Magenta", "git switch "+name)
	fmt.Println()
	return 0
}

// reflogMoveBranch moves the current branch (or a detached HEAD) to the entry's commit with
// `git reset --keep`, after making a backup branch of where it is now. --keep leaves uncommitted
// changes alone, and refuses (changing nothing) if one of them would be overwritten.
func reflogMoveBranch(root, current string, e reflogEntry, gained, lost int) int {
	if !refuseDuringOperation(root, "moving the branch") {
		return 1
	}
	fmt.Println()
	if lost > 0 {
		say("Yellow", fmt.Sprintf("%d commit(s) now on %s won't be on it any more. A backup branch keeps them, and they stay in this list too.", lost, current))
	}
	if gained > 0 {
		say("Gray", fmt.Sprintf("%d commit(s) will come back onto %s.", gained, current))
	}
	if upstream := upstreamOf(root, ""); upstream != "" {
		countRaw, countCode := gitCode(root, "rev-list", "--count", e.hash+".."+upstream)
		if count, _ := strconv.Atoi(strings.TrimSpace(countRaw)); countCode == 0 && count > 0 {
			say("Red", fmt.Sprintf("Warning: %d of the commits leaving %s are already on '%s'. Afterwards your branch and the remote will disagree, and pushing will need --force.", count, current, upstream))
		}
	}
	fmt.Println("Your uncommitted changes are kept. If one of them would be overwritten, Git stops without changing anything.")
	fmt.Println()
	if !confirmYes(fmt.Sprintf("Move %s to %s (%s)?", current, shortHash(e.hash), truncate(e.subject, 50))) {
		fmt.Println("Quit. Nothing was changed.")
		fmt.Println()
		return 0
	}

	backup, ok := createBackupBranch(root, "HEAD")
	if !ok {
		errBlock("Error: could not create a backup branch, so nothing was moved. Aborting.")
		return 1
	}
	args := []string{"reset", "--keep", e.hash}
	say("DarkGray", "Moving "+current+": "+displayCommand(args))
	if !runGit(root, args...) {
		errBlock(fmt.Sprintf("Error: Git refused to move %s (its message above says why), so nothing was changed.", current))
		fmt.Println("This usually means an uncommitted change would be overwritten. Commit it (ezgit commit) or put it aside (ezgit stash), then try again.")
		fmt.Printf("The backup branch '%s' isn't needed; delete it with: git branch -D %s\n", backup, backup)
		fmt.Println()
		return 1
	}
	fmt.Println()
	say("Green", fmt.Sprintf("%s is now at %s (%s).", current, shortHash(e.hash), e.subject))
	fmt.Printf("Where it was before is saved as the branch '%s' (and in this list), so you can always go back.\n", backup)
	fmt.Println()
	return 0
}

// ---------- the command ----------

func runReflog(args []string) int {
	fs, o := flagsFor("reflog", "[branch]")
	limit := fs.Int("n", reflogListLimit, "how many entries to list")
	pos, code, ok := logParseArgs(fs, args, 1)
	if !ok {
		return code
	}
	if *limit < 1 {
		return usageError("-n must be at least 1")
	}

	root := preflight()
	showTip(*o, "The reflog is Git's safety net: a private diary of everywhere HEAD (where you are) has been, kept for about 90 days.\n"+
		"Commits that seem lost after a reset, rebase or amend are almost always still listed here.")

	// 1: check head.unborn; resolve target ref ("HEAD" or named branch via refExists).
	// 2: readReflog(root, ref, *limit) and commitsOffBranches(root, hashes).
	// 3: build summary table marking current HEAD and orphaned commits, then prompt for entry ID.
	// 4: inspect aheadBehind(root, chosen.hash, "HEAD") and loop on d (showCommit), b (new branch), r (move branch).
	_ = fmt.Sprint
	_ = strconv.Itoa
	_ = strings.TrimSpace
	_ = time.Now
	return 0
}
