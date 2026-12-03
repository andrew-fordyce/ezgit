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

const (
	rebasePreviewLimit = 20
	rebaseTidyDefault  = 10
	rebasePlanDir      = "ezgit-rebase"
)

type rebaseRequest struct {
	upstream    string
	onto        string
	root        bool
	interactive bool
	autosquash  bool
	autostash   bool
}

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

func adviseForcePush() {
	fmt.Println("Some of the rewritten commits were already on the remote, so a normal push will be rejected. To update it, run:")
	say("Magenta", "ezgit push --force")
	fmt.Println("It uses git push --force-with-lease, which (unlike a plain --force) refuses to overwrite the remote")
	fmt.Println("if someone else has pushed to the branch since you last fetched.")
}

func explainRebaseStop(root string) int {
	// inspect readRepoState, conflicts, or continue/skip/abort hints; return 1.
	return 1
}

func rebaseReady(root string) (branch string, ok bool) {
	// check refuseDuringOperation, unborn HEAD, and detached HEAD.
	return "", false
}

func trackedChanges(root string) (n int, ok bool) {
	// count entries in readStatus where code != "??".
	return 0, false
}

// ---------- replaying onto another branch ----------

func rebaseOntoBranch(o options, root, name string) int {
	// resolve target branch, check ahead/behind & merges, preview, confirm, run.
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

func rebaseInProgress(root, doing string) bool {
	// verify readRepoState(root).operation() == opRebase.
	return false
}

func runRebaseStep(root, purpose string, args []string) int {
	// run step with GIT_EDITOR=true, handle stop vs completion, clean plan folder.
	return 1
}

func continueRebase(root string) int {
	// check rebaseInProgress and readyToContinue, then run continueArgs.
	return 1
}

func skipRebase(root string) int {
	// check rebaseInProgress, then run skipArgs.
	return 1
}

func abortRebase(root string) int {
	// check rebaseInProgress, run abortArgs, clean plan folder.
	return 1
}

// ---------- the command ----------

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