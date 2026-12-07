// cherrypick.go - `ezgit cherry-pick`: copy commits from another branch onto the one you're on.
//
//	ezgit cherry-pick                 choose a branch, then choose which of its commits to copy
//	ezgit cherry-pick --from feature  choose from the commits on feature that your branch doesn't have
//	ezgit cherry-pick 1a2b3c4 5d6e7f  copy those commits, in that order
//	ezgit cherry-pick main..feature   copy every commit in a range, oldest first
//	ezgit cherry-pick --continue      carry on once conflicts are resolved and staged
//	ezgit cherry-pick --skip          leave out the commit it stopped on and carry on with the rest
//	ezgit cherry-pick --abort         cancel, putting everything back as it was before
//
// Each copy is a new commit with the same changes and message but a new hash; the originals stay
// where they were. Reading a cherry-pick that stopped part-way lives in gitstate.go (readRepoState,
// sequenceProgress) and conflict advice in conflicts.go.
package commands

import (
	"ezgit/internal/git"
	"ezgit/internal/ui"
	"fmt"
	"strconv"
	"strings"
)

// cherryPickListLimit is how many of a branch's newest commits the picker lists by default.
const cherryPickListLimit = 30

// cherryPickPreviewLimit is how many of the chosen commits the preview lists before summarising.
const cherryPickPreviewLimit = 20

// cherryPickRequest describes one `git cherry-pick`.
type cherryPickRequest struct {
	commits      []string // the commits (or ranges like "a..b") to copy, oldest first
	noCommit     bool     // apply the changes but don't commit, so they can be edited or combined
	mainline     int      // to copy a merge commit, which parent counts as "before" it (1 = first); 0 = not a merge
	recordOrigin bool     // add "(cherry picked from commit ...)" to each new commit message (-x)
}

// problem explains why the request can't run, or returns "" when it is fine.
func (c cherryPickRequest) problem() string {
	switch {
	case len(c.commits) == 0:
		return "choose at least one commit to cherry-pick"
	case c.mainline < 0:
		return "the mainline parent number must be 1 or more"
	}
	return ""
}

// args builds the git command for the request, e.g. ["cherry-pick", "-x", "1a2b3c4"].
func (c cherryPickRequest) args() []string {
	args := []string{"cherry-pick"}
	if c.recordOrigin {
		args = append(args, "-x")
	}
	if c.noCommit {
		args = append(args, "--no-commit")
	}
	if c.mainline > 0 {
		args = append(args, "-m", strconv.Itoa(c.mainline))
	}
	return append(args, c.commits...)
}

// cherryCommit is one line of `git cherry -v`: a commit on another branch, and whether an
// equivalent change is already on yours (compared by content, so a copy with a new hash counts).
type cherryCommit struct {
	hash, subject string
	applied       bool // "-" in git's output: the same change is already on your branch
}

// parseGitCherry reads `git cherry -v` output, one "+ <hash> <subject>" or "- <hash> <subject>"
// per line. Lines in any other shape are skipped.
func parseGitCherry(raw string) []cherryCommit {
	var out []cherryCommit
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		sign, rest, ok := strings.Cut(line, " ")
		if !ok || (sign != "+" && sign != "-") {
			continue
		}
		hash, subject, _ := strings.Cut(strings.TrimSpace(rest), " ")
		out = append(out, cherryCommit{hash: hash, subject: strings.TrimSpace(subject), applied: sign == "-"})
	}
	return out
}

// listCherries lists the commits on head that aren't on upstream, oldest first, marking the
// ones whose change upstream already has. ok is false when git failed (e.g. a name doesn't exist).
func listCherries(root, upstream, head string) (commits []cherryCommit, ok bool) {
	out, ok := git.Git(root, "cherry", "-v", upstream, head)
	if !ok {
		return nil, false
	}
	return parseGitCherry(out), true
}

// pickTarget is one commit a cherry-pick will copy.
type pickTarget struct {
	hash    string
	parents int // how many parents it has: 2 or more means it is a merge commit
}

// isMerge reports whether the commit joins two or more lines of history.
func (p pickTarget) isMerge() bool { return p.parents > 1 }

// parseRevListParents reads `git rev-list --parents` output: each line is a commit's full hash
// followed by the hashes of its parents.
func parseRevListParents(raw string) []pickTarget {
	var out []pickTarget
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		out = append(out, pickTarget{hash: fields[0], parents: len(fields) - 1})
	}
	return out
}

// resolveCherryPicks expands the commits and ranges given to cherry-pick into the commits Git will
// copy, in the order it will copy them: named commits in the order given, or, when a range such as
// "main..feature" is involved, every commit it covers, oldest first. ok is false when a name isn't
// a commit Git knows.
func resolveCherryPicks(root string, specs []string) (targets []pickTarget, ok bool) {
	args := []string{"rev-list", "--parents", "--no-walk=unsorted"}
	for _, s := range specs {
		if strings.Contains(s, "..") || strings.HasPrefix(s, "^") {
			args = []string{"rev-list", "--parents", "--reverse"}
			break
		}
	}
	// the final "--" tells git these are all commits, even if one looks like a file name
	out, ok := git.Git(root, append(append(args, specs...), "--")...)
	if !ok {
		return nil, false
	}
	return parseRevListParents(out), true
}

// ---------- choosing commits from a branch ----------

// chooseCherries lists the commits on a branch (from, or one chosen from a list when from is
// empty) that the current branch doesn't have, and lets the person choose which to copy. It
// returns their full hashes, oldest first, or ok=false with an exit code when there is nothing to do.
func chooseCherries(root, into, from string, limit int) (hashes []string, code int, ok bool) {
	if from == "" {
		ref, code, picked := pickOtherBranch(root, "Branches you can copy commits from:", "There are no other branches to cherry-pick from.")
		if !picked {
			return nil, code, false
		}
		from = ref
	} else {
		remotes, _ := git.ListRemotes(root)
		resolved, found := resolveMergeTarget(root, from, remotes, false)
		if !found {
			ui.ErrBlock(fmt.Sprintf("Error: could not find a branch called '%s'. Check the name (ezgit switch lists your branches). Aborting.", from))
			return nil, 1, false
		}
		from = resolved
	}

	ui.Say("DarkGray", fmt.Sprintf("Finding the commits on %s that %s doesn't have: git cherry -v HEAD %s", from, into, from))
	cherries, listed := listCherries(root, "HEAD", from)
	if !listed {
		ui.ErrBlock(fmt.Sprintf("Error: could not compare %s with %s. Aborting.", into, from))
		return nil, 1, false
	}
	available := 0
	for _, c := range cherries {
		if !c.applied {
			available++
		}
	}
	if available == 0 {
		fmt.Println()
		ui.Say("Green", fmt.Sprintf("Nothing to cherry-pick: every commit on %s is already on %s.", from, into))
		fmt.Println()
		return nil, 0, false
	}

	// list the newest `limit` of them, still oldest first, which is the order they'd be copied in
	skipped := max(0, len(cherries)-limit)
	shown := cherries[skipped:]
	rows := make([][]ui.Cell, len(shown))
	for i, c := range shown {
		color, note := "", ""
		if c.applied {
			// git cherry compares the changes themselves, so this also catches earlier copies
			color, note = "DarkGray", "already on "+into
		}
		rows[i] = []ui.Cell{{git.ShortHash(c.hash), color}, {ui.Truncate(c.subject, 70), color}, {note, "DarkGray"}}
	}
	ui.Table(fmt.Sprintf("Commits on %s that %s doesn't have, oldest first:", from, into), []string{"Hash", "Message", "Note"}, rows, true)
	if skipped > 0 {
		ui.Say("DarkGray", fmt.Sprintf("(%d older commit(s) aren't listed; use -n to list more.)", skipped))
	}

	line, got := ui.Prompt("Input the IDs of the commits to copy (e.g. 2 or 1-3 5), 'a' for all of them, or 'q' to quit, and press enter")
	answer := strings.TrimSpace(line)
	if !got || strings.EqualFold(answer, "q") {
		fmt.Println("Quit. Nothing was copied.")
		fmt.Println()
		return nil, 0, false
	}
	all := strings.EqualFold(answer, "a")
	ids, reason := ui.ResolveSelection(expandAllSelection(answer, len(shown)), len(shown))
	if reason != "" {
		ui.ErrBlock("Error: " + reason + " Aborting.")
		return nil, 1, false
	}
	for _, id := range ids {
		c := shown[id-1]
		if c.applied {
			if all {
				continue // 'a' means every commit that isn't already there
			}
			ui.ErrBlock(fmt.Sprintf("Error: ID %d (%s) is already on %s, so copying it would change nothing. Leave it out. Aborting.", id, git.ShortHash(c.hash), into))
			return nil, 1, false
		}
		hashes = append(hashes, c.hash)
	}
	if len(hashes) == 0 {
		ui.ErrBlock("Error: no commits were chosen. Aborting.")
		return nil, 1, false
	}
	fmt.Println()
	return hashes, 0, true
}

// ---------- copying commits ----------

// cherryPick is `ezgit cherry-pick [commit...]`: it works out which commits to copy (asking when
// none were named), previews them, checks it is safe, asks for confirmation, then copies them and
// explains what to do if it stops on a conflict. Returns an exit code.
func cherryPick(o options, root string, req cherryPickRequest, from string, limit int) int {
	showTip(o, "Cherry-picking copies commits from another branch onto the one you're on.\n"+
		"Each copy is a new commit with the same changes and message (but a new hash); the originals stay where they are.")

	// 1. there must be a commit to copy onto, and no other operation half-finished
	head := git.ReadHead(root)
	if head.Unborn {
		ui.ErrBlock("Error: this branch has no commits yet, so there is nothing to copy onto. Make a first commit, then try again.")
		return 1
	}
	if !refuseDuringOperation(root, "starting a cherry-pick") {
		return 1
	}
	into := head.Branch
	if into == "" {
		into = "HEAD (detached)"
	}

	// 2. which commits? the ones named, or chosen from a branch
	if len(req.commits) == 0 {
		hashes, code, ok := chooseCherries(root, into, from, limit)
		if !ok {
			return code
		}
		req.commits = hashes
	}
	if p := req.problem(); p != "" {
		return usageError(o, p)
	}
	targets, ok := resolveCherryPicks(root, req.commits)
	if !ok {
		ui.ErrBlock(fmt.Sprintf("Error: could not find the commit(s) '%s'. Check the hashes or branch names (ezgit log shows them). Aborting.", strings.Join(req.commits, " ")))
		return 1
	}
	if len(targets) == 0 {
		fmt.Println()
		ui.Say("Green", "Nothing to cherry-pick: that range has no commits in it.")
		fmt.Println()
		return 0
	}
	if req.mainline == 0 {
		for _, t := range targets {
			if t.isMerge() {
				ui.ErrBlock(fmt.Sprintf("Error: %s is a merge commit, which joins two lines of history, so Git needs to know which side counts as 'before'.\n"+
					"To copy the changes the merge brought in, run this again with --mainline 1 (compare it with its first parent: the branch it was merged into). Aborting.", git.ShortHash(t.hash)))
				return 1
			}
		}
	}

	// 3. preview what will be copied
	shown := min(len(targets), cherryPickPreviewLimit)
	hashes := make([]string, shown)
	for i, t := range targets[:shown] {
		hashes[i] = t.hash
	}
	if !previewCommitList(root, shown, len(targets), "--no-walk=unsorted "+strings.Join(hashes, " "), fmt.Sprintf("Commits that will be copied onto %s (%d):", into, len(targets))) {
		return 1
	}

	// 4. uncommitted changes could get mixed up with the copies, so they must be put aside first
	dirty, ok := git.ReadStatus(root)
	if !ok {
		ui.ErrBlock("Error: failed to read git status. Aborting.")
		return 1
	}
	tracked := 0
	for _, e := range dirty {
		if e.Code != "??" {
			tracked++
		}
	}
	if tracked > 0 {
		fmt.Println()
		ui.Say("Yellow", fmt.Sprintf("Cherry-pick blocked: you have uncommitted changes in %d file(s).", tracked))
		fmt.Println("Commit them (ezgit commit) or put them aside (ezgit stash), so they can't get mixed up with the copied commits, then run this again.")
		fmt.Println()
		return 1
	}

	// 5. explain, confirm, copy
	fmt.Println()
	switch {
	case req.noCommit:
		ui.Say("Gray", fmt.Sprintf("--no-commit: the changes will be applied to %s and staged, but not committed, so you can edit or combine them first.", into))
	default:
		ui.Say("Gray", fmt.Sprintf("Each commit will be copied onto %s as a new commit with the same changes and message.", into))
	}
	if req.recordOrigin {
		ui.Say("Gray", "-x: each copy's message will end with \"(cherry picked from commit ...)\" naming the original.")
	}
	fmt.Println()
	if !confirmYes(fmt.Sprintf("Copy %d commit(s) onto %s?", len(targets), into)) {
		fmt.Println("Quit. Nothing was copied.")
		fmt.Println()
		return 0
	}
	args := req.args()
	ui.Say("DarkGray", "Cherry-picking: "+ui.DisplayCommand(args))
	if !git.RunGit(root, args...) {
		return explainCherryPickStop(root)
	}

	fmt.Println()
	if req.noCommit {
		ui.Say("Green", fmt.Sprintf("Applied the changes from %d commit(s) to %s, without committing them.", len(targets), into))
		fmt.Println("Review them (ezgit diff), then commit them by running:")
		ui.Say("Magenta", "ezgit commit")
		fmt.Println("Or throw them away by running:")
		ui.Say("Magenta", "git reset --merge")
		fmt.Println()
		return 0
	}
	ui.Say("Green", fmt.Sprintf("Copied %d commit(s) onto %s.", len(targets), into))
	fmt.Println()
	if !previewCommitList(root, min(len(targets), cherryPickPreviewLimit), len(targets), "", fmt.Sprintf("Commits on %s now, newest first (%d):", into, len(targets))) {
		return 1
	}
	fmt.Println()
	return 0
}

// explainCherryPickStop explains why a cherry-pick didn't finish, after Git has printed its own
// message: conflicts to resolve, a copy that ended up empty, or a cherry-pick that couldn't start.
// It always returns exit code 1.
func explainCherryPickStop(root string) int {
	state, _ := git.ReadRepoState(root)
	op := state.Operation()
	if op != git.OpCherryPick {
		// --no-commit records no cherry-pick in progress, so its conflicts are explained like a
		// squash merge's: fix them, then commit (or reset).
		op = git.OpNone
	}
	if showConflicts(root, op, "") {
		return 1
	}
	if op == git.OpNone {
		ui.ErrBlock("Error: Git could not carry out the cherry-pick (its message above says why).")
		return 1
	}
	// stopped with nothing to resolve: usually a commit whose changes are already on this branch
	fmt.Println()
	ui.Say("Yellow", "The cherry-pick stopped part-way (Git's message above says why).")
	fmt.Println("If the commit it stopped on has nothing left to copy, leave it out and carry on with the rest by running:")
	ui.Say("Magenta", stepHint(git.OpCherryPick, git.StepSkip))
	fmt.Println("Once you've sorted it out yourself, carry on by running:")
	ui.Say("Magenta", stepHint(git.OpCherryPick, git.StepContinue))
	fmt.Println("Or cancel the whole cherry-pick, putting everything back as it was, by running:")
	ui.Say("Magenta", stepHint(git.OpCherryPick, git.StepAbort))
	fmt.Println()
	return 1
}

// ---------- carrying on, skipping or cancelling ----------

// cherryPickInProgress reports whether a cherry-pick is part-way through, printing why not if it
// isn't. doing describes the step that needs one, e.g. "continue".
func cherryPickInProgress(root, doing string) bool {
	state, ok := git.ReadRepoState(root)
	if !ok {
		ui.ErrBlock("Error: could not read the repository state. Aborting.")
		return false
	}
	if state.Operation() != git.OpCherryPick {
		fmt.Println()
		ui.Say("Yellow", fmt.Sprintf("There is no cherry-pick in progress, so there is nothing to %s.", doing))
		fmt.Println()
		return false
	}
	return true
}

// runCherryPickStep runs one of the --continue/--skip steps, then reports where things stand: done,
// or stopped again on a later commit.
func runCherryPickStep(root, purpose string, args []string) int {
	fmt.Println()
	ui.Say("DarkGray", purpose+": "+ui.DisplayCommand(args))
	if !git.RunGit(root, args...) {
		return explainCherryPickStop(root)
	}
	if state, _ := git.ReadRepoState(root); state.Operation() == git.OpCherryPick {
		// Git can stop between commits without failing, e.g. when it needs a message checked
		return explainCherryPickStop(root)
	}
	fmt.Println()
	ui.Say("Green", "Cherry-pick complete.")
	fmt.Println()
	return 0
}

// continueCherryPick is `ezgit cherry-pick --continue`: once every conflict is resolved and staged,
// it commits the copy and carries on with any commits still waiting.
func continueCherryPick(root string) int {
	if !cherryPickInProgress(root, "continue") || !readyToContinue(root, git.OpCherryPick) {
		return 1
	}
	return runCherryPickStep(root, "Carrying on with the cherry-pick", git.OpCherryPick.Args(git.StepContinue))
}

// skipCherryPick is `ezgit cherry-pick --skip`: it leaves out the commit the cherry-pick stopped on
// (throwing away any changes made to resolve it) and carries on with the rest.
func skipCherryPick(root string) int {
	if !cherryPickInProgress(root, "skip") {
		return 1
	}
	return runCherryPickStep(root, "Skipping the commit it stopped on", git.OpCherryPick.Args(git.StepSkip))
}

// abortCherryPick is `ezgit cherry-pick --abort`: it cancels the cherry-pick, putting the branch
// back to how it was before it started (commits already copied in this cherry-pick are removed too).
func abortCherryPick(root string) int {
	if !cherryPickInProgress(root, "abort") {
		return 1
	}
	args := git.OpCherryPick.Args(git.StepAbort)
	fmt.Println()
	ui.Say("DarkGray", "Cancelling the cherry-pick: "+ui.DisplayCommand(args))
	if !git.RunGit(root, args...) {
		ui.ErrBlock("Error: git could not abort the cherry-pick. Aborting.")
		return 1
	}
	ui.Say("Green", "Cherry-pick cancelled. Your branch is back to how it was before it started.")
	fmt.Println()
	return 0
}

// runCherryPick parses the options and chooses between copying commits and carrying on,
// skipping or cancelling a cherry-pick in progress. Returns the exit code.
func RunCherryPick(args []string) int {
	fs, o := flagsFor("cherry-pick", "[commit...]")
	from := fs.String("from", "", "choose from the commits on this branch that yours doesn't have")
	limit := fs.Int("n", cherryPickListLimit, "how many of the branch's newest commits to list")
	recordOrigin := fs.Bool("x", false, "end each copy's message with \"(cherry picked from commit ...)\"")
	noCommit := fs.Bool("no-commit", false, "apply the changes but don't commit them, so you can edit or combine them first")
	mainline := fs.Int("mainline", 0, "to copy a merge commit, which of its parents counts as 'before' (usually 1)")
	cont := fs.Bool("continue", false, "carry on once every conflict is resolved and staged")
	skip := fs.Bool("skip", false, "leave out the commit the cherry-pick stopped on and carry on with the rest")
	abort := fs.Bool("abort", false, "cancel the cherry-pick and put everything back as it was before it")
	// -1: any number of commits can be named, and flags can come before or after them
	pos, code, ok := logParseArgs(fs, args, -1)
	if !ok {
		return code
	}

	steps := 0
	for _, picked := range []bool{*cont, *skip, *abort} {
		if picked {
			steps++
		}
	}
	switch {
	case steps > 1:
		return usageError(*o, "use only one of --continue, --skip and --abort")
	case steps == 1 && (len(pos) > 0 || *from != "" || *recordOrigin || *noCommit || *mainline != 0):
		return usageError(*o, "--continue, --skip and --abort don't take commits or other options")
	case len(pos) > 0 && *from != "":
		return usageError(*o, "name the commits to copy, or use --from to choose them from a branch, not both")
	case *limit < 1:
		return usageError(*o, "-n must be at least 1")
	case *mainline < 0:
		return usageError(*o, "--mainline must be 1 or more")
	}

	root := preflight()
	switch {
	case *cont:
		return continueCherryPick(root)
	case *skip:
		return skipCherryPick(root)
	case *abort:
		return abortCherryPick(root)
	}
	req := cherryPickRequest{commits: pos, noCommit: *noCommit, mainline: *mainline, recordOrigin: *recordOrigin}
	return cherryPick(*o, root, req, strings.TrimSpace(*from), *limit)
}
