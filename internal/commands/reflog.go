// reflog.go - `ezgit reflog`: Git's safety net. Lists everywhere HEAD (or a branch) has been, and
// lets you get back to any of those places.
//
//	ezgit reflog            where HEAD has been: every commit, switch, reset, rebase, merge and pull
//	ezgit reflog feature    where the branch 'feature' has pointed
//	ezgit reflog -n 50      list more entries
//
// Git records each move in a private diary called the reflog and keeps it for about 90 days. So
// commits that seem lost after a reset, rebase or amend are almost always still listed here. Pick one
// to see it, put it on a new branch, or move your current branch back to it.
package commands

import (
	"ezgit/internal/git"
	"ezgit/internal/ui"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// reflogListLimit is how many reflog entries are listed by default.
const reflogListLimit = 30

// ---------- reading the reflog ----------

// reflogEntry is one line of a reflog: a place HEAD (or a branch) pointed, and what moved it there.
type reflogEntry struct {
	hash     string    // full hash of the commit it pointed at
	selector string    // how Git names this position, e.g. "HEAD@{2}" (two moves ago)
	when     time.Time // when it moved there
	action   string    // what moved it, e.g. "commit", "commit (amend)", "reset", "rebase (finish)"
	detail   string    // Git's note about the move, e.g. "moving to HEAD~1"
	subject  string    // the first line of that commit's message
}

// reflogFormat asks for the fields of reflogEntry separated by NUL characters. With --date=unix,
// %gd prints the selector with the time in it ("HEAD@{1700000000}") instead of the position, so
// the position is worked out from the order instead (newest is 0).
const reflogFormat = "%H%x00%gd%x00%gs%x00%s"

// reflogArgs builds the git command that lists the newest count entries of ref's reflog.
// `git log -g` walks the reflog the same way `git reflog` does, but accepts our format.
func reflogArgs(ref string, count int) []string {
	return []string{"log", "-g", "--no-color", "--date=unix", "--format=" + reflogFormat, "-n", strconv.Itoa(count), ref, "--"}
}

// parseReflog reads reflogArgs output for ref, newest first. Lines that don't have every field
// are skipped.
func parseReflog(raw, ref string) []reflogEntry {
	var out []reflogEntry
	for _, line := range strings.Split(raw, "\n") {
		p := strings.Split(strings.TrimRight(line, "\r"), "\x00")
		if len(p) < 4 || p[0] == "" {
			continue
		}
		e := reflogEntry{hash: p[0], selector: fmt.Sprintf("%s@{%d}", ref, len(out)), subject: p[3]}
		// the time is between the braces of e.g. "HEAD@{1700000000}"
		if open := strings.LastIndex(p[1], "@{"); open >= 0 {
			e.when = git.UnixTime(strings.TrimSuffix(p[1][open+2:], "}"))
		}
		// "reset: moving to HEAD~1" -> action "reset", detail "moving to HEAD~1"
		action, detail, _ := strings.Cut(p[2], ": ")
		e.action, e.detail = strings.TrimSpace(action), strings.TrimSpace(detail)
		out = append(out, e)
	}
	return out
}

// readReflog lists the newest count entries of ref's reflog (ref is "HEAD" or a branch name).
// ok is false when git failed, for example because there is no such branch.
func readReflog(root, ref string, count int) (entries []reflogEntry, ok bool) {
	out, ok := git.Git(root, reflogArgs(ref, count)...)
	if !ok {
		return nil, false
	}
	return parseReflog(out, ref), true
}

// reflogWhatHappenedWidth is how wide the "What happened" column is (see RunReflog), repeated here
// so checkoutDescription can keep the destination branch visible instead of truncating it away.
const reflogWhatHappenedWidth = 45

// checkoutDescription describes a branch switch, keeping "to <to>" visible even when the whole
// message would otherwise be cut off mid-way (hiding where the switch actually went to).
func checkoutDescription(from, to string) string {
	full := "Switched from " + from + " to " + to
	if len([]rune(full)) <= reflogWhatHappenedWidth {
		return full
	}
	prefix, suffix := "Switched from ", " to "+to
	if avail := reflogWhatHappenedWidth - len([]rune(prefix)) - len([]rune(suffix)); avail >= 1 {
		return prefix + ui.Truncate(from, avail) + suffix
	}
	// "to <to>" alone doesn't fit either; fall back to a plain truncation of the whole message
	return ui.Truncate(full, reflogWhatHappenedWidth)
}

// describe says in plain words what moved HEAD (or the branch) to this entry.
func (e reflogEntry) describe() string {
	kind, rest, _ := strings.Cut(e.action, " ") // e.g. "merge feature" -> "merge", "feature"
	switch {
	case e.action == "commit":
		return "Committed"
	case e.action == "commit (initial)":
		return "Made the first commit"
	case e.action == "commit (amend)":
		return "Amended (replaced) the last commit"
	case e.action == "commit (merge)":
		return "Committed a merge"
	case kind == "checkout":
		if from, to, ok := strings.Cut(strings.TrimPrefix(e.detail, "moving from "), " to "); ok {
			return checkoutDescription(from, to)
		}
		return "Switched branches"
	case kind == "reset":
		return "Reset to " + strings.TrimPrefix(e.detail, "moving to ")
	case kind == "merge":
		return "Merged " + rest
	case kind == "pull":
		return "Pulled"
	case kind == "rebase":
		switch {
		case strings.Contains(e.action, "(start)"):
			return "Started a rebase"
		case strings.Contains(e.action, "(finish)"):
			return "Finished a rebase"
		case strings.Contains(e.action, "(abort)"):
			return "Cancelled a rebase"
		}
		return "Rebase replayed a commit"
	case kind == "cherry-pick":
		return "Cherry-picked a commit"
	case kind == "revert":
		return "Reverted a commit"
	case kind == "branch":
		return "Created the branch"
	case kind == "clone":
		return "Cloned the repository"
	}
	if e.detail == "" {
		return e.action
	}
	return e.action + ": " + e.detail
}

// commitsOffBranches reports which of hashes no branch, tag, remote branch or HEAD contains any
// more: the commits only the reflog still remembers, which Git will eventually delete.
func commitsOffBranches(root string, hashes []string) (off map[string]bool, ok bool) {
	// "these commits, but --not anything reachable from a ref" lists exactly the forgotten ones
	args := append(append([]string{"rev-list"}, hashes...), "--not", "--all", "--")
	out, ok := git.Git(root, args...)
	if !ok {
		return nil, false
	}
	forgotten := map[string]bool{}
	for _, h := range strings.Fields(out) {
		forgotten[h] = true
	}
	off = map[string]bool{}
	for _, h := range hashes {
		off[h] = forgotten[h]
	}
	return off, true
}

// ---------- acting on an entry ----------

// reflogNewBranch puts a new branch at the entry's commit, so it is safe again (and easy to find).
// Nothing about the current branch changes.
func reflogNewBranch(root string, e reflogEntry) int {
	suggested := "recovered-" + git.ShortHash(e.hash)
	name, got := ui.Prompt(fmt.Sprintf("Input a name for the new branch, [blank] = default: %s, or 'q' to quit, and press enter", suggested))
	name = normalizedBranchName(name)
	switch {
	case !got || strings.EqualFold(name, "q"):
		fmt.Println("Quit. Nothing was changed.")
		fmt.Println()
		return 0
	case name == "":
		name = suggested
	}
	if _, c := git.GitCode(root, "check-ref-format", "--branch", name); c != 0 {
		ui.ErrBlock(fmt.Sprintf("Error: '%s' isn't a valid branch name. Aborting.", name))
		return 1
	}
	if git.RefExists(root, "refs/heads/"+name) {
		ui.ErrBlock(fmt.Sprintf("Error: a branch called '%s' already exists. Choose another name. Aborting.", name))
		return 1
	}
	args := []string{"branch", name, e.hash}
	ui.Say("DarkGray", "Creating the branch: "+ui.DisplayCommand(args))
	if !git.RunGit(root, args...) {
		ui.ErrBlock(fmt.Sprintf("Error: git could not create the branch '%s'. Aborting.", name))
		return 1
	}
	fmt.Println()
	ui.Say("Green", fmt.Sprintf("Created the branch '%s' at %s (%s).", name, git.ShortHash(e.hash), e.subject))
	fmt.Println("Your current branch hasn't changed. To start working on the new one, run:")
	ui.Say("Magenta", "git switch "+name)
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
		ui.Say("Yellow", fmt.Sprintf("%d commit(s) now on %s won't be on it any more. A backup branch keeps them, and they stay in this list too.", lost, current))
	}
	if gained > 0 {
		ui.Say("Gray", fmt.Sprintf("%d commit(s) will come back onto %s.", gained, current))
	}
	if upstream := git.UpstreamOf(root, ""); upstream != "" {
		countRaw, countCode := git.GitCode(root, "rev-list", "--count", e.hash+".."+upstream)
		if count, _ := strconv.Atoi(strings.TrimSpace(countRaw)); countCode == 0 && count > 0 {
			ui.Say("Red", fmt.Sprintf("Warning: %d of the commits leaving %s are already on '%s'. Afterwards your branch and the remote will disagree, and pushing will need --force.", count, current, upstream))
		}
	}
	fmt.Println("Your uncommitted changes are kept. If one of them would be overwritten, Git stops without changing anything.")
	fmt.Println()
	if !confirmYes(fmt.Sprintf("Move %s to %s (%s)?", current, git.ShortHash(e.hash), ui.Truncate(e.subject, 50))) {
		fmt.Println("Quit. Nothing was changed.")
		fmt.Println()
		return 0
	}

	backup, ok := createBackupBranch(root, "HEAD")
	if !ok {
		ui.ErrBlock("Error: could not create a backup branch, so nothing was moved. Aborting.")
		return 1
	}
	args := []string{"reset", "--keep", e.hash}
	ui.Say("DarkGray", "Moving "+current+": "+ui.DisplayCommand(args))
	if !git.RunGit(root, args...) {
		ui.ErrBlock(fmt.Sprintf("Error: Git refused to move %s (its message above says why), so nothing was changed.", current))
		fmt.Println("This usually means an uncommitted change would be overwritten. Commit it (ezgit commit) or put it aside (ezgit stash), then try again.")
		fmt.Printf("The backup branch '%s' isn't needed; delete it with: git branch -D %s\n", backup, backup)
		fmt.Println()
		return 1
	}
	fmt.Println()
	ui.Say("Green", fmt.Sprintf("%s is now at %s (%s).", current, git.ShortHash(e.hash), e.subject))
	fmt.Printf("Where it was before is saved as the branch '%s' (and in this list), so you can always go back.\n", backup)
	fmt.Println()
	return 0
}

// ---------- the command ----------

// RunReflog lists where HEAD (or a branch) has been and lets the person look at, recover, or
// return to one of those places. Returns the exit code.
func RunReflog(args []string) int {
	fs, o := flagsFor("reflog", "[branch]")
	limit := fs.Int("n", reflogListLimit, "how many entries to list")
	pos, code, ok := logParseArgs(fs, args, 1)
	if !ok {
		return code
	}
	if *limit < 1 {
		return usageError(*o, "-n must be at least 1")
	}

	root := preflight()
	showTip(*o, "The reflog is Git's safety net: a private diary of everywhere HEAD (where you are) has been, kept for about 90 days.\n"+
		"Commits that seem lost after a reset, rebase or amend are almost always still listed here.")

	// 1. whose history: HEAD, or a branch that was named
	head := git.ReadHead(root)
	if head.Unborn {
		ui.ErrBlock("Error: this branch has no commits yet, so there is no history to look back through.")
		return 1
	}
	ref, title := "HEAD", "Everywhere HEAD has been, newest first:"
	if len(pos) > 0 {
		ref = strings.TrimSpace(pos[0])
		title = fmt.Sprintf("Everywhere '%s' has pointed, newest first:", ref)
		if !git.RefExists(root, ref) {
			ui.ErrBlock(fmt.Sprintf("Error: there is no branch called '%s'. Check the name (ezgit switch lists your branches). Aborting.", ref))
			return 1
		}
	}

	// 2. read it, and find which commits no branch has any more
	ui.Say("DarkGray", "Reading the reflog: "+ui.DisplayCommand(reflogArgs(ref, *limit)))
	entries, ok := readReflog(root, ref, *limit)
	if !ok {
		ui.ErrBlock(fmt.Sprintf("Error: could not read the reflog for '%s'. Aborting.", ref))
		return 1
	}
	if len(entries) == 0 {
		fmt.Println()
		ui.Say("Yellow", fmt.Sprintf("Git has no record of where '%s' has been (its reflog is empty or switched off).", ref))
		fmt.Println()
		return 0
	}
	var hashes []string
	for _, e := range entries {
		hashes = append(hashes, e.hash)
	}
	off, _ := commitsOffBranches(root, hashes) // a nil map just means nothing gets the note

	// 3. list them
	rows := make([][]ui.Cell, len(entries))
	lostCount := 0
	for i, e := range entries {
		note, color := "", ""
		switch {
		case e.hash == head.Hash:
			note, color = "where you are now", "Cyan"
		case off[e.hash]:
			note, color = "not on any branch", "Yellow"
			lostCount++
		}
		rows[i] = []ui.Cell{
			{ui.Elapsed(e.when), "DarkGray"},
			{git.ShortHash(e.hash), color},
			{ui.Truncate(e.describe(), reflogWhatHappenedWidth), ""},
			{ui.Truncate(e.subject, 50), color},
			{note, color},
		}
	}
	ui.Table(title, []string{"When", "Hash", "What happened", "Commit message", "Note"}, rows, true)
	if lostCount > 0 {
		ui.Say("Yellow", fmt.Sprintf("%d of these aren't on any branch any more, so `ezgit log` won't show them. Pick one to get it back.", lostCount))
	}

	// 4. pick one, then choose what to do with it
	line, got := ui.Prompt("Input an ID to look at or recover, or press enter to quit")
	answer := strings.TrimSpace(line)
	if !got || answer == "" || strings.EqualFold(answer, "q") {
		fmt.Println("Quit.")
		fmt.Println()
		return 0
	}
	index, reason, valid := ui.ParsePickerIndex(answer, -1, len(entries))
	if !valid {
		ui.ErrBlock("Error: " + reason + ". Aborting.")
		return 1
	}
	chosen := entries[index]
	current := head.Branch
	if current == "" {
		current = "HEAD (detached)"
	}
	// gained: commits at the entry that aren't where you are; lost: the other way round
	gained, lost, _ := git.AheadBehind(root, chosen.hash, "HEAD")
	here := chosen.hash == head.Hash

	for {
		fmt.Println()
		ui.Say("Cyan", fmt.Sprintf("%s: %s (%s)", chosen.selector, git.ShortHash(chosen.hash), chosen.subject))
		fmt.Printf("%s, %s.\n", chosen.describe(), ui.Elapsed(chosen.when))
		if here {
			fmt.Println("This is where you are now.")
		} else {
			fmt.Printf("Compared with where you are now, it has %d commit(s) you don't, and you have %d it doesn't.\n", gained, lost)
		}
		fmt.Println("  d = show this commit and its changes")
		fmt.Println("  b = put a new branch here (safe: your current branch doesn't change)")
		if !here {
			fmt.Printf("  r = move %s back to here (a backup branch of where it is now is made first)\n", current)
		}
		choice, got := ui.Prompt("Input an option, or 'q' to quit, and press enter")
		choice = strings.ToLower(strings.TrimSpace(choice))
		switch {
		case !got || choice == "q" || choice == "":
			fmt.Println("Quit. Nothing was changed.")
			fmt.Println()
			return 0
		case choice == "d":
			if !showCommit(root, chosen.hash) {
				return 1
			}
		case choice == "b":
			return reflogNewBranch(root, chosen)
		case choice == "r" && !here:
			return reflogMoveBranch(root, current, chosen, gained, lost)
		default:
			ui.ErrBlock(fmt.Sprintf("Error: Invalid input '%s'. Aborting.", choice))
			return 1
		}
	}
}
