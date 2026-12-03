// cherrypick.go - `ezgit cherry-pick`: copy commits from another branch onto the one you're on.
package main

import (
	"fmt"
	"strconv"
	"strings"
)

// cherryPickPreviewLimit is how many of the chosen commits the preview lists before summarising.
const cherryPickPreviewLimit = 20

// cherryPickRequest describes one `git cherry-pick`.
type cherryPickRequest struct {
	commits      []string // the commits (or ranges like "a..b") to copy, oldest first
	noCommit     bool     // apply the changes but don't commit, so they can be edited or combined
	mainline     int      // to copy a merge commit, which parent counts as "before" it (1 = first); 0 = not a merge
	recordOrigin bool     // add "(cherry picked from commit ...)" to each new commit message (-x)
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

// resolveCherryPicks expands the commits and ranges given into the commits Git will copy, in the
// order it will copy them: named commits in the order given, or, when a range such as
// "main..feature" is involved, every commit it covers, oldest first. ok is false when a name
// isn't a commit Git knows.
func resolveCherryPicks(root string, specs []string) (targets []pickTarget, ok bool) {
	args := []string{"rev-list", "--parents", "--no-walk=unsorted"}
	for _, s := range specs {
		if strings.Contains(s, "..") || strings.HasPrefix(s, "^") {
			args = []string{"rev-list", "--parents", "--reverse"}
			break
		}
	}
	// the final "--" tells git these are all commits, even if one looks like a file name
	out, ok := git(root, append(append(args, specs...), "--")...)
	if !ok {
		return nil, false
	}
	return parseRevListParents(out), true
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
// Options come first, then the commits.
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

// cherryPickInProgress reports whether a cherry-pick is part-way through, printing why not if it
// isn't. doing describes the step that needs one, e.g. "continue".
func cherryPickInProgress(root, doing string) bool {
	state, ok := readRepoState(root)
	if !ok {
		errBlock("Error: could not read the repository state. Aborting.")
		return false
	}
	if state.operation() != opCherryPick {
		fmt.Println()
		say("Yellow", fmt.Sprintf("There is no cherry-pick in progress, so there is nothing to %s.", doing))
		fmt.Println()
		return false
	}
	return true
}

// runCherryPickStep runs a --continue or --skip step, then reports where things stand: done,
// or stopped again on a later commit.
func runCherryPickStep(root, purpose string, args []string) int {
	fmt.Println()
	say("DarkGray", purpose+": "+displayCommand(args))
	if !runGit(root, args...) {
		return explainCherryPickStop(root)
	}
	if state, _ := readRepoState(root); state.operation() == opCherryPick {
		// Git can stop between commits without failing, e.g. when it needs a message checked
		return explainCherryPickStop(root)
	}
	fmt.Println()
	say("Green", "Cherry-pick complete.")
	fmt.Println()
	return 0
}

func continueCherryPick(root string) int {
	if !cherryPickInProgress(root, "continue") || !readyToContinue(root, opCherryPick) {
		return 1
	}
	return runCherryPickStep(root, "Carrying on with the cherry-pick", opCherryPick.steps().continueArgs)
}

func skipCherryPick(root string) int {
	if !cherryPickInProgress(root, "skip") {
		return 1
	}
	return runCherryPickStep(root, "Skipping the commit it stopped on", opCherryPick.steps().skipArgs)
}

func abortCherryPick(root string) int {
	if !cherryPickInProgress(root, "abort") {
		return 1
	}
	args := opCherryPick.steps().abortArgs
	fmt.Println()
	say("DarkGray", "Cancelling the cherry-pick: "+displayCommand(args))
	if !runGit(root, args...) {
		errBlock("Error: git could not abort the cherry-pick. Aborting.")
		return 1
	}
	say("Green", "Cherry-pick cancelled. Your branch is back to how it was before it started.")
	fmt.Println()
	return 0
}

func runCherryPickCommand(args []string) int {
	fs, o := flagsFor("cherry-pick", "[commit...]")
	recordOrigin := fs.Bool("x", false, "end each copy's message with \"(cherry picked from commit ...)\"")
	noCommit := fs.Bool("no-commit", false, "apply the changes but don't commit them")
	mainline := fs.Int("mainline", 0, "to copy a merge commit, which of its parents counts as 'before' (usually 1)")
	cont := fs.Bool("continue", false, "carry on once every conflict is resolved and staged")
	skip := fs.Bool("skip", false, "leave out the commit the cherry-pick stopped on and carry on with the rest")
	abort := fs.Bool("abort", false, "cancel the cherry-pick and put everything back as it was before it")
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
		return usageError("use only one of --continue, --skip and --abort")
	case steps == 1 && (len(pos) > 0 || *recordOrigin || *noCommit || *mainline != 0):
		return usageError("--continue, --skip and --abort don't take commits or other options")
	case *mainline < 0:
		return usageError("--mainline must be 1 or more")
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
	return cherryPick(*o, root, req)
}

// cherryPick checks it is safe, previews the commits, asks for confirmation, then copies them.
func cherryPick(o options, root string, req cherryPickRequest) int {
	showTip(o, "Cherry-picking copies commits from another branch onto the one you're on.\n"+
		"Each copy is a new commit with the same changes and message (but a new hash); the originals stay where they are.")

	// 1. there must be a commit to copy onto, and no other operation half-finished
	head := readHead(root)
	if head.unborn {
		errBlock("Error: this branch has no commits yet, so there is nothing to copy onto. Make a first commit, then try again.")
		return 1
	}
	if !refuseDuringOperation(root, "starting a cherry-pick") {
		return 1
	}
	into := head.branch
	if into == "" {
		into = "HEAD (detached)"
	}

	// 2. which commits?
	if p := req.problem(); p != "" {
		return usageError(p)
	}
	targets, ok := resolveCherryPicks(root, req.commits)
	if !ok {
		errBlock(fmt.Sprintf("Error: could not find the commit(s) '%s'. Check the hashes or branch names (ezgit log shows them). Aborting.", strings.Join(req.commits, " ")))
		return 1
	}
	if len(targets) == 0 {
		fmt.Println()
		say("Green", "Nothing to cherry-pick: that range has no commits in it.")
		fmt.Println()
		return 0
	}
	if req.mainline == 0 {
		for _, t := range targets {
			if t.isMerge() {
				errBlock(fmt.Sprintf("Error: %s is a merge commit, which joins two lines of history, so Git needs to know which side counts as 'before'.\n"+
					"To copy the changes the merge brought in, run this again with --mainline 1 (compare it with its first parent: the branch it was merged into). Aborting.", t.hash[:7]))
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
	title := fmt.Sprintf("Commits to copy onto %s, in order (%d):", into, len(targets))
	if len(targets) > shown {
		title = fmt.Sprintf("The first %d of %d commits to copy onto %s, in order:", shown, len(targets), into)
	}
	if _, ok := recentCommits(root, shown, title, "--no-walk=unsorted "+strings.Join(hashes, " "), nil); !ok {
		return 1
	}

	// 4. uncommitted changes could get mixed up with the copies
	dirty, ok := readStatus(root)
	if !ok {
		errBlock("Error: failed to read git status. Aborting.")
		return 1
	}
	tracked := 0
	for _, e := range dirty {
		if e.code != "??" {
			tracked++
		}
	}
	if tracked > 0 {
		fmt.Println()
		say("Yellow", fmt.Sprintf("Cherry-pick blocked: you have uncommitted changes in %d file(s).", tracked))
		fmt.Println("Commit them (ezgit commit) or put them aside (ezgit stash), so they can't get mixed up with the copied commits, then run this again.")
		fmt.Println()
		return 1
	}

	// 5. confirm, then copy
	fmt.Println()
	if !confirmYes(fmt.Sprintf("Copy %d commit(s) onto %s?", len(targets), into)) {
		fmt.Println("Quit. Nothing was copied.")
		fmt.Println()
		return 0
	}
	cmd := req.args()
	say("DarkGray", "Cherry-picking: "+displayCommand(cmd))
	if !runGit(root, cmd...) {
		return explainCherryPickStop(root)
	}
	fmt.Println()
	say("Green", fmt.Sprintf("Copied %d commit(s) onto %s.", len(targets), into))
	fmt.Println()
	return 0
}

// explainCherryPickStop explains why a cherry-pick didn't finish, after Git has printed its own
// message: conflicts to resolve, a copy that ended up empty, or one that couldn't start.
// It always returns exit code 1.
func explainCherryPickStop(root string) int {
	state, _ := readRepoState(root)
	op := state.operation()
	if op != opCherryPick {
		// --no-commit records no cherry-pick in progress, so its conflicts are explained like a
		// squash merge's: fix them, then commit (or reset)
		op = opNone
	}
	if showConflicts(root, op, "") {
		return 1
	}
	if op == opNone {
		errBlock("Error: Git could not carry out the cherry-pick (its message above says why).")
		return 1
	}
	// stopped with nothing to resolve: usually a commit whose changes are already on this branch
	steps := op.steps()
	fmt.Println()
	say("Yellow", "The cherry-pick stopped part-way (Git's message above says why).")
	fmt.Println("If the commit it stopped on has nothing left to copy, leave it out and carry on with the rest by running:")
	say("Magenta", steps.skipHint())
	fmt.Println("Once you've sorted it out yourself, carry on by running:")
	say("Magenta", steps.continueHint())
	fmt.Println("Or cancel the whole cherry-pick, putting everything back as it was, by running:")
	say("Magenta", steps.abortHint())
	fmt.Println()
	return 1
}
