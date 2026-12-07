// merge.go - `ezgit merge`: brings another branch's commits into the branch you're on.
//
//	ezgit merge                  drift check: are you behind your upstream (or the trunk)? offer to merge
//	ezgit merge feature/x        preview, then merge, a named branch (local, or <remote>/<name>)
//	ezgit merge --pick           choose the branch to merge from a list
//	ezgit merge x --squash       stage x's changes as one new commit instead of joining its history
//	ezgit merge --continue       finish a merge once every conflict is resolved and staged
//	ezgit merge --abort          cancel a merge in progress and go back to how things were before it
//
// The drift check is also what `ezgit commit` runs before committing: commit calls resolveMerge
// directly and acts on the mergeStatus it returns. Port of Resolve-GitMerge.ps1.
package commands

import (
	git "ezgit/internal/git"
	"ezgit/internal/ui"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// mergeStatus is the outcome of one step of the merge workflow. It is a named string type (rather
// than a plain string) so the compiler stops us from mixing it up with other strings by accident.
type mergeStatus string

// Outcomes of resolveMerge. A caller stops on QUIT, CONFLICT, BLOCKED or ERROR.
const (
	mergeOK       mergeStatus = "OK"       // nothing blocking; carry on
	mergeContinue mergeStatus = "CONTINUE" // a merge was skipped or declined; carry on
	mergeQuit     mergeStatus = "QUIT"     // the person chose to stop
	mergeConflict mergeStatus = "CONFLICT" // git stopped with conflicts to resolve
	mergeBlocked  mergeStatus = "BLOCKED"  // uncommitted changes are in the way
	mergeError    mergeStatus = "ERROR"    // something failed; a message has been printed
)

// Internal outcomes used between the helpers below; resolveMerge never returns these.
const (
	mergeDone    mergeStatus = "MERGED" // git merge succeeded
	mergeClean   mergeStatus = "CLEAN"  // no uncommitted changes clash with the merge
	mergeStashed mergeStatus = "STASH"  // changes were stashed, so go ahead and merge
	mergeAnyway  mergeStatus = "MERGE"  // the person chose to merge despite the clash
)

// stops reports whether a status means the whole workflow should stop here.
func (s mergeStatus) stops() bool {
	return s == mergeQuit || s == mergeConflict || s == mergeBlocked || s == mergeError
}

var (
	// the lines Git writes around a conflict; "|||||||" starts the common-ancestor section that the
	// diff3 and zdiff3 conflict styles (merge.conflictStyle) add between the two sides
	//
	// the capture is greedy so a name containing an apostrophe (e.g. "it's") still matches in full:
	// the line has only one closing quote to match against, right before " into <branch>" or the end
	mergeMsgBranch = regexp.MustCompile(`Merge (?:branch|tag|remote-tracking branch|commit) '(.*)'`)
)

// ---------- building a merge ----------

// mergeRequest describes one `git merge`. The zero value with a branch set is a plain
// `git merge <branch>`, which fast-forwards when it can and makes a merge commit when it can't.
type mergeRequest struct {
	branch   string // what to merge in, e.g. "feature/x" or "origin/main"
	squash   bool   // --squash: stage the combined changes without committing or linking history
	noFF     bool   // --no-ff: always create a merge commit, even if a fast-forward is possible
	ffOnly   bool   // --ff-only: refuse unless the branch can simply move forward
	noCommit bool   // --no-commit: merge, but stop before committing so the result can be reviewed
}

// args turns the request into git arguments, with options before the branch name.
func (m mergeRequest) args() []string {
	args := []string{"merge"}
	if m.squash {
		args = append(args, "--squash")
	}
	if m.noFF {
		args = append(args, "--no-ff")
	}
	if m.ffOnly {
		args = append(args, "--ff-only")
	}
	if m.noCommit {
		args = append(args, "--no-commit")
	}
	if m.branch != "" {
		args = append(args, m.branch)
	}
	return args
}

// hasOptions reports whether any of the merge style options are switched on.
func (m mergeRequest) hasOptions() bool {
	return m.squash || m.noFF || m.ffOnly || m.noCommit
}

// problem explains why the options can't be used together, or returns "" when they can. Git
// would refuse these combinations too, but this way the person gets a plain-English reason.
func (m mergeRequest) problem() string {
	switch {
	case m.squash && m.noFF:
		return "--squash and --no-ff can't be used together: a squash never creates a merge commit"
	case m.ffOnly && m.noFF:
		return "--ff-only and --no-ff can't be used together: one forbids a merge commit, the other forces one"
	}
	return ""
}

// runMergeRequest runs the merge with Git's own output visible. It returns mergeDone, or
// mergeConflict/mergeError when Git stopped (instructions have been printed).
func runMergeRequest(root string, m mergeRequest) mergeStatus {
	args := m.args()
	fmt.Println()
	ui.Say("DarkGray", fmt.Sprintf("Merging changes from %s: %s", m.branch, ui.DisplayCommand(args)))
	if !git.RunGit(root, args...) {
		return showMergeConflicts(root, m.branch)
	}
	switch {
	case m.squash:
		ui.Say("Green", "Squash prepared, no conflicts detected. The changes are staged but not committed yet.")
	case m.noCommit:
		ui.Say("Green", "Merge prepared without committing, no conflicts detected.")
	default:
		ui.Say("Green", "Merge successful, no conflicts detected.")
	}
	return mergeDone
}

// ---------- finding the branch ----------

// splitRemoteRef splits "origin/feature/x" into ("origin", "feature/x") when the first part names a
// configured remote. For anything else remote is "" and branch is the name unchanged. The longest
// matching remote wins, so a remote called "team/a" beats one called "team".
func splitRemoteRef(name string, remotes []string) (remote, branch string) {
	for _, r := range remotes {
		if strings.HasPrefix(name, r+"/") && len(r) > len(remote) {
			remote = r
		}
	}
	if remote == "" {
		return "", name
	}
	return remote, name[len(remote)+1:]
}

// commitNoun returns "commit" or "commits" so drift-check messages read naturally for one commit.
func commitNoun(n int) string {
	if n == 1 {
		return "commit"
	}
	return "commits"
}

// isRemoteRef reports whether name is a remote-tracking ref such as "origin/main", as opposed to a
// plain local branch name (which trunk.RemoteName can also be, when the repository has no remote).
func isRemoteRef(name string, remotes []git.RemoteInfo) bool {
	remote, _ := splitRemoteRef(name, git.RemoteNames(remotes))
	return remote != ""
}

// resolveMergeTarget turns what the person typed into a name Git can merge. A name that already
// starts with a remote ("origin/x") is used as given. Otherwise both "x" and "<default remote>/x"
// are tried: preferRemote decides which is tried first. ok is false when neither exists.
func resolveMergeTarget(root, name string, remotes []git.RemoteInfo, preferRemote bool) (ref string, ok bool) {
	candidates := []string{name}
	if remote, _ := splitRemoteRef(name, git.RemoteNames(remotes)); remote == "" {
		if def := chooseFetchRemote(remotes, ""); def != "" {
			if preferRemote {
				candidates = []string{def + "/" + name, name}
			} else {
				candidates = append(candidates, def+"/"+name)
			}
		}
	}
	for _, c := range candidates {
		// ^{commit} makes sure the name points at a commit (not, say, a tree or a blob).
		if git.IsCommit(root, c) {
			return c, true
		}
	}
	return "", false
}

// ---------- conflicts ----------

// showMergeConflicts prints how to resolve conflicts. Returns CONFLICT, or ERROR when git aborted
// the merge before it created any conflicts.
func showMergeConflicts(root, branchName string) mergeStatus {
	op := git.OpMerge
	// a squash never records MERGE_HEAD, so --continue/--abort can't finish or cancel it
	if state, _ := git.ReadRepoState(root); state.Operation() != git.OpMerge {
		op = git.OpNone
	}
	if !showConflicts(root, op, branchName) {
		fmt.Println("Git aborted the merge before it could start. No conflict markers were created.")
		return mergeError
	}
	return mergeConflict
}

// mergeIncomingName works out which branch an in-progress merge is bringing in, so the conflict
// instructions can name it. It tries Git's prepared commit message, then `git name-rev`, and
// finally uses fallback.
func mergeIncomingName(root, gitDir, fallback string) string {
	incoming := ""
	if msg, err := os.ReadFile(filepath.Join(gitDir, "MERGE_MSG")); err == nil {
		if m := mergeMsgBranch.FindStringSubmatch(string(msg)); m != nil {
			incoming = m[1]
		}
	}
	if strings.TrimSpace(incoming) == "" {
		nameRev, _ := git.Git(root, "name-rev", "--name-only", "MERGE_HEAD")
		incoming = strings.TrimSpace(nameRev)
	}
	incoming = strings.TrimPrefix(incoming, "remotes/")
	// "HEAD" or "origin/HEAD" says nothing about which branch is coming in, so use the fallback.
	if incoming == "HEAD" || strings.HasSuffix(incoming, "/HEAD") || strings.TrimSpace(incoming) == "" {
		incoming = fallback
	}
	return incoming
}

// ---------- the drift check ----------

// resolveDirtyBeforeMerge is the pre-merge check for when you are behind but have uncommitted
// changes. Returns CLEAN (safe to go ahead), STASH, MERGE, CONTINUE, QUIT or ERROR.
func resolveDirtyBeforeMerge(root, branch string) mergeStatus {
	dirty, clash, problem := git.MergeOverlap(root, branch)
	if problem != "" {
		ui.ErrBlock("Error: " + problem + " Aborting.")
		return mergeError
	}
	if len(dirty) == 0 {
		return mergeClean
	}
	if len(clash) == 0 {
		fmt.Println()
		ui.Say("DarkGray", fmt.Sprintf("You are behind '%s', but none of your %d uncommitted file(s) overlap with its incoming changes, so merging is safe.", branch, len(dirty)))
		return mergeClean
	}

	ui.Say("Yellow", fmt.Sprintf("You are behind '%s' and currently have uncommitted changes in %d file(s) that '%s' also touches:", branch, len(clash), branch))
	for _, e := range clash {
		ui.Say("DarkGray", " - "+e.Path)
	}
	fmt.Println()
	ui.Say("Yellow", "A merge is likely to be blocked until these are staged, committed, or stashed.")

	line, gotInput := ui.Prompt("Input 'm' to attempt to merge without stashing your changes, 's' to stash your changes and then merge, 'c' to continue " +
		"checking for drift and to skip this merge for now, or 'q' to quit, and press enter")
	choice := strings.ToLower(strings.TrimSpace(line))
	if !gotInput {
		choice = "q"
	}
	fmt.Println()
	switch choice {
	case "q":
		fmt.Println("Quit.")
		fmt.Println()
		return mergeQuit
	case "c":
		ui.Say("DarkGray", fmt.Sprintf("Continuing drift checks, skipped merge from '%s' due to uncommitted changes.", branch))
		return mergeContinue
	case "s":
		if !stashPush(root, true, true, "ezgit merge auto-stash before merge from "+branch) {
			ui.Say("Yellow", fmt.Sprintf("Failed to stash local changes. Skipping merge from '%s' for now.", branch))
			return mergeContinue
		}
		stashOut, _ := git.Git(root, "stash", "list", "-1", "--format=%gd")
		stashName := strings.TrimSpace(stashOut)
		if stashName == "" {
			ui.Say("Yellow", "Stash command reported success but created no stash entry; nothing to restore later.")
			return mergeContinue
		}
		fmt.Println("Local changes stashed.")
		fmt.Println("After the merge is complete, restore your changes by running:")
		ui.Say("Magenta", "git stash pop "+stashName)
		return mergeStashed
	case "m":
		fmt.Println("Attempting merge with uncommitted changes.")
		return mergeAnyway
	}
	ui.ErrBlock(fmt.Sprintf("Error: Invalid input '%s'. Expected 'm', 'c', 's', or 'q'. Aborting.", choice))
	return mergeQuit
}

// inspectMergeDiff opens `ezgit diff` comparing the two branch tips, so you can look before merging.
func inspectMergeDiff(branch string) {
	args := []string{"--no-tip", "--direct", branch}
	ui.Say("DarkGray", "Inspecting changes: ezgit diff "+strings.Join(args, " "))
	RunDiff(args)
	fmt.Println()
}

// offerMerge handles being behind `branch`: checks the working tree, asks what to do, and merges.
// It returns a status when the drift check must stop here, or "" to carry on. Branches that were
// skipped are added to blocked (uncommitted changes in the way) or declined (you said no).
func offerMerge(root, branch, mergePrompt string, announceSkip bool, blocked, declined *[]string) mergeStatus {
	// merge runs the merge. The working tree was already checked (or stashed) by
	// resolveDirtyBeforeMerge, so it isn't read again here.
	merge := func() mergeStatus {
		if res := runMergeRequest(root, mergeRequest{branch: branch}); res.stops() {
			return res
		}
		return ""
	}

	switch resolveDirtyBeforeMerge(root, branch) {
	case mergeQuit:
		return mergeQuit
	case mergeError:
		return mergeError
	case mergeStashed, mergeAnyway:
		return merge()
	case mergeContinue:
		if announceSkip {
			ui.Say("DarkGray", fmt.Sprintf("Skipping merge from '%s' due to uncommitted changes, continuing drift checks.", branch))
		}
		*blocked = append(*blocked, branch)
	case mergeClean:
		choice := ""
		for {
			line, gotInput := ui.Prompt(mergePrompt)
			choice = strings.TrimSpace(line)
			if !gotInput {
				choice = "q"
			}
			fmt.Println()
			if !strings.EqualFold(choice, "d") {
				break
			}
			inspectMergeDiff(branch)
		}
		switch {
		case strings.EqualFold(choice, "q"):
			fmt.Println("Quit.")
			fmt.Println()
			return mergeQuit
		case strings.EqualFold(choice, "y"):
			return merge()
		default:
			ui.Say("DarkGray", fmt.Sprintf("Skipping merge from '%s' for now.", branch))
			*declined = append(*declined, branch)
		}
	}
	return ""
}

// sortedUnique returns the distinct values, sorted without regard to case.
func sortedUnique(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range values {
		if !seen[strings.ToLower(v)] {
			seen[strings.ToLower(v)] = true
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

// resolveMerge is the drift check and merge helper. `embedded` is true when another command (commit)
// is calling it: the tip and the closing blank line are then left out. Returns one of the merge*
// status constants.
func resolveMerge(o options, root string, fetch bool, branchTarget string, embedded bool) mergeStatus {
	// HEAD doesn't exist between `git init` and the first commit, so there is no history to compare
	if !git.HasCommits(root) {
		ui.Say("Yellow", "This repository has no commits yet, so there is no branch history to check for drift.")
		fmt.Println("Skipping the drift check so you can create the first commit.")
		return mergeOK
	}

	if !embedded {
		showTip(o, "Merging combines another branch's changes into the one you're on, resolving what it can automatically.\n"+
			"This command checks how far behind you are, merges in the changes, and flags any conflicts for you to resolve.\n"+
			"To merge a particular branch instead, run: ezgit merge <branch>")
	}

	// --- resolve state: establish the current branch, trunk, and repository metadata.
	currentBranch := git.CheckedOutBranch(root)
	targetSpecified := strings.TrimSpace(branchTarget) != ""
	trunk := git.ResolveTrunk(root)
	mainBranch, remoteMain := "", ""
	if trunk.Ok {
		mainBranch, remoteMain = trunk.Name, trunk.RemoteName
	}
	state, _ := git.ReadRepoState(root)

	// --- a merge already in progress is its own situation: handle it and stop
	if state.Merging {
		fmt.Println(state.GitDir + "/MERGE_HEAD exists therefore a merge is currently in progress")
		ui.Say("DarkGray", "Identifying unmerged files: git diff --name-only --diff-filter=U")
		unmerged, _ := unmergedPaths(root)

		if len(unmerged) > 0 {
			if len(filesWithConflictMarkers(root, unmerged)) > 0 {
				// name the incoming branch so the instructions say which marker to look for
				fallback := remoteMain
				if fallback == "" {
					short, _ := git.Git(root, "rev-parse", "--short", "MERGE_HEAD")
					fallback = strings.TrimSpace(short)
				}
				showMergeConflicts(root, mergeIncomingName(root, state.GitDir, fallback))
				return mergeConflict
			}
			fmt.Println()
			fmt.Println("No conflict markers found in unmerged files.")
		} else {
			fmt.Println()
			fmt.Println("No files have unresolved conflicts.")
		}

		// both resolved cases land here: the merge just needs committing to finish
		fmt.Println()
		fmt.Println("Conflicts appear resolved. Stage any remaining files and commit to finish the merge, for example via:")
		if embedded {
			ui.Say("Magenta", "ezgit commit")
		} else {
			ui.Say("Magenta", "ezgit merge --continue")
		}
		fmt.Println()
		return mergeOK
	}

	// --- a rebase, cherry-pick, revert or bisect is half-finished: merging now would tangle it
	if op := state.Operation(); op != git.OpNone {
		ui.Say("Yellow", fmt.Sprintf("A %s is in progress, so the drift check is skipped until it is finished.", op))
		return mergeOK
	}

	// --- work out what to compare against: the named branch, else your upstream, else the trunk
	remotes, _ := git.ListRemotes(root)
	upstream := git.UpstreamOf(root, currentBranch)
	switch {
	case targetSpecified:
		// resolved below, after any fetch, because the remote copy may only exist once fetched
	case upstream != "":
		branchTarget = upstream
	default:
		branchTarget = remoteMain
	}

	if strings.TrimSpace(branchTarget) == "" {
		ui.ErrBlock("Error: could not determine a target branch. " + trunk.Err + " Specify --branch-target and try again. Aborting.")
		return mergeError
	}

	// --- fetch only the remote the target lives on (or the default remote for a local target)
	if fetch {
		remote, _ := splitRemoteRef(branchTarget, git.RemoteNames(remotes))
		if remote == "" {
			remote = chooseFetchRemote(remotes, "")
		}
		request := fetchRequest{remote: remote, quiet: true}
		if remote == "" {
			request = fetchRequest{all: true, quiet: true}
		}
		if !runFetch(root, "Fetching updates", request) {
			ui.Say("Yellow", "Warning: the fetch failed, so the drift check below may use out-of-date remote branches.")
		}
	}

	if targetSpecified {
		// a drift check compares with the shared copy, so "main" means origin/main when that exists
		resolved, ok := resolveMergeTarget(root, branchTarget, remotes, true)
		if !ok {
			ui.ErrBlock(fmt.Sprintf("Error: Could not find '%s'. Check the branch name or run with --fetch if it exists on a remote. Aborting.", branchTarget))
			return mergeError
		}
		branchTarget = resolved
	} else if !git.RefExists(root, branchTarget) {
		ui.Say("Yellow", "No upstream or remote trunk branch is available, so there is nothing to check for drift.")
		fmt.Println("Continuing with this local repository. You can add a remote later with:")
		ui.Say("Magenta", "git remote add origin <repository-url>")
		fmt.Println()
		return mergeOK
	}

	var blocked, declined []string

	ui.Say("DarkGray", fmt.Sprintf("Checking drift from upstream repo: git rev-list --left-right --count \"HEAD...%s\"", branchTarget))
	_, behind, ok := git.AheadBehind(root, "HEAD", branchTarget)
	if !ok {
		ui.ErrBlock(fmt.Sprintf("Error: Could not compare against '%s' it may not exist locally. Try running with --fetch, or check for a typo. Aborting.", branchTarget))
		return mergeError
	}
	if behind > 0 {
		fmt.Println()
		target := "its remote counterpart (" + branchTarget + ")"
		if !isRemoteRef(branchTarget, remotes) {
			target = "your local branch (" + branchTarget + ")"
		}
		ui.Say("Yellow", fmt.Sprintf("Your branch is %d %s behind %s.", behind, commitNoun(behind), target))
		question := fmt.Sprintf("Merge from %s? Input 'y' for yes, 'n' for no, 'd' to inspect changes, or 'q' to quit, and press enter", branchTarget)
		if stop := offerMerge(root, branchTarget, question, true, &blocked, &declined); stop != "" {
			return stop
		}
	}

	// --- optionally check trunk drift as well
	if trunk.Ok && !strings.EqualFold(branchTarget, remoteMain) && !strings.EqualFold(currentBranch, mainBranch) {
		ui.Say("DarkGray", fmt.Sprintf("Checking drift from main: git rev-list --left-right --count \"HEAD...%s\"", remoteMain))
		if _, mainBehind, ok := git.AheadBehind(root, "HEAD", remoteMain); !ok {
			fmt.Println()
			ui.Say("Yellow", fmt.Sprintf("Could not compare against HEAD..'%s' because the trunk ref is not available locally. Skipping the optional trunk drift check.", remoteMain))
		} else if mainBehind > 0 {
			question := fmt.Sprintf("Merge updates from %s? Input 'y' for yes, 'n' for no, 'd' to inspect changes, or 'q' to quit, and press enter", remoteMain)
			if stop := offerMerge(root, remoteMain, question, false, &blocked, &declined); stop != "" {
				return stop
			}
		}
	}

	// --- final report
	if len(blocked) > 0 || len(declined) > 0 {
		blockedUnique, declinedUnique := sortedUnique(blocked), sortedUnique(declined)
		fmt.Println()
		if len(blockedUnique) > 0 {
			ui.Say("Yellow", "Drift check complete. The following branches could not be merged due to uncommitted changes:")
			for _, b := range blockedUnique {
				fmt.Println(" - " + b)
			}
			fmt.Println()
			fmt.Println("To merge these updates, commit your changes and then run the drift check again:")
			ui.Say("Magenta", "ezgit commit")
			ui.Say("Magenta", "ezgit merge")
			fmt.Println()
			fmt.Println("Or, to merge without committing, stash your changes first, and then run the drift check again:")
			ui.Say("Magenta", "ezgit stash")
			ui.Say("Magenta", "ezgit merge")
		}
		if len(declinedUnique) > 0 {
			if len(blockedUnique) > 0 {
				fmt.Println()
			}
			fmt.Println("Drift check complete. You chose not to merge updates from the following branch(es):")
			for _, b := range declinedUnique {
				fmt.Println(" - " + b)
			}
			fmt.Println()
			fmt.Println("When you'd like to pull them into this branch, run:")
			ui.Say("Magenta", "ezgit merge")
		}
		fmt.Println()
		return mergeContinue
	}

	fmt.Println()
	fmt.Println("Drift check and merge resolution complete, no blocking issues detected.")
	if !embedded {
		fmt.Println()
	}
	return mergeOK
}

// ---------- merging a named branch ----------

// mergePreviewLimit is how many incoming commits and files the preview lists before summarising.
const mergePreviewLimit = 20

// pickMergeBranch shows the local and remote branches (except the one you're on) and lets you
// choose one. It returns the chosen ref, or ok=false with an exit code when there is nothing to do.
func pickMergeBranch(root, into string) (ref string, code int, ok bool) {
	return pickOtherBranch(root, "Branches you can merge into "+into+":", "There are no other branches to merge from.")
}

// pickOtherBranch lists every local and remote branch except the current one under title, and
// lets you choose one. none is printed when there are no other branches.
func pickOtherBranch(root, title, none string) (ref string, code int, ok bool) {
	choices, listed := branchChoices(root)
	if !listed {
		ui.ErrBlock("Error: failed to list branches. Aborting.")
		return "", 1, false
	}
	// slices.DeleteFunc removes every item for which the function returns true.
	choices = slices.DeleteFunc(choices, func(b git.BranchItem) bool { return b.Current })
	if len(choices) == 0 {
		fmt.Println()
		fmt.Println(none)
		fmt.Println()
		return "", 0, false
	}
	chosen, selected := selectBranch(choices, title, choices[0].Name, false, false, true)
	if !selected {
		fmt.Println("Quit.")
		return "", 0, false
	}
	fmt.Println()
	return chosen.Ref, 0, true
}

// previewMerge lists the commits and files that the merge will bring in. Files you have also
// changed (but not committed) are flagged. It returns false if git failed.
func previewMerge(root, branch string, behind int) bool {
	fmt.Println()
	shown := min(behind, mergePreviewLimit)
	if !previewCommitList(root, shown, behind, "HEAD.."+branch, fmt.Sprintf("Commits %s will bring in, newest first (%d):", branch, behind)) {
		return false
	}

	files, problem := git.IncomingMergeFiles(root, branch)
	if problem != "" {
		ui.Say("Yellow", problem+" Skipping the file preview.")
		return true
	}
	if len(files) == 0 {
		return true
	}
	dirty, _ := git.ReadStatus(root)
	clashing := map[string]bool{}
	for _, e := range git.Overlapping(dirty, files) {
		clashing[strings.ToLower(e.Path)] = true
	}
	rows := make([][]ui.Cell, 0, min(len(files), mergePreviewLimit))
	for _, f := range files[:min(len(files), mergePreviewLimit)] {
		note := ""
		if clashing[strings.ToLower(f)] {
			note = "you have uncommitted changes here too"
		}
		rows = append(rows, []ui.Cell{{filepath.FromSlash(f), ""}, {note, "Yellow"}})
	}
	fmt.Println()
	ui.Table(fmt.Sprintf("Files the merge will change (%d):", len(files)), []string{"File", "Note"}, rows, false)
	if len(files) > mergePreviewLimit {
		ui.Say("DarkGray", fmt.Sprintf("... and %d more.", len(files)-mergePreviewLimit))
	}
	return true
}

// describeMerge explains, in plain English, what kind of merge is about to happen.
func describeMerge(m mergeRequest, into string, ahead int) string {
	var text string
	switch {
	case m.squash:
		text = fmt.Sprintf("Squash: every change from %s will be staged on %s as one set, ready for you to commit. %s's history won't be linked to %s.", m.branch, into, m.branch, into)
	case ahead == 0 && !m.noFF:
		text = fmt.Sprintf("Fast-forward: %s has no commits of its own since %s split off, so it will simply move up to match it. No merge commit is needed.", into, m.branch)
	case ahead == 0:
		text = fmt.Sprintf("Merge commit (--no-ff): a fast-forward was possible, but a merge commit will record that %s was merged in.", m.branch)
	default:
		text = fmt.Sprintf("Merge commit: %s and %s both have new commits, so Git will create a merge commit that joins them.", into, m.branch)
	}
	// --no-commit only has something to stop for when a merge commit will actually be made; a
	// true fast-forward moves the branch pointer straight away, with nothing left to review
	if m.noCommit && !m.squash && !(ahead == 0 && !m.noFF) {
		text += " With --no-commit, Git stops before committing so you can review the result first."
	}
	return text
}

// mergeBranch is `ezgit merge <branch>` (or --pick): it checks it is safe to merge, previews what
// will come in, asks for confirmation, merges, and explains what to do next. Returns an exit code.
func mergeBranch(o options, root string, req mergeRequest, fetch bool) int {
	showTip(o, "Merging brings another branch's commits into the one you're on.\n"+
		"This command previews what will come in, then merges it and walks you through any conflicts.")

	// 1. there must be a commit to merge into, and no other operation half-finished
	if !git.HasCommits(root) {
		ui.ErrBlock("Error: this repository has no commits yet, so there is nothing to merge into. Make a first commit, then try again.")
		return 1
	}
	if !refuseDuringOperation(root, "starting a merge") {
		return 1
	}
	into := git.CheckedOutBranch(root)
	if into == "" {
		into = "HEAD (detached)"
	}

	// 2. optionally fetch first: the remote named in the branch, otherwise the default remote
	remotes, _ := git.ListRemotes(root)
	if fetch {
		remote, _ := splitRemoteRef(req.branch, git.RemoteNames(remotes))
		if remote == "" {
			remote = chooseFetchRemote(remotes, "")
		}
		if remote == "" {
			ui.Say("Yellow", "There is no remote to fetch from, so merging from the branches already here.")
		} else if !runFetch(root, "Fetching the latest commits", fetchRequest{remote: remote, quiet: true}) {
			ui.Say("Yellow", "Warning: the fetch failed, so the merge below may use out-of-date remote branches.")
		}
	}

	// 3. which branch? ask when none was named
	if req.branch == "" {
		ref, code, picked := pickMergeBranch(root, into)
		if !picked {
			return code
		}
		req.branch = ref
	}
	resolved, ok := resolveMergeTarget(root, req.branch, remotes, false)
	if !ok {
		ui.ErrBlock(fmt.Sprintf("Error: could not find a branch or commit called '%s'. Check the name, or add --fetch if it only exists on the remote. Aborting.", req.branch))
		return 1
	}
	req.branch = resolved

	// 4. is there anything to merge, and can it be done the way that was asked?
	ahead, behind, ok := git.AheadBehind(root, "HEAD", req.branch)
	if !ok {
		ui.ErrBlock(fmt.Sprintf("Error: could not compare %s with '%s'. Aborting.", into, req.branch))
		return 1
	}
	if behind == 0 {
		fmt.Println()
		ui.Say("Green", fmt.Sprintf("Already up to date: %s has no commits that %s doesn't already have.", req.branch, into))
		fmt.Println()
		return 0
	}
	if req.ffOnly && ahead > 0 {
		ui.ErrBlock(fmt.Sprintf("Error: can't fast-forward: %s has %d commit(s) that %s doesn't. Drop --ff-only to create a merge commit instead. Aborting.", into, ahead, req.branch))
		return 1
	}

	// 5. preview, then refuse if uncommitted changes are in the way
	if !previewMerge(root, req.branch, behind) {
		return 1
	}
	_, clash, problem := git.MergeOverlap(root, req.branch)
	if problem != "" {
		ui.ErrBlock("Error: " + problem + " Aborting.")
		return 1
	}
	if len(clash) > 0 {
		fmt.Println()
		ui.Say("Yellow", fmt.Sprintf("Merging blocked: you have uncommitted changes in %d file(s) that '%s' also touches (flagged above).", len(clash), req.branch))
		fmt.Println("Commit them (ezgit commit) or put them aside (ezgit stash), then run this again.")
		fmt.Println()
		return 1
	}
	fmt.Println()
	ui.Say("Gray", describeMerge(req, into, ahead))
	fmt.Println()

	// 6. confirm; 'd' opens the diff and then asks again
	for {
		line, got := ui.Prompt(fmt.Sprintf("Merge %s into %s? Input 'y' for yes, 'd' to inspect the differences, or 'q' to quit, and press enter", req.branch, into))
		choice := strings.ToLower(strings.TrimSpace(line))
		fmt.Println()
		if !got || choice == "q" || choice == "n" {
			fmt.Println("Quit. Nothing was merged.")
			fmt.Println()
			return 0
		}
		if choice == "y" {
			break
		}
		if choice != "d" {
			ui.ErrBlock(fmt.Sprintf("Error: Invalid input '%s'. Expected 'y', 'd', or 'q'. Aborting.", choice))
			return 1
		}
		inspectMergeDiff(req.branch)
	}

	// 7. merge and explain what happens next
	if runMergeRequest(root, req) != mergeDone {
		return 1
	}
	fmt.Println()
	switch state, _ := git.ReadRepoState(root); {
	case req.squash:
		fmt.Println("Review the staged changes, then commit them as one commit by running:")
		ui.Say("Magenta", "ezgit commit")
	case state.Merging:
		// --no-commit stops with MERGE_HEAD in place (a fast-forward has nothing to stop for)
		fmt.Println("Review the result, then finish the merge by running:")
		ui.Say("Magenta", "ezgit merge --continue")
		fmt.Println("Or cancel it by running:")
		ui.Say("Magenta", "ezgit merge --abort")
	}
	fmt.Println()
	return 0
}

// ---------- finishing or cancelling a merge ----------

// abortMerge is `ezgit merge --abort`: it cancels the merge in progress.
func abortMerge(root string) int {
	state, ok := git.ReadRepoState(root)
	if !ok {
		ui.ErrBlock("Error: could not read the repository state. Aborting.")
		return 1
	}
	if state.Operation() != git.OpMerge {
		fmt.Println()
		ui.Say("Yellow", "There is no merge in progress, so there is nothing to abort.")
		fmt.Println()
		return 1
	}
	args := git.OpMerge.Args(git.StepAbort)
	fmt.Println()
	ui.Say("DarkGray", "Cancelling the merge: "+ui.DisplayCommand(args))
	if !git.RunGit(root, args...) {
		ui.ErrBlock("Error: git could not abort the merge. Aborting.")
		return 1
	}
	ui.Say("Green", "Merge cancelled. Your branch is back to how it was before the merge started.")
	fmt.Println()
	return 0
}

// continueMerge is `ezgit merge --continue`: once every conflict is resolved and staged, it
// commits the merge. It refuses while files are unresolved or still contain conflict markers.
func continueMerge(root string) int {
	state, ok := git.ReadRepoState(root)
	if !ok {
		ui.ErrBlock("Error: could not read the repository state. Aborting.")
		return 1
	}
	if state.Operation() != git.OpMerge {
		fmt.Println()
		ui.Say("Yellow", "There is no merge in progress, so there is nothing to finish.")
		fmt.Println()
		return 1
	}

	if !readyToContinue(root, git.OpMerge) {
		return 1
	}

	args := git.OpMerge.Args(git.StepContinue)
	fmt.Println()
	ui.Say("DarkGray", "Finishing the merge: "+ui.DisplayCommand(args))
	if !git.RunGit(root, args...) {
		ui.ErrBlock("Error: git could not commit the merge. Aborting.")
		return 1
	}
	ui.Say("Green", "Merge complete.")
	fmt.Println()
	return 0
}

// ---------- command ----------

// runMerge parses merge options and chooses between the drift check, merging a named branch,
// and finishing or cancelling a merge in progress. Returns the process exit code.
func RunMerge(args []string) int {
	fs, o := flagsFor("merge", "[branch]")
	fetch := fs.Bool("fetch", false, "fetch from the remote first, so you merge its latest commits")
	target := fs.String("branch-target", "", "drift check: branch to compare against (default: your upstream, then the trunk branch)")
	pick := fs.Bool("pick", false, "choose the branch to merge from a list")
	squash := fs.Bool("squash", false, "stage the branch's changes as one new commit instead of joining its history")
	noFF := fs.Bool("no-ff", false, "always create a merge commit, even when a fast-forward is possible")
	ffOnly := fs.Bool("ff-only", false, "only merge if your branch can simply move forward (no merge commit)")
	noCommit := fs.Bool("no-commit", false, "merge, but stop before committing so you can review the result")
	abort := fs.Bool("abort", false, "cancel the merge in progress and go back to how things were before it")
	cont := fs.Bool("continue", false, "finish the merge in progress once every conflict is resolved and staged")
	// logParseArgs lets flags come before or after the branch name: `ezgit merge x --squash` works.
	pos, code, ok := logParseArgs(fs, args, 1)
	if !ok {
		return code
	}

	req := mergeRequest{squash: *squash, noFF: *noFF, ffOnly: *ffOnly, noCommit: *noCommit}
	if len(pos) > 0 {
		req.branch = strings.TrimSpace(pos[0])
	}
	switch {
	case *abort && *cont:
		return usageError(*o, "--abort and --continue can't be used together")
	case (*abort || *cont) && (req.branch != "" || *pick || *target != "" || *fetch || req.hasOptions()):
		return usageError(*o, "--abort and --continue don't take a branch or other options")
	case req.branch != "" && *target != "":
		return usageError(*o, "give either a branch to merge or --branch-target, not both")
	case *pick && (req.branch != "" || *target != ""):
		return usageError(*o, "--pick chooses the branch from a list, so don't name one as well")
	case req.hasOptions() && req.branch == "" && !*pick:
		return usageError(*o, "--squash, --no-ff, --ff-only and --no-commit need a branch to merge (or --pick)")
	}
	if p := req.problem(); p != "" {
		return usageError(*o, p)
	}

	root := preflight()
	switch {
	case *abort:
		return abortMerge(root)
	case *cont:
		return continueMerge(root)
	case req.branch == "" && !*pick:
		switch resolveMerge(*o, root, *fetch, *target, false) {
		case mergeOK, mergeContinue, mergeQuit:
			return 0
		}
		return 1
	}
	return mergeBranch(*o, root, req, *fetch)
}
