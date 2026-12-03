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
	upstream    string // replay the commits after this one (e.g. "main" or "abc123~1")
	onto        string // put them on top of this instead of upstream (--onto)
	root        bool   // replay every commit, right back to the first one (--root); upstream is ignored
	interactive bool   // let a todo list choose what happens to each commit (--interactive)
	autosquash  bool   // move "fixup!" commits next to the commit they fix (--autosquash)
	autostash   bool   // put uncommitted changes aside first and bring them back after (--autostash)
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
	// rev-list --parents prints the commit then its parents: 0 parents = the first commit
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

// pickOtherBranch lists every local and remote branch except the current one under title, and
// lets you choose one. none is printed when there are no other branches.
func pickOtherBranch(root, title, none string) (ref string, code int, ok bool) {
	choices, listed := branchChoices(root)
	if !listed {
		errBlock("Error: failed to list branches. Aborting.")
		return "", 1, false
	}
	// Filter out the current branch; branchChoices returns []branchChoice, a distinct slice type
	// from []branchItem, so compact it in place instead of passing it to slices.DeleteFunc.
	filtered := choices[:0]
	for _, b := range choices {
		if !b.current {
			filtered = append(filtered, b)
		}
	}
	choices = filtered
	if len(choices) == 0 {
		fmt.Println()
		fmt.Println(none)
		fmt.Println()
		return "", 0, false
	}
	chosen, selected := selectBranch(choices, title, choices[0].name, false, false, true)
	if !selected {
		fmt.Println("Quit.")
		return "", 0, false
	}
	fmt.Println()
	return chosen.ref, 0, true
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

// planRow is one commit in an `ezgit rebase -i` plan, and what will happen to it.
type planRow struct {
	hash, short, subject string
	action               string // "pick" (keep), "fixup" (fold into the kept commit above), "drop", or "reword"
	message              string // the new message, for reword
}

// planCommand is one instruction typed at the plan prompt, e.g. "f 3" or "m 4 1".
type planCommand struct {
	verb string // "f", "d", "p", "r", "m", "g" or "q"
	ids  []int  // the rows it applies to (1-based)
	to   int    // for "m": the position to move to
}

// parsePlanCommand reads one plan instruction for a plan with count rows. problem is "" when the
// instruction is valid; otherwise it says what is wrong with it.
func parsePlanCommand(input string, count int) (cmd planCommand, problem string) {
	fields := strings.Fields(input)
	if len(fields) == 0 {
		return cmd, "type an instruction, such as 'f 2', or 'g' to go."
	}
	cmd.verb = strings.ToLower(fields[0])
	rest := strings.Join(fields[1:], " ")
	switch cmd.verb {
	case "g", "q":
		if rest != "" {
			return cmd, fmt.Sprintf("'%s' doesn't take anything after it.", cmd.verb)
		}
	case "f", "d", "p":
		if rest == "" {
			return cmd, fmt.Sprintf("say which commit(s), e.g. '%s 2' or '%s 2-4'.", cmd.verb, cmd.verb)
		}
		ids, reason := resolveSelection(rest, count)
		if reason != "" {
			return cmd, reason
		}
		cmd.ids = ids
	case "r":
		id, err := strconv.Atoi(rest)
		if err != nil || id < 1 || id > count {
			return cmd, fmt.Sprintf("reword one commit at a time, e.g. 'r 2' (IDs go from 1 to %d).", count)
		}
		cmd.ids = []int{id}
	case "m":
		if len(fields) != 3 {
			return cmd, "move one commit at a time, e.g. 'm 4 1' moves commit 4 to position 1."
		}
		id, err1 := strconv.Atoi(fields[1])
		to, err2 := strconv.Atoi(fields[2])
		if err1 != nil || err2 != nil || id < 1 || id > count || to < 1 || to > count {
			return cmd, fmt.Sprintf("'m' needs a commit ID and a position, both from 1 to %d.", count)
		}
		cmd.ids, cmd.to = []int{id}, to
	default:
		return cmd, fmt.Sprintf("'%s' isn't an instruction. Use f, d, p, r, m, g or q.", fields[0])
	}
	return cmd, ""
}

// applyPlanCommand returns rows with an f/d/p/m instruction applied. (r needs a message, so the
// caller sets that itself.) The original slice is not changed.
func applyPlanCommand(rows []planRow, cmd planCommand) []planRow {
	out := append([]planRow(nil), rows...)
	switch cmd.verb {
	case "f", "d", "p":
		action := map[string]string{"f": "fixup", "d": "drop", "p": "pick"}[cmd.verb]
		for _, id := range cmd.ids {
			out[id-1].action, out[id-1].message = action, ""
		}
	case "m":
		from, to := cmd.ids[0]-1, cmd.to-1
		row := out[from]
		out = append(out[:from], out[from+1:]...)
		out = append(out[:to], append([]planRow{row}, out[to:]...)...)
	}
	return out
}

// foldTarget is the index of the commit a fixup row at i folds into: the nearest row above it
// that isn't dropped or folded itself. -1 means there is none.
func foldTarget(rows []planRow, i int) int {
	for j := i - 1; j >= 0; j-- {
		switch rows[j].action {
		case "drop":
			continue
		case "fixup":
			// a fold folds into the same commit as the fold above it
			return foldTarget(rows, j)
		}
		return j
	}
	return -1
}

// rebasePlanProblem says why a plan can't run, or returns "" when it can.
func rebasePlanProblem(rows []planRow) string {
	kept := 0
	for i, r := range rows {
		switch r.action {
		case "drop":
		case "fixup":
			if foldTarget(rows, i) < 0 {
				return fmt.Sprintf("commit %d (%s) is set to fold into the commit above it, but there's no kept commit above it. Move it down, or keep it ('p %d').", i+1, r.short, i+1)
			}
		default:
			kept++
		}
	}
	if kept == 0 {
		return "every commit would be dropped. Keep at least one, or use ezgit undo to remove commits."
	}
	return ""
}

// rebasePlanChanged reports whether the plan differs from leaving every commit as it is.
func rebasePlanChanged(original, rows []planRow) bool {
	for i, r := range rows {
		if r.action != "pick" || r.hash != original[i].hash {
			return true
		}
	}
	return false
}

// shellQuote wraps s in single quotes for the sh shell Git runs commands with, so spaces and
// other special characters in it are kept as they are. A ' inside becomes '\”.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// buildRebaseTodo turns a plan into the todo list Git's interactive rebase follows. A reword is a
// pick followed by an exec line that amends the message from a file: messageFile(i) names the file
// holding row i's new message.
func buildRebaseTodo(rows []planRow, messageFile func(i int) string) []rebaseTodoItem {
	var items []rebaseTodoItem
	for i, r := range rows {
		action := r.action
		if action == "reword" {
			action = "pick"
		}
		items = append(items, rebaseTodoItem{action: action, hash: r.hash, subject: r.subject})
		if r.action == "reword" {
			// --no-verify skips commit hooks; --allow-empty keeps a commit that has no changes left
			items = append(items, rebaseTodoItem{action: "exec",
				arg: "git commit --amend --allow-empty --no-verify --quiet -F " + shellQuote(filepath.ToSlash(messageFile(i)))})
		}
	}
	return items
}

// showRebasePlan prints the plan table, oldest commit first (the order Git replays them in).
func showRebasePlan(rows []planRow) {
	cells := make([][]cell, len(rows))
	for i, r := range rows {
		color, note, subject := "", "", r.subject
		switch r.action {
		case "pick":
			note = "keep"
		case "fixup":
			color = "Cyan"
			if t := foldTarget(rows, i); t >= 0 {
				note = fmt.Sprintf("fold into %d (%s)", t+1, rows[t].short)
			} else {
				note = "fold into ... (nothing above to fold into!)"
			}
		case "drop":
			color, note = "DarkGray", "drop"
		case "reword":
			color, note, subject = "Yellow", "reword", r.message
		}
		cells[i] = []cell{{r.short, color}, {truncate(subject, 70), color}, {note, color}}
	}
	table("Your commits, oldest first (the order they'll be replayed in):", []string{"Hash", "Message", "Plan"}, cells, true)
}

// tidyCommits lists the commits to tidy (oldest first) and how to rebase them. base is the commit
// to start after ("" to decide); count is how many recent commits to take (0 to decide).
func tidyCommits(root, base string, count int) (rows []planRow, req rebaseRequest, code int, ok bool) {
	logArgs := []string{"log", "--reverse", "--no-color", "--format=%H%x00%h%x00%s"}
	switch {
	case base != "":
		if !isCommit(root, base) {
			errBlock(fmt.Sprintf("Error: could not find a commit called '%s'. Aborting.", base))
			return nil, req, 1, false
		}
		if _, code := gitCode(root, "merge-base", "--is-ancestor", base, "HEAD"); code != 0 {
			errBlock(fmt.Sprintf("Error: '%s' isn't an earlier commit on this branch. To move your commits onto another branch, run: ezgit rebase %s", base, base))
			return nil, req, 1, false
		}
		logArgs = append(logArgs, base+"..HEAD")
	case count > 0:
		logArgs = append(logArgs, "-n", strconv.Itoa(count), "HEAD")
	default:
		// this branch's own commits, when it has any; otherwise the last few
		if trunk := resolveTrunk(root); trunk.ok {
			if n, good := countCommits(root, trunk.remoteName+"..HEAD"); good && n > 0 {
				logArgs = append(logArgs, trunk.remoteName+"..HEAD")
				break
			}
		}
		logArgs = append(logArgs, "-n", strconv.Itoa(rebaseTidyDefault), "HEAD")
	}
	say("DarkGray", "Listing the commits to tidy: "+displayCommand(logArgs))
	out, good := git(root, logArgs...)
	if !good {
		errBlock("Error: could not list your commits. Aborting.")
		return nil, req, 1, false
	}
	for _, line := range nonEmptyLines(out) {
		p := strings.SplitN(line, "\x00", 3)
		if len(p) == 3 {
			rows = append(rows, planRow{hash: p[0], short: p[1], subject: p[2], action: "pick"})
		}
	}
	if len(rows) == 0 {
		fmt.Println()
		say("Green", "Nothing to tidy: there are no commits after that point.")
		fmt.Println()
		return nil, req, 0, false
	}

	req, blockReason, good := rewriteCheck(root, rows[0].short)
	if !good {
		errBlock("Error: could not inspect your commits. Aborting.")
		return nil, req, 1, false
	}
	if blockReason != "" {
		errBlock(fmt.Sprintf("Error: these commits can't be tidied because %s, and a rebase would flatten it.\n"+
			"Choose a later starting point (ezgit rebase -i <commit>, or -n with a smaller number). Aborting.", blockReason))
		return nil, req, 1, false
	}
	// the rebase must cover exactly the listed commits: e.g. after HEAD~3, but not further back
	if n, good := countCommits(root, rewriteRange(req)...); !good || n != len(rows) {
		errBlock("Error: these commits aren't a single straight line of history, so they can't be tidied safely. Aborting.")
		return nil, req, 1, false
	}
	return rows, req, 0, true
}

// rewriteRange is what a rebase request covers, for rev-list: "<upstream>..HEAD", or all of HEAD.
func rewriteRange(req rebaseRequest) []string {
	if req.root {
		return []string{"HEAD"}
	}
	return []string{req.upstream + "..HEAD"}
}

// rebasePlanFolder is where `ezgit rebase -i` keeps its files for this repository.
func rebasePlanFolder(root string) (string, bool) {
	state, ok := readRepoState(root)
	if !ok {
		return "", false
	}
	return filepath.Join(state.gitDir, rebasePlanDir), true
}

// removeRebasePlan deletes the plan folder once a rebase has finished or been cancelled.
func removeRebasePlan(root string) {
	if dir, ok := rebasePlanFolder(root); ok {
		os.RemoveAll(dir)
	}
}

// tidyBranch is `ezgit rebase -i`: it lists the commits, lets the person plan what happens to each
// (fold, drop, reword, move), then runs an interactive rebase that follows that plan without
// opening an editor.
func tidyBranch(o options, root, base string, count int) int {
	showTip(o, "Tidying rewrites your recent commits before you share them: fold small fixes into the commit they\n"+
		"belong to, drop commits you don't want, reword messages, or change the order. Every commit from the first\n"+
		"one changed onwards gets a new hash, so only tidy commits nobody else has built on.")

	branch, ok := rebaseReady(root)
	if !ok {
		return 1
	}
	original, req, code, ok := tidyCommits(root, base, count)
	if !ok {
		return code
	}
	checked, pushed, upstream := commitPushed(root, original[0].hash)
	if !checked {
		errBlock("Error: could not check whether your commits have been pushed. Aborting.")
		return 1
	}

	// plan
	rows := append([]planRow(nil), original...)
	for {
		fmt.Println()
		showRebasePlan(rows)
		if pushed {
			say("Yellow", fmt.Sprintf("Warning: some of these commits are already on %s; changing them means you'll need to force push.", upstream))
		}
		fmt.Println("  f <IDs>    fold into the kept commit above (keeps that commit's message)   d <IDs>  drop")
		fmt.Println("  r <ID>     reword the message                                              p <IDs>  keep as is")
		fmt.Println("  m <ID> <position>  move a commit, e.g. 'm 4 1'")
		line, got := prompt("Input an instruction, 'g' to go ahead with the plan, or 'q' to quit, and press enter")
		if !got {
			line = "q"
		}
		cmd, problem := parsePlanCommand(line, len(rows))
		if problem != "" {
			say("Red", "Error: "+problem)
			continue
		}
		switch cmd.verb {
		case "q":
			fmt.Println("Quit. Your commits were not changed.")
			fmt.Println()
			return 0
		case "r":
			i := cmd.ids[0] - 1
			say("Gray", "Current message: "+rows[i].subject)
			msg, got := prompt("Input the new message (leave blank to keep the current one), and press enter")
			if msg = strings.TrimSpace(msg); got && msg != "" && msg != rows[i].subject {
				rows[i].action, rows[i].message = "reword", msg
			}
			continue
		case "g":
		default:
			rows = applyPlanCommand(rows, cmd)
			continue
		}
		// "g": check the plan before running it
		if problem := rebasePlanProblem(rows); problem != "" {
			say("Red", "Error: "+problem)
			continue
		}
		if !rebasePlanChanged(original, rows) {
			fmt.Println()
			say("Green", "Nothing to do: the plan leaves every commit as it is.")
			fmt.Println()
			return 0
		}
		break
	}

	// write the todo list (and any new messages) where Git can copy it from
	dir, ok := rebasePlanFolder(root)
	if !ok {
		errBlock("Error: could not find the .git folder. Aborting.")
		return 1
	}
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		errBlock("Error: could not create " + dir + ": " + err.Error())
		return 1
	}
	messageFile := func(i int) string { return filepath.Join(dir, fmt.Sprintf("message-%d.txt", i+1)) }
	for i, r := range rows {
		if r.action == "reword" {
			if err := os.WriteFile(messageFile(i), []byte(r.message+"\n"), 0o644); err != nil {
				errBlock("Error: could not save the new message: " + err.Error())
				return 1
			}
		}
	}
	todoPath := filepath.Join(dir, "todo")
	if err := os.WriteFile(todoPath, []byte(formatRebaseTodo(buildRebaseTodo(rows, messageFile))), 0o644); err != nil {
		errBlock("Error: could not save the plan: " + err.Error())
		return 1
	}

	dirty, ok := trackedChanges(root)
	if !ok {
		errBlock("Error: failed to read git status. Aborting.")
		return 1
	}
	req.interactive, req.autostash = true, dirty > 0
	args := req.args()
	// Git asks a "sequence editor" to edit its todo list; copying our plan over it does the editing.
	// GIT_EDITOR=true keeps messages as they are instead of opening an editor for them.
	env := []string{"GIT_SEQUENCE_EDITOR=cp " + shellQuote(filepath.ToSlash(todoPath)), "GIT_EDITOR=true"}
	fmt.Println()
	say("DarkGray", "Tidying your commits: "+displayCommand(args))
	if !runGitEnv(root, env, args...) {
		return explainRebaseStop(root)
	}
	removeRebasePlan(root)

	kept := 0
	for _, r := range rows {
		if r.action != "drop" && r.action != "fixup" {
			kept++
		}
	}
	fmt.Println()
	say("Green", fmt.Sprintf("Tidied the commits on '%s'.", branch))
	fmt.Println()
	if _, ok := recentCommits(root, min(kept, rebasePreviewLimit), "Your commits now:", "", nil); !ok {
		return 1
	}
	if pushed {
		fmt.Println()
		adviseForcePush()
	}
	fmt.Println()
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
	abort := fs.Bool("abort", false, "cancel the rebase and put the branch back as it was before it")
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
}
