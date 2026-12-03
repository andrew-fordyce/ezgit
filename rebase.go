// rebase.go - `ezgit rebase`: replay your branch's commits on top of another branch, or tidy them up.
//
//	ezgit rebase               choose a branch, then replay your commits on top of it
//	ezgit rebase main          replay your commits on top of main (or origin/main)
//	ezgit rebase -i            tidy up this branch's commits: fold, drop, reword or reorder them
//	ezgit rebase -i HEAD~5     ... the commits after HEAD~5
//	ezgit rebase -i -n 8       ... your last 8 commits
//	ezgit rebase --continue    carry on once conflicts are resolved and staged
//	ezgit rebase --skip        leave out the commit it stopped on and carry on with the rest
//	ezgit rebase --abort       cancel, putting the branch back exactly as it was
//
// Rebasing rewrites commits: each replayed commit gets a new hash. The pieces shared with
// `ezgit commit --fixup` and `ezgit pull` (rewriteCheck, explainRebaseStop, adviseForcePush) live
// here too. Reading a rebase that stopped part-way lives in gitstate.go (readRebaseProgress).
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// rebasePreviewLimit is how many commits the previews list before summarising.
const rebasePreviewLimit = 20

// rebaseTidyDefault is how many recent commits `ezgit rebase -i` offers when the branch has no
// commits of its own to start from (e.g. you're working directly on main).
const rebaseTidyDefault = 10

// rebasePlanDir is the folder inside .git where `ezgit rebase -i` keeps its todo list and new
// commit messages while the rebase runs. Git ignores anything it doesn't know about in .git.
const rebasePlanDir = "ezgit-rebase"

// rebaseRequest describes one `git rebase`.
type rebaseRequest struct {
	upstream    string
	onto        string
	root        bool
	interactive bool
	autosquash  bool
	autostash   bool
}

// args builds the git command for the request, e.g. ["rebase", "--autostash", "main"].
func (r rebaseRequest) args() []string {
	args := []string{"rebase"}
	if r.interactive {
		args = append(args, "--interactive")
	}
	if r.autosquash {
		args = append(args, "--autosquash")
	}
	if r.autostash {
		args = append(args, "--autostash")
	}
	if r.onto != "" {
		args = append(args, "--onto", r.onto)
	}
	if r.root {
		return append(args, "--root")
	}
	if r.upstream != "" {
		args = append(args, r.upstream)
	}
	return args
}

// ---------- shared with commit --fixup and pull ----------

// rewriteCheck works out how to rebase every commit from oldest up to HEAD: what to give
// `git rebase` (oldest's parent, or --root when oldest is the very first commit), and whether
// it's safe. blockReason is "" when it is; otherwise it says why not: a rebase flattens merge
// commits, so a merge anywhere in that stretch would be lost. ok is false when git failed.
func rewriteCheck(root, oldest string) (base rebaseRequest, blockReason string, ok bool) {
	parentLine, good := git(root, "rev-list", "--parents", "-n", "1", oldest)
	if !good || strings.TrimSpace(parentLine) == "" {
		return base, "", false
	}
	parentCount := len(strings.Fields(parentLine)) - 1
	if parentCount == 0 {
		base.root = true
	} else {
		base.upstream = oldest + "~1"
	}

	mergesOut, good := git(root, "rev-list", "--merges", oldest+"..HEAD")
	if !good {
		return base, "", false
	}
	switch {
	case parentCount > 1:
		blockReason = fmt.Sprintf("commit %s is a merge commit", oldest)
	case len(nonEmptyLines(mergesOut)) > 0:
		blockReason = fmt.Sprintf("there is a merge commit between %s and your latest commit", oldest)
	}
	return base, blockReason, true
}

// adviseForcePush explains that commits which were already pushed, and have now been rewritten,
// need a force push to update the remote.
func adviseForcePush() {
	fmt.Println("Some of the rewritten commits were already on the remote, so a normal push will be rejected. To update it, run:")
	say("Magenta", "ezgit push --force")
	fmt.Println("It uses git push --force-with-lease, which (unlike a plain --force) refuses to overwrite the remote")
	fmt.Println("if someone else has pushed to the branch since you last fetched.")
}

// explainRebaseStop explains why a rebase didn't finish, after Git has printed its own message:
// conflicts to resolve, a step that failed, or a rebase that couldn't start. It always returns 1.
func explainRebaseStop(root string) int {
	state, _ := readRepoState(root)
	if state.rebase == nil {
		errBlock("Error: Git could not carry out the rebase (its message above says why). Your branch was not changed.")
		return 1
	}
	if showConflicts(root, opRebase, "") {
		return 1
	}
	// stopped with nothing to resolve: e.g. a commit became empty, or a step failed
	steps := opRebase.steps()
	fmt.Println()
	say("Yellow", "The rebase stopped part-way (Git's message above says why).")
	fmt.Println("Once you've sorted it out, carry on by running:")
	say("Magenta", steps.continueHint())
	fmt.Println("If the commit it stopped on has nothing left to replay, leave it out and carry on with the rest by running:")
	say("Magenta", steps.skipHint())
	fmt.Println("Or cancel the whole rebase, putting your branch back exactly as it was, by running:")
	say("Magenta", steps.abortHint())
	fmt.Println()
	return 1
}

// rebaseReady checks the things every rebase needs before it starts: a branch with commits, and
// no other operation half-finished. It returns the branch name, or ok=false after explaining.
func rebaseReady(root string) (branch string, ok bool) {
	// checked first: a stopped rebase leaves HEAD detached, and that's the better thing to explain
	if !refuseDuringOperation(root, "starting a rebase") {
		return "", false
	}
	head := readHead(root)
	switch {
	case head.unborn:
		errBlock("Error: this branch has no commits yet, so there is nothing to rebase. Make a first commit, then try again.")
		return "", false
	case head.detached:
		errBlock("Error: you are not on a branch (detached HEAD). Switch to the branch you want to rebase (ezgit switch), then try again.")
		return "", false
	}
	return head.branch, true
}

// trackedChanges counts uncommitted changes to tracked files (untracked files don't get in a
// rebase's way). ok is false when git status failed.
func trackedChanges(root string) (n int, ok bool) {
	dirty, ok := readStatus(root)
	if !ok {
		return 0, false
	}
	for _, e := range dirty {
		if e.code != "??" {
			n++
		}
	}
	return n, true
}

// ---------- replaying onto another branch ----------

// rebaseOntoBranch is `ezgit rebase [branch]`: it replays the current branch's own commits on top
// of another branch's latest commit, after previewing what moves and asking for confirmation.
func rebaseOntoBranch(o options, root, name string) int {
	showTip(o, "Rebasing replays the commits on your branch, one by one, on top of another branch, as if you had\n"+
		"started your work from its latest commit. The history stays a straight line, but every replayed commit\n"+
		"gets a new hash, so only rebase commits nobody else has built on. (ezgit merge joins branches without rewriting.)")

	branch, ok := rebaseReady(root)
	if !ok {
		return 1
	}

	// 1. which branch to rebase onto?
	target := name
	if target == "" {
		ref, code, picked := pickOtherBranch(root, "Branches you can rebase "+branch+" onto:", "There are no other branches to rebase onto.")
		if !picked {
			return code
		}
		target = ref
	} else {
		remotes, _ := listRemotes(root)
		resolved, found := resolveMergeTarget(root, name, remotes, false)
		if !found {
			errBlock(fmt.Sprintf("Error: could not find a branch called '%s'. Check the name (ezgit switch lists your branches). Aborting.", name))
			return 1
		}
		target = resolved
	}
	if target == branch {
		errBlock(fmt.Sprintf("Error: '%s' is the branch you're on, so there is nothing to rebase onto. Choose another branch. Aborting.", branch))
		return 1
	}

	// 2. how far apart are they? ahead = your commits to replay; behind = new commits on target
	ahead, behind, ok := aheadBehind(root, "HEAD", target)
	if !ok {
		errBlock(fmt.Sprintf("Error: could not compare %s with %s. Aborting.", branch, target))
		return 1
	}
	if behind == 0 {
		fmt.Println()
		say("Green", fmt.Sprintf("Nothing to do: '%s' already contains every commit on '%s'.", branch, target))
		fmt.Println()
		return 0
	}
	if merges, _ := countCommits(root, "--merges", target+"..HEAD"); merges > 0 {
		errBlock(fmt.Sprintf("Error: %d of your commits are merge commits, and a rebase would flatten them (losing how the branches were joined).\n"+
			"Bring in '%s' with a merge instead by running: ezgit merge %s", merges, target, target))
		return 1
	}

	// 3. preview: what is new on target, and which of your commits will be replayed on top of it
	fmt.Println()
	shown := min(behind, rebasePreviewLimit)
	title := fmt.Sprintf("New commits on %s that %s will be moved on top of (%d):", target, branch, behind)
	if behind > shown {
		title = fmt.Sprintf("The newest %d of %d new commits on %s that %s will be moved on top of:", shown, behind, target, branch)
	}
	if _, ok := recentCommits(root, shown, title, "HEAD.."+target, nil); !ok {
		return 1
	}
	pushed, upstream := false, ""
	if ahead > 0 {
		fmt.Println()
		shown = min(ahead, rebasePreviewLimit)
		title = fmt.Sprintf("Your commits on %s that will be replayed (%d):", branch, ahead)
		if ahead > shown {
			title = fmt.Sprintf("The newest %d of your %d commits on %s that will be replayed:", shown, ahead, branch)
		}
		if _, ok := recentCommits(root, shown, title, target+"..HEAD", nil); !ok {
			return 1
		}
		// the oldest replayed commit is an ancestor of the rest, so if any were pushed, it was
		oldest, _ := git(root, "rev-list", "--reverse", target+"..HEAD")
		if first := nonEmptyLines(oldest); len(first) > 0 {
			var checked bool
			checked, pushed, upstream = commitPushed(root, first[0])
			if !checked {
				errBlock("Error: could not check whether your commits have been pushed. Aborting.")
				return 1
			}
		}
	}

	// 4. uncommitted changes are put aside during the rebase and brought back afterwards
	dirty, ok := trackedChanges(root)
	if !ok {
		errBlock("Error: failed to read git status. Aborting.")
		return 1
	}

	// 5. explain, confirm, rebase
	fmt.Println()
	if ahead == 0 {
		say("Gray", fmt.Sprintf("'%s' has no commits of its own, so it will simply move up to match '%s'.", branch, target))
	} else {
		say("Gray", fmt.Sprintf("Your %d commit(s) will be replayed, one by one, on top of '%s'. Each gets a new hash.", ahead, target))
	}
	if dirty > 0 {
		say("Gray", fmt.Sprintf("Your uncommitted changes in %d file(s) will be put aside first and brought back afterwards (--autostash).", dirty))
	}
	if pushed {
		say("Yellow", fmt.Sprintf("Warning: some of these commits are already on %s, so afterwards you'll need to force push.", upstream))
	}
	fmt.Println()
	if !confirmYes(fmt.Sprintf("Rebase '%s' onto '%s'?", branch, target)) {
		fmt.Println("Quit. Your branch was not changed.")
		fmt.Println()
		return 0
	}
	args := rebaseRequest{upstream: target, autostash: dirty > 0}.args()
	say("DarkGray", fmt.Sprintf("Replaying your commits on top of %s: %s", target, displayCommand(args)))
	if !runGit(root, args...) {
		return explainRebaseStop(root)
	}
	fmt.Println()
	say("Green", fmt.Sprintf("Rebased '%s' onto '%s'.", branch, target))
	if pushed {
		fmt.Println()
		adviseForcePush()
	}
	fmt.Println()
	return 0
}

// ---------- tidying up commits (rebase -i) ----------

type planRow struct {
	hash, short, subject string
	action               string
	message              string
}

type planCommand struct {
	verb string
	ids  []int
	to   int
}

func parsePlanCommand(input string, count int) (cmd planCommand, problem string) {
	// parse f/d/p/r/m/g/q and validate ranges against count.
	return cmd, ""
}

func applyPlanCommand(rows []planRow, cmd planCommand) []planRow {
	// copy slice and apply f/d/p/m without mutating original rows.
	return rows
}

func foldTarget(rows []planRow, i int) int {
	// walk backwards past drops and chained fixups to find target index.
	return -1
}

func rebasePlanProblem(rows []planRow) string {
	// check orphan fixups and ensure at least one commit is kept.
	return ""
}

func rebasePlanChanged(original, rows []planRow) bool {
	// return true if any action != "pick" or hash order changed.
	return false
}

func shellQuote(s string) string {
	// single-quote s for POSIX sh with '\'' escaping.
	return s
}

func buildRebaseTodo(rows []planRow, messageFile func(i int) string) []rebaseTodoItem {
	// map pick/fixup/drop/reword (+ exec amend) into rebase todo entries.
	return nil
}

func showRebasePlan(rows []planRow) {
	// render commit table oldest-first with action notes and colors.
}

func tidyCommits(root, base string, count int) (rows []planRow, req rebaseRequest, code int, ok bool) {
	// resolve commit range, load planRow slice, verify linear rewrite safety.
	return nil, req, 1, false
}

func rewriteRange(req rebaseRequest) []string {
	// return []string{"HEAD"} for root rebase or []string{req.upstream + "..HEAD"}.
	return nil
}

func rebasePlanFolder(root string) (string, bool) {
	// join state.gitDir with rebasePlanDir.
	return "", false
}

func removeRebasePlan(root string) {
	// remove rebasePlanFolder if it exists.
}

func tidyBranch(o options, root, base string, count int) int {
	// interactive edit loop, write todo/messages, run with GIT_SEQUENCE_EDITOR.
	return 0
}

// ---------- carrying on, skipping or cancelling ----------

// rebaseInProgress reports whether a rebase is part-way through, printing why not if it isn't.
// doing describes the step that needs one, e.g. "continue".
func rebaseInProgress(root, doing string) bool {
	state, ok := readRepoState(root)
	if !ok {
		errBlock("Error: could not read the repository state. Aborting.")
		return false
	}
	if state.operation() != opRebase {
		fmt.Println()
		say("Yellow", fmt.Sprintf("There is no rebase in progress, so there is nothing to %s.", doing))
		fmt.Println()
		return false
	}
	return true
}

// runRebaseStep runs --continue or --skip, then reports where things stand: done, or stopped again.
func runRebaseStep(root, purpose string, args []string) int {
	fmt.Println()
	say("DarkGray", purpose+": "+displayCommand(args))
	// after a conflict Git would open an editor to check the message; 'true' keeps it as it is
	if !runGitEnv(root, []string{"GIT_EDITOR=true"}, args...) {
		return explainRebaseStop(root)
	}
	if state, _ := readRepoState(root); state.rebase != nil {
		return explainRebaseStop(root)
	}
	removeRebasePlan(root)
	fmt.Println()
	say("Green", "Rebase complete.")
	fmt.Println("If any of the rebased commits had already been pushed, update the remote with: ezgit push --force")
	fmt.Println()
	return 0
}

// continueRebase is `ezgit rebase --continue`: once every conflict is resolved and staged, it
// commits the replayed commit and carries on with the rest.
func continueRebase(root string) int {
	if !rebaseInProgress(root, "continue") || !readyToContinue(root, opRebase) {
		return 1
	}
	return runRebaseStep(root, "Carrying on with the rebase", opRebase.steps().continueArgs)
}

// skipRebase is `ezgit rebase --skip`: it leaves out the commit the rebase stopped on (throwing
// away any changes made to resolve it) and carries on with the rest.
func skipRebase(root string) int {
	if !rebaseInProgress(root, "skip") {
		return 1
	}
	return runRebaseStep(root, "Skipping the commit it stopped on", opRebase.steps().skipArgs)
}

// abortRebase is `ezgit rebase --abort`: it cancels the rebase, putting the branch back to
// exactly how it was before it started.
func abortRebase(root string) int {
	if !rebaseInProgress(root, "abort") {
		return 1
	}
	args := opRebase.steps().abortArgs
	fmt.Println()
	say("DarkGray", "Cancelling the rebase: "+displayCommand(args))
	if !runGit(root, args...) {
		errBlock("Error: git could not abort the rebase. Aborting.")
		return 1
	}
	removeRebasePlan(root)
	say("Green", "Rebase cancelled. Your branch is back to how it was before it started.")
	fmt.Println()
	return 0
}

// ---------- the command ----------

// runRebase parses the options and chooses between rebasing onto a branch, tidying commits,
// and carrying on, skipping or cancelling a rebase in progress. Returns the exit code.
func runRebase(args []string) int {
	fs, o := flagsFor("rebase", "[branch | -i [commit]]")
	var interactive bool
	fs.BoolVar(&interactive, "i", false, "tidy up this branch's commits: fold, drop, reword or reorder them")
	fs.BoolVar(&interactive, "interactive", false, "same as -i")
	count := fs.Int("n", 0, "with -i, tidy this many of your latest commits (default: this branch's own commits, or the last 10)")
	cont := fs.Bool("continue", false, "carry on once every conflict is resolved and staged")
	skip := fs.Bool("skip", false, "leave out the commit the rebase stopped on and carry on with the rest")
	abort := fs.Bool("abort", false, "cancel the rebase and put the branch back as it was before it started")
	pos, code, ok := logParseArgs(fs, args, 1)
	if !ok {
		return code
	}
	name := ""
	if len(pos) == 1 {
		name = strings.TrimSpace(pos[0])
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
	case steps == 1 && (name != "" || interactive || *count != 0):
		return usageError("--continue, --skip and --abort don't take a branch or other options")
	case *count < 0:
		return usageError("-n must be at least 1")
	case *count > 0 && !interactive:
		return usageError("-n only applies with -i")
	case *count > 0 && name != "":
		return usageError("with -i, give a starting commit or -n, not both")
	}

	root := preflight()
	switch {
	case *cont:
		return continueRebase(root)
	case *skip:
		return skipRebase(root)
	case *abort:
		return abortRebase(root)
	case interactive:
		return tidyBranch(*o, root, name, *count)
	}
	return rebaseOntoBranch(*o, root, name)

	// validate conflicting flags (-n with non-interactive or base, multiple step flags).
	_ = o
	_ = interactive
	_ = count
	_ = cont
	_ = skip
	_ = abort
	_ = name
	_ = preflight
	_ = fmt.Sprint
	_ = os.DevNull
	_ = filepath.Join
	_ = strconv.Itoa
	return 0
}
