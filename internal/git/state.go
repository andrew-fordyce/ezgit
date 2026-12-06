package git

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ---------- HEAD ----------

// headState describes what HEAD points at.
//   - On a branch: branch is its name, e.g. "main".
//   - Detached: branch is empty and detached is true (e.g. after checking out a commit or tag).
//   - Unborn: a brand-new repository whose branch has no commits yet, so hash is empty.
type HeadState struct {
	Branch   string
	hash     string // full hash of the checked-out commit
	Detached bool
	Unborn   bool
}

// checkedOutBranch returns the checked-out branch name, or "" when HEAD is detached. It is the
// cheap, single-call version of readHead for code that only needs the name.
func CheckedOutBranch(root string) string {
	out, _ := Git(root, "symbolic-ref", "--quiet", "--short", "HEAD")
	return strings.TrimSpace(out)
}

// readHead reports the branch, commit, and detached/unborn state of HEAD.
func ReadHead(root string) HeadState {
	var h HeadState
	// symbolic-ref only succeeds when HEAD names a branch.
	if out, ok := Git(root, "symbolic-ref", "--quiet", "--short", "HEAD"); ok {
		h.Branch = strings.TrimSpace(out)
	} else {
		h.Detached = true
	}
	if out, ok := Git(root, "rev-parse", "--quiet", "--verify", "HEAD^{commit}"); ok {
		h.hash = strings.TrimSpace(out)
	}
	h.Unborn = h.hash == "" && !h.Detached
	return h
}

// ---------- upstream tracking ----------

// trackingInfo is how a local branch compares with its upstream (the remote branch it tracks).
// gone means an upstream is configured but no longer exists on the remote, which only
// for-each-ref can report (see parseUpstreamTrack).
type trackingInfo struct {
	upstream      string // e.g. "origin/main"; empty when the branch tracks nothing
	ahead, behind int
	gone          bool
}

// hasUpstream reports whether the branch tracks a remote branch.
func (t trackingInfo) hasUpstream() bool { return t.upstream != "" }

// remote is the remote part of the upstream, e.g. "origin" for "origin/main".
func (t trackingInfo) remote() string {
	name, _, _ := strings.Cut(t.upstream, "/")
	return name
}

// upstreamOf returns the upstream of branch ("" means the current branch), or "" when the
// branch tracks nothing.
func UpstreamOf(root, branch string) string {
	out, ok := Git(root, "rev-parse", "--abbrev-ref", branch+"@{u}")
	if !ok {
		return ""
	}
	return strings.TrimSpace(out)
}

// parseLeftRightCounts reads `git rev-list --left-right --count A...B` output: two numbers,
// commits only in A then commits only in B.
func parseLeftRightCounts(out string) (left, right int, ok bool) {
	fields := strings.Fields(out)
	if len(fields) < 2 {
		return 0, 0, false
	}
	left, errLeft := strconv.Atoi(fields[0])
	right, errRight := strconv.Atoi(fields[1])
	return left, right, errLeft == nil && errRight == nil
}

// aheadBehind counts the commits only on local (ahead) and only on upstream (behind). It uses
// remote-tracking refs as they were at the last fetch.
func aheadBehind(root, local, upstream string) (ahead, behind int, ok bool) {
	out, ok := Git(root, "rev-list", "--left-right", "--count", local+"..."+upstream)
	if !ok {
		return 0, 0, false
	}
	return parseLeftRightCounts(out)
}

// mergeBase returns the newest commit that a and b both contain: the point where they split
// apart. Rebase replays the commits after it, and merge previews the changes since it. ok is
// false when Git failed or the two have no history in common.
func mergeBase(root, a, b string) (hash string, ok bool) {
	out, ok := Git(root, "merge-base", a, b)
	hash = strings.TrimSpace(out)
	return hash, ok && hash != ""
}

// readTracking combines upstreamOf and aheadBehind for one branch ("" means the current branch).
func readTracking(root, branch string) trackingInfo {
	t := trackingInfo{upstream: UpstreamOf(root, branch)}
	if t.hasUpstream() {
		local := branch
		if local == "" {
			local = "HEAD"
		}
		t.ahead, t.behind, _ = aheadBehind(root, local, t.upstream)
	}
	return t
}

// parseUpstreamTrack reads for-each-ref's %(upstream:track) text, which looks like
// "[ahead 2, behind 1]", "[behind 3]", "[gone]", or "" when up to date or untracked.
func ParseUpstreamTrack(track string) (ahead, behind int, gone bool) {
	track = strings.Trim(strings.TrimSpace(track), "[]")
	for _, part := range strings.Split(track, ",") {
		word, number, _ := strings.Cut(strings.TrimSpace(part), " ")
		n, _ := strconv.Atoi(number)
		switch word {
		case "ahead":
			ahead = n
		case "behind":
			behind = n
		case "gone":
			gone = true
		}
	}
	return ahead, behind, gone
}

// ---------- operations that can stop part-way ----------

// gitOperation names a multi-step Git operation that can stop part-way (usually on a conflict)
// and wait for you to finish it, skip a commit, or cancel it. It is a named string type, so the
// constants below print nicely ("a rebase is in progress") but can't be mixed up with other text.
type gitOperation string

const (
	OpNone       gitOperation = ""
	OpRebase     gitOperation = "rebase"
	OpMerge      gitOperation = "merge"
	OpCherryPick gitOperation = "cherry-pick"
	OpRevert     gitOperation = "revert"
	OpBisect     gitOperation = "bisect"
)

// operationSteps is how to move an operation on once it has stopped. A nil args slice means the
// operation has no such step (a merge can't skip a commit; a bisect has nothing to continue).
type OperationSteps struct {
	ContinueArgs []string // finish (or move on to the next commit) once conflicts are resolved and staged
	AbortArgs    []string // cancel everything and go back to how things were before it started
	SkipArgs     []string // leave out the commit that stopped and carry on with the rest
	// ezgit's own command for each step, when it has one; otherwise the git command is suggested.
	EzgitContinue, EzgitAbort, EzgitSkip string
}

// operationStepTable lists the steps for every operation. When an ezgit command takes over an
// operation (e.g. `ezgit rebase --continue`), fill in its ezgit commands here and every message
// that gives advice about it updates automatically.
var operationStepTable = map[gitOperation]OperationSteps{
	OpMerge: {
		// `git merge --continue` opens an editor for the message; committing with --no-edit
		// finishes the merge with the message Git has already prepared.
		ContinueArgs:  []string{"commit", "--no-edit"},
		AbortArgs:     []string{"merge", "--abort"},
		EzgitContinue: "ezgit merge --continue",
		EzgitAbort:    "ezgit merge --abort",
	},
	OpRebase: {
		ContinueArgs:  []string{"rebase", "--continue"},
		AbortArgs:     []string{"rebase", "--abort"},
		SkipArgs:      []string{"rebase", "--skip"},
		EzgitContinue: "ezgit rebase --continue",
		EzgitAbort:    "ezgit rebase --abort",
		EzgitSkip:     "ezgit rebase --skip",
	},
	OpCherryPick: {
		// --no-edit keeps the copied commit's message; otherwise Git opens an editor after a conflict.
		ContinueArgs:  []string{"cherry-pick", "--no-edit", "--continue"},
		AbortArgs:     []string{"cherry-pick", "--abort"},
		SkipArgs:      []string{"cherry-pick", "--skip"},
		EzgitContinue: "ezgit cherry-pick --continue",
		EzgitAbort:    "ezgit cherry-pick --abort",
		EzgitSkip:     "ezgit cherry-pick --skip",
	},
	OpRevert: {
		// --no-edit keeps the "Revert ..." message Git prepared; otherwise Git opens an editor after a conflict.
		ContinueArgs: []string{"revert", "--no-edit", "--continue"},
		AbortArgs:    []string{"revert", "--abort"},
		SkipArgs:     []string{"revert", "--skip"},
	},
	OpBisect: {
		AbortArgs: []string{"bisect", "reset"},
	},
}

// Steps returns how to continue cancel or skip the current operation, all empty for opNone
func (op gitOperation) Steps() OperationSteps { return operationStepTable[op] }

// continueHint is the command to suggest for finishing the operation, or "" if there isn't one.
func (s OperationSteps) ContinueHint() string { return StepHint(s.EzgitContinue, s.ContinueArgs) }

// abortHint is the command to suggest for cancelling the operation, or "" if there isn't one.
func (s OperationSteps) AbortHint() string { return StepHint(s.EzgitAbort, s.AbortArgs) }

// skipHint is the command to suggest for skipping the commit that stopped, or "" if there isn't one.
func (s OperationSteps) SkipHint() string { return StepHint(s.EzgitSkip, s.SkipArgs) }

// StepHint prefers ezgit's own command, falling back to the git command it would run.
func StepHint(ezgitCommand string, args []string) string {
	switch {
	case ezgitCommand != "":
		return ezgitCommand
	case args != nil:
		return DisplayCommand(args)
	}
	return ""
}

// ---------- repository operation state ----------

// repoState says whether a multi-step Git operation is part-way through. Git records these as
// marker files inside the .git directory, so reading them needs no extra git commands.
type repoState struct {
	gitDir        string // absolute path of the .git directory (per worktree)
	merging       bool
	cherryPicking bool // CHERRY_PICK_HEAD exists: a cherry-pick stopped on a conflict
	reverting     bool // REVERT_HEAD exists: a revert stopped on a conflict
	bisecting     bool
	rebase        *rebaseProgress   // nil when no rebase is in progress
	sequence      *sequenceProgress // nil unless several commits are being cherry-picked or reverted
}

// rebaseProgress is where an in-progress rebase has got to.
type rebaseProgress struct {
	// interactive means the rebase-merge/interactive marker exists. Modern Git writes it for every
	// rebase it runs this way, not only `git rebase -i`, so don't rely on it to mean "-i was used".
	interactive bool
	onto        string // the commit being rebased onto
	headName    string // the branch being rebased, e.g. "feature/x"
	step, total int    // e.g. step 3 of 7
	current     string // full hash of the commit the rebase stopped on (REBASE_HEAD); "" if unknown
}

// sequenceProgress is a cherry-pick or revert of several commits that is part-way through. It
// can outlast CHERRY_PICK_HEAD/REVERT_HEAD: if you commit a resolved conflict yourself, Git still
// waits for `--continue` to carry on with the remaining commits.
type sequenceProgress struct {
	op        gitOperation     // opCherryPick or opRevert
	remaining []rebaseTodoItem // commits still to do, starting with the one it stopped on
}

// operation names the in-progress operation, or opNone when there is none. When more than one
// marker exists, the outermost operation wins: a rebase is reported before anything it is doing.
func (s repoState) Operation() gitOperation {
	switch {
	case s.rebase != nil:
		return OpRebase
	case s.merging:
		return OpMerge
	case s.cherryPicking:
		return OpCherryPick
	case s.reverting:
		return OpRevert
	case s.sequence != nil:
		return s.sequence.op
	case s.bisecting:
		return OpBisect
	}
	return OpNone
}

// readRepoState inspects the .git directory. ok is false only if git could not locate it.
func ReadRepoState(root string) (state repoState, ok bool) {
	out, ok := Git(root, "rev-parse", "--absolute-git-dir")
	if !ok {
		return repoState{}, false
	}
	state.gitDir = strings.TrimSpace(out)
	state.merging = pathExists(filepath.Join(state.gitDir, "MERGE_HEAD"))
	state.cherryPicking = pathExists(filepath.Join(state.gitDir, "CHERRY_PICK_HEAD"))
	state.reverting = pathExists(filepath.Join(state.gitDir, "REVERT_HEAD"))
	state.bisecting = pathExists(filepath.Join(state.gitDir, "BISECT_LOG"))
	state.rebase = readRebaseProgress(state.gitDir)
	state.sequence = readSequenceProgress(state.gitDir)
	return state, true
}

// readRebaseProgress reads Git's rebase bookkeeping. The default ("merge") backend keeps it in
// rebase-merge/; the older "apply" backend uses rebase-apply/, which `git am` also uses.
func readRebaseProgress(gitDir string) *rebaseProgress {
	// REBASE_HEAD sits beside the rebase folder and names the commit that stopped (either backend).
	current := readGitStateFile(gitDir, "REBASE_HEAD")
	if dir := filepath.Join(gitDir, "rebase-merge"); pathExists(dir) {
		p := &rebaseProgress{
			interactive: pathExists(filepath.Join(dir, "interactive")),
			onto:        readGitStateFile(dir, "onto"),
			headName:    strings.TrimPrefix(readGitStateFile(dir, "head-name"), "refs/heads/"),
			current:     current,
		}
		p.step, _ = strconv.Atoi(readGitStateFile(dir, "msgnum"))
		p.total, _ = strconv.Atoi(readGitStateFile(dir, "end"))
		return p
	}
	dir := filepath.Join(gitDir, "rebase-apply")
	// "applying" marks a `git am` session, which is not a rebase.
	if !pathExists(dir) || pathExists(filepath.Join(dir, "applying")) {
		return nil
	}
	p := &rebaseProgress{
		onto:     readGitStateFile(dir, "onto"),
		headName: strings.TrimPrefix(readGitStateFile(dir, "head-name"), "refs/heads/"),
		current:  current,
	}
	p.step, _ = strconv.Atoi(readGitStateFile(dir, "next"))
	p.total, _ = strconv.Atoi(readGitStateFile(dir, "last"))
	return p
}

// readRebaseSteps reads the steps a rebase has already done (including the one it stopped on)
// and the steps still to come. Only the default backend keeps these lists; for the older apply
// backend, or when no rebase is running, both are empty.
func readRebaseSteps(gitDir string) (done, remaining []rebaseTodoItem) {
	dir := filepath.Join(gitDir, "rebase-merge")
	return parseRebaseTodo(readGitStateFile(dir, "done")), parseRebaseTodo(readGitStateFile(dir, "git-rebase-todo"))
}

// readSequenceProgress reads .git/sequencer/todo, which Git keeps while it cherry-picks or reverts
// several commits. A single cherry-pick or revert doesn't create it, so nil is returned then.
func readSequenceProgress(gitDir string) *sequenceProgress {
	dir := filepath.Join(gitDir, "sequencer")
	if !pathExists(dir) {
		return nil
	}
	s := &sequenceProgress{op: OpCherryPick, remaining: parseRebaseTodo(readGitStateFile(dir, "todo"))}
	// the list uses the same format as a rebase todo, with "pick" or "revert" on every line
	if len(s.remaining) > 0 && s.remaining[0].action == "revert" {
		s.op = OpRevert
	}
	return s
}

// readGitStateFile returns a small bookkeeping file's trimmed text, or "" if it is missing.
func readGitStateFile(dir, name string) string {
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// UnmergedPaths lists files that still have merge conflicts. -z keeps unusual file names exact.
func UnmergedPaths(root string) ([]string, bool) {
	out, ok := Git(root, "diff", "--name-only", "--diff-filter=U", "-z")
	if !ok {
		return nil, false
	}
	var paths []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths, true
}

// ---------- rebase todo list ----------

// rebaseTodoItem is one line of an interactive rebase todo list, e.g. "pick abc1234 Fix typo".
// Cherry-picks and reverts of several commits keep a list in the same format (.git/sequencer/todo).
//   - Commit actions (pick, reword, edit, squash, fixup, drop, revert) use hash and subject.
//   - fixup may carry an option: "-C" or "-c" to keep that commit's message.
//   - Other actions (exec, break, label, reset, merge, update-ref) keep their text in arg.
type rebaseTodoItem struct {
	action, option string
	hash, subject  string
	arg            string
}

// rebaseActionNames expands Git's one-letter todo abbreviations.
var rebaseActionNames = map[string]string{
	"p": "pick", "r": "reword", "e": "edit", "s": "squash", "f": "fixup", "d": "drop",
	"x": "exec", "b": "break", "l": "label", "t": "reset", "m": "merge", "u": "update-ref",
}

// rebaseActionTakesCommit reports whether an action is followed by a commit hash.
func rebaseActionTakesCommit(action string) bool {
	switch action {
	case "pick", "reword", "edit", "squash", "fixup", "drop", "revert":
		return true
	}
	return false
}

// parseRebaseTodo reads a todo list, skipping blank lines and # comments.
func parseRebaseTodo(raw string) []rebaseTodoItem {
	var items []rebaseTodoItem
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		action, rest, _ := strings.Cut(line, " ")
		action = strings.ToLower(action)
		if full, ok := rebaseActionNames[action]; ok {
			action = full
		}
		rest = strings.TrimSpace(rest)
		item := rebaseTodoItem{action: action}
		if !rebaseActionTakesCommit(action) {
			item.arg = rest
			items = append(items, item)
			continue
		}
		if action == "fixup" && (strings.HasPrefix(rest, "-C ") || strings.HasPrefix(rest, "-c ")) {
			item.option, rest = rest[:2], strings.TrimSpace(rest[3:])
		}
		item.hash, item.subject, _ = strings.Cut(rest, " ")
		// Git writes "pick <hash> # <subject>" in the lists it saves; the "# " is only decoration.
		item.subject = strings.TrimPrefix(strings.TrimSpace(item.subject), "# ")
		items = append(items, item)
	}
	return items
}

// formatRebaseTodo writes items back in the format Git reads.
func formatRebaseTodo(items []rebaseTodoItem) string {
	var b strings.Builder
	for _, item := range items {
		parts := []string{item.action}
		if rebaseActionTakesCommit(item.action) {
			parts = append(parts, item.option, item.hash, item.subject)
		} else {
			parts = append(parts, item.arg)
		}
		var kept []string
		for _, p := range parts {
			if p != "" {
				kept = append(kept, p)
			}
		}
		b.WriteString(strings.Join(kept, " ") + "\n")
	}
	return b.String()
}
