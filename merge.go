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
package main

import (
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
	conflictMarker = regexp.MustCompile(`(?m)^(<<<<<<<|\|\|\|\|\|\|\||=======|>>>>>>>)`)
	mergeMsgBranch = regexp.MustCompile(`Merge (?:branch|remote-tracking branch|commit) '(.*?)'`)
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
	say("DarkGray", fmt.Sprintf("Merging changes from %s: %s", m.branch, displayCommand(args)))
	if !runGit(root, args...) {
		return showMergeConflicts(root, m.branch)
	}
	switch {
	case m.squash:
		say("Green", "Squash prepared, no conflicts detected. The changes are staged but not committed yet.")
	case m.noCommit:
		say("Green", "Merge prepared without committing, no conflicts detected.")
	default:
		say("Green", "Merge successful, no conflicts detected.")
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

// resolveMergeTarget turns what the person typed into a name Git can merge. A name that already
// starts with a remote ("origin/x") is used as given. Otherwise both "x" and "<default remote>/x"
// are tried: preferRemote decides which is tried first. ok is false when neither exists.
func resolveMergeTarget(root, name string, remotes []remoteInfo, preferRemote bool) (ref string, ok bool) {
	candidates := []string{name}
	if remote, _ := splitRemoteRef(name, remoteNames(remotes)); remote == "" {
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
		if isCommit(root, c) {
			return c, true
		}
	}
	return "", false
}

// ---------- the working tree ----------

// incomingMergeFiles lists the files changed on `branch` since it diverged from HEAD. Those are the
// only files a merge could overwrite; diffing against HEAD would also list everything your own
// branch has changed.
func incomingMergeFiles(root, branch string) (files []string, problem string) {
	base, ok := mergeBase(root, "HEAD", branch)
	var raw string
	if ok {
		raw, ok = git(root, "diff", "--name-only", "-z", base, branch)
	} else {
		// no shared history (or merge-base failed): fall back to what branch has that HEAD hasn't
		raw, ok = git(root, "diff", "--name-only", "-z", "HEAD.."+branch)
	}
	if !ok {
		return nil, fmt.Sprintf("Could not determine files changed on '%s'.", branch)
	}
	for _, f := range strings.Split(raw, "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, ""
}

// overlapping returns the dirty files that the incoming files would also change.
func overlapping(dirty []entry, incoming []string) []entry {
	set := map[string]bool{}
	for _, f := range incoming {
		set[strings.ToLower(f)] = true
	}
	var out []entry
	for _, e := range dirty {
		if set[strings.ToLower(e.path)] {
			out = append(out, e)
		}
	}
	return out
}

// mergeOverlap finds which uncommitted files `branch` would also change. dirty is every uncommitted
// file and clash is the subset the merge touches. problem is set when git failed; the incoming file
// list is only worked out when there is something dirty to compare it with.
func mergeOverlap(root, branch string) (dirty, clash []entry, problem string) {
	dirty, ok := readStatus(root)
	if !ok {
		return nil, nil, "Failed to read git status."
	}
	if len(dirty) == 0 {
		return nil, nil, ""
	}
	incoming, problem := incomingMergeFiles(root, branch)
	if problem != "" {
		return dirty, nil, problem
	}
	return dirty, overlapping(dirty, incoming), ""
}

// filesWithConflictMarkers returns the paths (relative to root) whose contents still contain
// conflict markers such as "<<<<<<<". Files that can't be read are skipped.
func filesWithConflictMarkers(root string, paths []string) []string {
	var found []string
	for _, rel := range paths {
		full := filepath.Join(root, filepath.FromSlash(rel))
		say("DarkGray", "Scanning for conflict markers: "+full)
		if data, err := os.ReadFile(full); err == nil && conflictMarker.Match(data) {
			found = append(found, rel)
		}
	}
	return found
}

// ---------- conflicts ----------

// showMergeConflicts prints how to resolve conflicts. Returns CONFLICT, or ERROR when git aborted
// the merge before it created any conflicts.
func showMergeConflicts(root, branchName string) mergeStatus {
	op := opMerge
	// a squash never records MERGE_HEAD, so --continue/--abort can't finish or cancel it
	if state, _ := readRepoState(root); !state.merging {
		op = opNone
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
		nameRev, _ := git(root, "name-rev", "--name-only", "MERGE_HEAD")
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
	dirty, clash, problem := mergeOverlap(root, branch)
	if problem != "" {
		errBlock("Error: " + problem + " Aborting.")
		return mergeError
	}
	if len(dirty) == 0 {
		return mergeClean
	}
	if len(clash) == 0 {
		fmt.Println()
		say("DarkGray", fmt.Sprintf("You are behind '%s', but none of your %d uncommitted file(s) overlap with its incoming changes, so merging is safe.", branch, len(dirty)))
		return mergeClean
	}

	say("Yellow", fmt.Sprintf("You are behind '%s' and currently have uncommitted changes in %d file(s) that '%s' also touches:", branch, len(clash), branch))
	for _, e := range clash {
		say("DarkGray", " - "+e.path)
	}
	fmt.Println()
	say("Yellow", "A merge is likely to be blocked until these are staged, committed, or stashed.")

	line, gotInput := prompt("Input 'm' to attempt to merge without stashing your changes, 's' to stash your changes and then merge, 'c' to continue " +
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
		say("DarkGray", fmt.Sprintf("Continuing drift checks, skipped merge from '%s' due to uncommitted changes.", branch))
		return mergeContinue
	case "s":
		if !stashPush(root, true, true, "ezgit merge auto-stash before merge from "+branch) {
			say("Yellow", fmt.Sprintf("Failed to stash local changes. Skipping merge from '%s' for now.", branch))
			return mergeContinue
		}
		stashOut, _ := git(root, "stash", "list", "-1", "--format=%gd")
		stashName := strings.TrimSpace(stashOut)
		if stashName == "" {
			say("Yellow", "Stash command reported success but created no stash entry; nothing to restore later.")
			return mergeContinue
		}
		fmt.Println("Local changes stashed.")
		fmt.Println("After the merge is complete, restore your changes by running:")
		say("Magenta", "git stash pop "+stashName)
		return mergeStashed
	case "m":
		fmt.Println("Attempting merge with uncommitted changes.")
		return mergeAnyway
	}
	errBlock(fmt.Sprintf("Error: Invalid input '%s'. Expected 'm', 'c', 's', or 'q'. Aborting.", choice))
	return mergeQuit
}

// inspectMergeDiff opens `ezgit diff` comparing the two branch tips, so you can look before merging.
func inspectMergeDiff(branch string) {
	args := []string{"--no-tip", "--direct", branch}
	say("DarkGray", "Inspecting changes: ezgit diff "+strings.Join(args, " "))
	runDiff(args)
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
			say("DarkGray", fmt.Sprintf("Skipping merge from '%s' due to uncommitted changes, continuing drift checks.", branch))
		}
		*blocked = append(*blocked, branch)
	case mergeClean:
		choice := ""
		for {
			line, gotInput := prompt(mergePrompt)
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
			say("DarkGray", fmt.Sprintf("Skipping merge from '%s' for now.", branch))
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
	if !hasCommits(root) {
		say("Yellow", "This repository has no commits yet, so there is no branch history to check for drift.")
		fmt.Println("Skipping the drift check so you can create the first commit.")
		return mergeOK
	}

	if !embedded {
		showTip(o, "Merging combines another branch's changes into the one you're on, resolving what it can automatically.\n"+
			"This command checks how far behind you are, merges in the changes, and flags any conflicts for you to resolve.\n"+
			"To merge a particular branch instead, run: ezgit merge <branch>")
	}

	// --- resolve state: establish the current branch, trunk, and repository metadata.
	currentBranch := checkedOutBranch(root)
	targetSpecified := strings.TrimSpace(branchTarget) != ""
	trunk := resolveTrunk(root)
	mainBranch, remoteMain := "", ""
	if trunk.ok {
		mainBranch, remoteMain = trunk.name, trunk.remoteName
	}
	state, _ := readRepoState(root)

	// --- a merge already in progress is its own situation: handle it and stop
	if state.merging {
		fmt.Println(state.gitDir + "/MERGE_HEAD exists therefore a merge is currently in progress")
		say("DarkGray", "Identifying unmerged files: git diff --name-only --diff-filter=U")
		unmerged, _ := unmergedPaths(root)

		if len(unmerged) > 0 {
			if len(filesWithConflictMarkers(root, unmerged)) > 0 {
				// name the incoming branch so the instructions say which marker to look for
				fallback := remoteMain
				if fallback == "" {
					short, _ := git(root, "rev-parse", "--short", "MERGE_HEAD")
					fallback = strings.TrimSpace(short)
				}
				showMergeConflicts(root, mergeIncomingName(root, state.gitDir, fallback))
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
			say("Magenta", "ezgit commit")
		} else {
			say("Magenta", "ezgit merge --continue")
		}
		fmt.Println()
		return mergeOK
	}

	// --- a rebase, cherry-pick, revert or bisect is half-finished: merging now would tangle it
	if op := state.operation(); op != opNone {
		say("Yellow", fmt.Sprintf("A %s is in progress, so the drift check is skipped until it is finished.", op))
		return mergeOK
	}

	// --- work out what to compare against: the named branch, else your upstream, else the trunk
	remotes, _ := listRemotes(root)
	upstream := upstreamOf(root, currentBranch)
	switch {
	case targetSpecified:
		// resolved below, after any fetch, because the remote copy may only exist once fetched
	case upstream != "":
		branchTarget = upstream
	default:
		branchTarget = remoteMain
	}

	if strings.TrimSpace(branchTarget) == "" {
		errBlock("Error: could not determine a target branch. " + trunk.err + " Specify --branch-target and try again. Aborting.")
		return mergeError
	}

	// --- fetch only the remote the target lives on (or the default remote for a local target)
	if fetch {
		remote, _ := splitRemoteRef(branchTarget, remoteNames(remotes))
		if remote == "" {
			remote = chooseFetchRemote(remotes, "")
		}
		request := fetchRequest{remote: remote, quiet: true}
		if remote == "" {
			request = fetchRequest{all: true, quiet: true}
		}
		if !runFetch(root, "Fetching updates", request) {
			say("Yellow", "Warning: the fetch failed, so the drift check below may use out-of-date remote branches.")
		}
	}

	if targetSpecified {
		// a drift check compares with the shared copy, so "main" means origin/main when that exists
		resolved, ok := resolveMergeTarget(root, branchTarget, remotes, true)
		if !ok {
			errBlock(fmt.Sprintf("Error: Could not find '%s'. Check the branch name or run with --fetch if it exists on a remote. Aborting.", branchTarget))
			return mergeError
		}
		branchTarget = resolved
	} else if !refExists(root, branchTarget) {
		say("Yellow", "No upstream or remote trunk branch is available, so there is nothing to check for drift.")
		fmt.Println("Continuing with this local repository. You can add a remote later with:")
		say("Magenta", "git remote add origin <repository-url>")
		fmt.Println()
		return mergeOK
	}

	var blocked, declined []string

	say("DarkGray", fmt.Sprintf("Checking drift from upstream repo: git rev-list --left-right --count \"HEAD...%s\"", branchTarget))
	_, behind, ok := aheadBehind(root, "HEAD", branchTarget)
	if !ok {
		errBlock(fmt.Sprintf("Error: Could not compare against '%s' it may not exist locally. Try running with --fetch, or check for a typo. Aborting.", branchTarget))
		return mergeError
	}
	if behind > 0 {
		fmt.Println()
		say("Yellow", fmt.Sprintf("Your branch is %d commits behind its remote counterpart (%s).", behind, branchTarget))
		question := fmt.Sprintf("Merge from %s? Input 'y' for yes, 'n' for no, 'd' to inspect changes, or 'q' to quit, and press enter", branchTarget)
		if stop := offerMerge(root, branchTarget, question, true, &blocked, &declined); stop != "" {
			return stop
		}
	}

	// --- optionally check trunk drift as well
	if trunk.ok && !strings.EqualFold(branchTarget, remoteMain) && !strings.EqualFold(currentBranch, mainBranch) {
		say("DarkGray", fmt.Sprintf("Checking drift from main: git rev-list --left-right --count \"HEAD...%s\"", remoteMain))
		if _, mainBehind, ok := aheadBehind(root, "HEAD", remoteMain); !ok {
			fmt.Println()
			say("Yellow", fmt.Sprintf("Could not compare against HEAD..'%s' because the trunk ref is not available locally. Skipping the optional trunk drift check.", remoteMain))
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
			say("Yellow", "Drift check complete. The following branches could not be merged due to uncommitted changes:")
			for _, b := range blockedUnique {
				fmt.Println(" - " + b)
			}
			fmt.Println()
			fmt.Println("To merge these updates, commit your changes and then run the drift check again:")
			say("Magenta", "ezgit commit")
			say("Magenta", "ezgit merge")
			fmt.Println()
			fmt.Println("Or, to merge without committing, stash your changes first, and then run the drift check again:")
			say("Magenta", "ezgit stash")
			say("Magenta", "ezgit merge")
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
			say("Magenta", "ezgit merge")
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
		errBlock("Error: failed to list branches. Aborting.")
		return "", 1, false
	}
	// slices.DeleteFunc removes every item for which the function returns true.
	choices = slices.DeleteFunc(choices, func(b branchItem) bool { return b.current })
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

// previewMerge lists the commits and files that the merge will bring in. Files you have also
// changed (but not committed) are flagged. It returns false if git failed.
func previewMerge(root, branch string, behind int) bool {
	fmt.Println()
	shown := min(behind, mergePreviewLimit)
	title := fmt.Sprintf("Commits coming in from %s (%d):", branch, behind)
	if behind > shown {
		title = fmt.Sprintf("The newest %d of %d commits coming in from %s:", shown, behind, branch)
	}
	if _, ok := recentCommits(root, shown, title, "HEAD.."+branch, nil); !ok {
		return false
	}

	files, problem := incomingMergeFiles(root, branch)
	if problem != "" {
		say("Yellow", problem+" Skipping the file preview.")
		return true
	}
	if len(files) == 0 {
		return true
	}
	dirty, _ := readStatus(root)
	clashing := map[string]bool{}
	for _, e := range overlapping(dirty, files) {
		clashing[strings.ToLower(e.path)] = true
	}
	rows := make([][]cell, 0, min(len(files), mergePreviewLimit))
	for _, f := range files[:min(len(files), mergePreviewLimit)] {
		note := ""
		if clashing[strings.ToLower(f)] {
			note = "you have uncommitted changes here too"
		}
		rows = append(rows, []cell{{filepath.FromSlash(f), ""}, {note, "Yellow"}})
	}
	fmt.Println()
	table(fmt.Sprintf("Files the merge will change (%d):", len(files)), []string{"File", "Note"}, rows, false)
	if len(files) > mergePreviewLimit {
		say("DarkGray", fmt.Sprintf("... and %d more.", len(files)-mergePreviewLimit))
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
	if m.noCommit && !m.squash {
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
	if !hasCommits(root) {
		errBlock("Error: this repository has no commits yet, so there is nothing to merge into. Make a first commit, then try again.")
		return 1
	}
	if !refuseDuringOperation(root, "starting a merge") {
		return 1
	}
	into := checkedOutBranch(root)
	if into == "" {
		into = "HEAD (detached)"
	}

	// 2. optionally fetch first: the remote named in the branch, otherwise the default remote
	remotes, _ := listRemotes(root)
	if fetch {
		remote, _ := splitRemoteRef(req.branch, remoteNames(remotes))
		if remote == "" {
			remote = chooseFetchRemote(remotes, "")
		}
		if remote == "" {
			say("Yellow", "There is no remote to fetch from, so merging from the branches already here.")
		} else if !runFetch(root, "Fetching the latest commits", fetchRequest{remote: remote, quiet: true}) {
			say("Yellow", "Warning: the fetch failed, so the merge below may use out-of-date remote branches.")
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
		errBlock(fmt.Sprintf("Error: could not find a branch or commit called '%s'. Check the name, or add --fetch if it only exists on the remote. Aborting.", req.branch))
		return 1
	}
	req.branch = resolved

	// 4. is there anything to merge, and can it be done the way that was asked?
	ahead, behind, ok := aheadBehind(root, "HEAD", req.branch)
	if !ok {
		errBlock(fmt.Sprintf("Error: could not compare %s with '%s'. Aborting.", into, req.branch))
		return 1
	}
	if behind == 0 {
		fmt.Println()
		say("Green", fmt.Sprintf("Already up to date: %s has no commits that %s doesn't already have.", req.branch, into))
		fmt.Println()
		return 0
	}
	if req.ffOnly && ahead > 0 {
		errBlock(fmt.Sprintf("Error: can't fast-forward: %s has %d commit(s) that %s doesn't. Drop --ff-only to create a merge commit instead. Aborting.", into, ahead, req.branch))
		return 1
	}

	// 5. preview, then refuse if uncommitted changes are in the way
	if !previewMerge(root, req.branch, behind) {
		return 1
	}
	_, clash, problem := mergeOverlap(root, req.branch)
	if problem != "" {
		errBlock("Error: " + problem + " Aborting.")
		return 1
	}
	if len(clash) > 0 {
		fmt.Println()
		say("Yellow", fmt.Sprintf("Merging blocked: you have uncommitted changes in %d file(s) that '%s' also touches (flagged above).", len(clash), req.branch))
		fmt.Println("Commit them (ezgit commit) or put them aside (ezgit stash), then run this again.")
		fmt.Println()
		return 1
	}
	fmt.Println()
	say("Gray", describeMerge(req, into, ahead))
	fmt.Println()

	// 6. confirm; 'd' opens the diff and then asks again
	for {
		line, got := prompt(fmt.Sprintf("Merge %s into %s? Input 'y' for yes, 'd' to inspect the differences, or 'q' to quit, and press enter", req.branch, into))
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
			errBlock(fmt.Sprintf("Error: Invalid input '%s'. Expected 'y', 'd', or 'q'. Aborting.", choice))
			return 1
		}
		inspectMergeDiff(req.branch)
	}

	// 7. merge and explain what happens next
	if runMergeRequest(root, req) != mergeDone {
		return 1
	}
	fmt.Println()
	switch state, _ := readRepoState(root); {
	case req.squash:
		fmt.Println("Review the staged changes, then commit them as one commit by running:")
		say("Magenta", "ezgit commit")
	case state.merging:
		// --no-commit stops with MERGE_HEAD in place (a fast-forward has nothing to stop for)
		fmt.Println("Review the result, then finish the merge by running:")
		say("Magenta", "ezgit merge --continue")
		fmt.Println("Or cancel it by running:")
		say("Magenta", "ezgit merge --abort")
	}
	fmt.Println()
	return 0
}

// ---------- finishing or cancelling a merge ----------

// abortMerge is `ezgit merge --abort`: it cancels the merge in progress.
func abortMerge(root string) int {
	state, ok := readRepoState(root)
	if !ok {
		errBlock("Error: could not read the repository state. Aborting.")
		return 1
	}
	if !state.merging {
		fmt.Println()
		say("Yellow", "There is no merge in progress, so there is nothing to abort.")
		fmt.Println()
		return 1
	}
	args := opMerge.steps().abortArgs
	fmt.Println()
	say("DarkGray", "Cancelling the merge: "+displayCommand(args))
	if !runGit(root, args...) {
		errBlock("Error: git could not abort the merge. Aborting.")
		return 1
	}
	say("Green", "Merge cancelled. Your branch is back to how it was before the merge started.")
	fmt.Println()
	return 0
}

// continueMerge is `ezgit merge --continue`: once every conflict is resolved and staged, it
// commits the merge. It refuses while files are unresolved or still contain conflict markers.
func continueMerge(root string) int {
	state, ok := readRepoState(root)
	if !ok {
		errBlock("Error: could not read the repository state. Aborting.")
		return 1
	}
	if !state.merging {
		fmt.Println()
		say("Yellow", "There is no merge in progress, so there is nothing to finish.")
		fmt.Println()
		return 1
	}

	if !readyToContinue(root, opMerge) {
		return 1
	}

	args := opMerge.steps().continueArgs
	fmt.Println()
	say("DarkGray", "Finishing the merge: "+displayCommand(args))
	if !runGit(root, args...) {
		errBlock("Error: git could not commit the merge. Aborting.")
		return 1
	}
	say("Green", "Merge complete.")
	fmt.Println()
	return 0
}

// ---------- command ----------

// runMerge parses merge options and chooses between the drift check, merging a named branch,
// and finishing or cancelling a merge in progress. Returns the process exit code.
func runMerge(args []string) int {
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
		return usageError("--abort and --continue can't be used together")
	case (*abort || *cont) && (req.branch != "" || *pick || *target != "" || *fetch || req.hasOptions()):
		return usageError("--abort and --continue don't take a branch or other options")
	case req.branch != "" && *target != "":
		return usageError("give either a branch to merge or --branch-target, not both")
	case *pick && (req.branch != "" || *target != ""):
		return usageError("--pick chooses the branch from a list, so don't name one as well")
	case req.hasOptions() && req.branch == "" && !*pick:
		return usageError("--squash, --no-ff, --ff-only and --no-commit need a branch to merge (or --pick)")
	}
	if p := req.problem(); p != "" {
		return usageError(p)
	}

	root := preflight()
	switch {
	case *abort:
		return abortMerge(root)
	case *cont:
		return continueMerge(root)
	case req.branch == "" && !*pick:
		switch resolveMerge(*o, root, *fetch, *target, false) {
		case mergeOK, mergeContinue:
			return 0
		}
		return 1
	}
	return mergeBranch(*o, root, req, *fetch)
}
