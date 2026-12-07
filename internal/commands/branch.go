// branch.go - create, remove, and rename local branches.
package commands

import (
	"ezgit/internal/git"
	"ezgit/internal/ui"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// branchChoices mirrors `git branch -a`: symbolic remote HEAD entries are omitted and
// origin/foo is displayed as foo, while retaining the actual ref used for creation.
func branchChoices(root string) ([]git.BranchItem, bool) {
	refs, ok := git.ListRefs(root, "refs/heads", "refs/remotes")
	if !ok {
		return nil, false
	}
	var result []git.BranchItem
	seen := map[string]int{}
	for _, r := range refs {
		if r.Symref != "" { // origin/HEAD is an alias for another branch, not a branch of its own
			continue
		}
		choice := r.ToBranchItem()
		if r.Kind == git.RefRemote && r.Remote != "origin" {
			// Only origin's prefix is dropped, so upstream/foo can't be mistaken for your own foo.
			choice.Name = r.Name
		}
		key := choice.Name // branch refs are case-sensitive in Git, so "Fix" and "fix" are distinct
		// Prefer a local branch when its remote counterpart has the same display name.
		if previous, exists := seen[key]; exists {
			// A local ref is the useful choice when both local and origin/foo exist.
			if result[previous].Kind == "Remote" && choice.Kind == "Local" {
				result[previous] = choice
			}
			continue
		}
		seen[key] = len(result)
		result = append(result, choice)
	}
	git.SortBranchItems(result)
	return result, true
}

func selectBranch(choices []git.BranchItem, title, defaultDescription string, detached, detachedDefaultsToHead, showType bool) (git.BranchItem, bool) {
	if len(choices) == 0 {
		return git.BranchItem{}, false
	}
	rows := make([][]ui.Cell, len(choices))
	defaultID := 1
	// In a normal checkout, Enter selects the current branch; detached HEAD uses the first row.
	if !detached {
		for i, b := range choices {
			if b.Current {
				defaultID = i + 1
				break
			}
		}
	}
	latest := git.LatestBranchDate(choices)
	for i, b := range choices {
		current := ""
		if b.Current {
			current = "(current)"
		}
		color := ""
		if b.Current {
			color = "Cyan"
		}
		dateColor := "Gray"
		if b.Date.Equal(latest) {
			dateColor = "Cyan"
		}
		// The rename picker does not need the local/remote type column.
		if showType {
			rows[i] = []ui.Cell{{b.Date.Format(git.LogDateLayout), dateColor}, {current, "Cyan"}, {b.Name, color}, {b.Kind, ""}}
		} else {
			rows[i] = []ui.Cell{{b.Date.Format(git.LogDateLayout), dateColor}, {current, "Cyan"}, {b.Name, color}}
		}
	}
	headers := []string{"Latest Commit", "Current", "Branch Name", "Type"}
	if !showType {
		headers = headers[:3]
	}
	ui.Table(title, headers, rows, true)
	answer, got := ui.Prompt(fmt.Sprintf("Input branch ID, [blank] = default: %s, or 'q' to quit", defaultDescription))
	if !got || strings.EqualFold(strings.TrimSpace(answer), "q") {
		return git.BranchItem{}, false
	}
	if detached && detachedDefaultsToHead && strings.TrimSpace(answer) == "" {
		// HEAD is a valid base even though it is not represented by a branch row.
		return git.BranchItem{Ref: "HEAD", Name: "HEAD", Kind: "Local"}, true
	}
	id, reason, valid := ui.ParsePickerIndex(answer, defaultID-1, len(choices))
	if !valid {
		if reason != "" {
			ui.ErrBlock("Error: " + reason + ".")
		}
		return git.BranchItem{}, false
	}
	return choices[id], true
}

var branchWhitespace = regexp.MustCompile(`\s+`)

func normalizedBranchName(raw string) string {
	// Git permits no whitespace in a branch ref, so make pasted names usable.
	return branchWhitespace.ReplaceAllString(strings.TrimSpace(raw), "-")
}

func createBranch(o *options, root, name, baseRef string, fetch bool, maxBranches int) int {
	// Implementation for creating a new branch
	remote, remoteOK := git.DefaultRemote(root)
	if !remoteOK {
		ui.ErrBlock("Error: could not determine the default remote. Aborting.")
		return 1
	}
	showTip(*o, "Branches are independent lines of work, letting you experiment or build something without touching main.\nThis command lists existing branches so you can pick a base, prompts for a new branch name, then creates and switches you onto it.")
	if fetch {
		if !runFetch(root, "Fetching updates", fetchRequest{all: true, quiet: true}) {
			ui.ErrBlock("Error: Failed to fetch remote updates. Aborting.")
			return 1
		}
	}

	// Decide what to do with dirty files before changing the branch.
	dirty, statusOK := git.ReadStatus(root)
	if !statusOK {
		ui.ErrBlock("Error: failed to read git status. Aborting.")
		return 1
	}
	changesStashed := false
	if len(dirty) > 0 {
		fmt.Printf("\nWarning: You have uncommitted changes in %d file(s):\n", len(dirty))
		for _, e := range dirty {
			fmt.Println(" - " + e.Path)
		}
		fmt.Println("These changes aren't tied to your current branch until committed, so they'll follow you onto the new branch if you create one now.")
		answer, got := ui.Prompt("Input 'c' to carry these changes onto the new branch, 's' to stash them here and not bring them with you, or 'q' to quit, and press enter")
		fmt.Println()
		if !got || strings.EqualFold(strings.TrimSpace(answer), "q") {
			fmt.Println("Quit.")
			return 0
		}
		switch strings.ToLower(strings.TrimSpace(answer)) {
		case "c":
			fmt.Println("Continuing, these changes will carry onto the new branch.")
		case "s":
			if !pushStash(root, true, false, "gitbranch auto-stash before branch switch", nil) {
				ui.ErrBlock("Error: Failed to stash local changes. Aborting.")
				return 1
			}
			changesStashed = true
			fmt.Println("Local changes stashed, if you want these changes back, run:")
			ui.Say("Magenta", "git stash pop")
		default:
			ui.ErrBlock(fmt.Sprintf("Error: Invalid input '%s'. Aborting.", strings.TrimSpace(answer)))
			return 1
		}
	}

	ui.Say("DarkGray", "Checking branches: git branch -a")
	choices, ok := branchChoices(root)
	if !ok {
		ui.ErrBlock("Error: failed to list branches. Aborting.")
		return 1
	}
	if len(choices) == 0 {
		ui.ErrBlock("Error: No branches found. Aborting.")
		return 1
	}
	trunk := git.ResolveTrunk(root)
	if trunk.Ok {
		found := false
		for _, b := range choices {
			if b.Name == trunk.Name {
				found = true
				break
			}
		}
		if !found {
			if all, ok := branchChoices(root); ok {
				for _, b := range all {
					if b.Name == trunk.Name {
						choices = append(choices, b)
						break
					}
				}
			}
		}
	}
	total := len(choices)
	if total > maxBranches {
		// Keep the current and trunk branches visible even when the date limit excludes them.
		all := choices
		choices = append([]git.BranchItem(nil), all[:maxBranches]...)
		// Current and trunk are protected from the display cap.
		for _, b := range all {
			required := b.Current || (trunk.Ok && b.Name == trunk.Name)
			if !required {
				continue
			}
			present := false
			for _, shown := range choices {
				if shown.Ref == b.Ref {
					present = true
					break
				}
			}
			if !present {
				choices = append(choices, b)
			}
		}
		git.SortBranchItems(choices)
	}
	if total > len(choices) {
		extra := ", plus your current branch"
		if trunk.Ok {
			extra += " and " + trunk.Name
		}
		ui.Say("DarkGray", fmt.Sprintf("Showing %d most recently committed branches of %d total%s.", len(choices), total, extra))
	}
	current := git.CheckedOutBranch(root)
	detached := current == ""
	defaultDescription := "HEAD"
	if !detached {
		for i, choice := range choices {
			if choice.Current {
				defaultDescription = fmt.Sprintf("%d (your current branch)", i+1)
				break
			}
		}
	}
	var base git.BranchItem
	if baseRef != "" {
		// the menu already chose the base eg n 2
		base = git.BranchItem{Ref: baseRef, Name: baseRef, Kind: "Local"}
	} else {
		var selected bool
		base, selected = selectBranch(choices, "Branches available as a base:", defaultDescription, detached, true, true)
		if !selected {
			fmt.Println("Quit.")
			return 0
		}
	}

	if name == "" {
		fmt.Println("Suggestions: ticket-name, feature/new-feature, fix/broken-thing, any spaces will be replaced with hyphens")
		name, _ = ui.Prompt("Input a name for the new branch, or leave blank to quit, and press enter")
	}
	name = normalizedBranchName(name)
	if name == "" {
		fmt.Println("Quit.")
		return 0
	}
	if _, c := git.GitCode(root, "check-ref-format", "--branch", name); c != 0 {
		ui.ErrBlock(fmt.Sprintf("Error: Invalid Git branch name '%s'. Aborting.", name))
		return 1
	}
	ui.Say("DarkGray", "Creating branch: "+ui.DisplayCommand([]string{"switch", "-c", name, base.Ref}))
	if !git.RunGit(root, "switch", "--quiet", "-c", name, base.Ref) {
		ui.ErrBlock(fmt.Sprintf("Error: Failed to create branch '%s'. It may already exist, or '%s' may be invalid. Aborting.", name, base.Ref))
		if changesStashed {
			fmt.Println("Your changes remain in the stash, if you want them back then run:")
			ui.Say("Magenta", "git stash pop")
		}
		return 1
	}
	ui.Say("Green", fmt.Sprintf("Switched to a new branch '%s', based on '%s'.", name, base.Ref))
	fmt.Println("\nWhen you're ready to push, run:")
	ui.Say("Magenta", "git push -u "+remote+" HEAD")
	fmt.Println("This will upload your branch to GitHub and link it to a remote branch of the same name.")
	return 0
}

func RunBranch(args []string) int {
	// The optional name is accepted positionally; all other choices remain interactive.
	fs, o := flagsFor("branch", "[name]")
	fetch := fs.Bool("fetch", false, "run `git fetch --all` before listing possible base branches")
	var maxBranches int
	fs.IntVar(&maxBranches, "n", 20, "most recent base branches to show")
	fs.IntVar(&maxBranches, "max-branches", 20, "most recent base branches to show")
	deleteFlag := fs.Bool("d", false, "delete a local branch (picked from a list if no name is given)")
	forceDelete := fs.Bool("D", false, "delete a local branch even if it has commits nothing else has, after a simple y/q")
	pos, code, ok := parseFlagsPos(fs, args, 1)
	if !ok {
		return code
	}
	if maxBranches < 1 {
		return usageError(*o, "--max-branches must be at least 1")
	}
	if *deleteFlag || *forceDelete {
		if *fetch {
			return usageError(*o, "-d deletes a local branch, so --fetch isn't needed")
		}
		name := ""
		if len(pos) > 0 {
			name = pos[0]
		}
		return deleteBranch(o, preflight(), name, *forceDelete)
	}

	root := preflight()
	name := ""
	if len(pos) > 0 {
		name = pos[0]
	}
	// a name or --fetch means the person knows what they want, skip the menu
	if name != "" || *fetch {
		return createBranch(o, root, name, "", *fetch, maxBranches)
	}

	return branchMenu(o, root, maxBranches)
}

func worktreeBranches(root string) (map[string]bool, bool) {
	// Branches checked out in another worktree cannot be safely deleted.
	out, ok := git.Git(root, "worktree", "list", "--porcelain")
	result := map[string]bool{}
	if !ok {
		return result, false
	}
	for _, line := range git.NonEmptyLines(out) {
		if strings.HasPrefix(line, "branch refs/heads/") {
			result[strings.TrimPrefix(line, "branch refs/heads/")] = true
		}
	}
	return result, true
}

// ---------- deleting a branch ----------

// onlyOnBranchArgs builds the rev-list/log arguments for "commits on this branch that no other
// branch, remote-tracking branch or tag can reach". Those are the commits that disappear from
// view if the branch label is deleted. --exclude skips the branch itself when --branches lists
// every local branch; it takes the bare name because --branches already means refs/heads/.
func onlyOnBranchArgs(name string) []string {
	return []string{"refs/heads/" + name, "--not", "--exclude=" + name, "--branches", "--remotes", "--tags"}
}

// deleteBranch removes a local branch label. Deleting a branch never deletes commits that some
// other branch or tag still points at, so the only risk is commits that exist *only* on this
// branch. Those are listed and the person must type the branch name (or use -D) to go ahead.
func deleteBranch(o *options, root, name string, force bool) int {
	showTip(*o, "A branch is just a label pointing at a commit. Deleting it removes the label; commits that are also on other branches stay safe.\nThis command lists any commits that would only have lived on the deleted branch, and tells you how to bring the branch back.")
	head := git.ReadHead(root)
	inWorktree, _ := worktreeBranches(root)
	if name == "" {
		ui.Say("DarkGray", "Listing local branches: git for-each-ref refs/heads/")
		all, ok := localBranches(root)
		if !ok {
			ui.ErrBlock("Error: failed to list local branches. Aborting.")
			return 1
		}
		// The branch you're on (or one open in another worktree) can't be deleted, so don't offer it.
		var choices []git.BranchItem
		for _, b := range all {
			if !b.Current && !inWorktree[b.Name] {
				choices = append(choices, b)
			}
		}
		if len(choices) == 0 {
			fmt.Println("There are no other local branches to delete.")
			return 0
		}
		// blank quits here, rather than picking a default, because deleting is not something to do by accident
		rows := make([][]ui.Cell, len(choices))
		for i, b := range choices {
			rows[i] = []ui.Cell{{b.Date.Format(git.LogDateLayout), "Gray"}, {b.Name, ""}}
		}
		ui.Table("Local branches you can delete:", []string{"Latest Commit", "Branch Name"}, rows, true)
		answer, _ := ui.Prompt("Input the ID of the branch to delete, or 'q' (or blank) to quit, and press enter")
		fmt.Println()
		if strings.TrimSpace(answer) == "" || strings.EqualFold(strings.TrimSpace(answer), "q") {
			fmt.Println("Quit.")
			return 0
		}
		id, reason, ok := ui.ParsePickerIndex(answer, 0, len(choices))
		if !ok {
			ui.ErrBlock("Error: " + reason + ". Aborting.")
			return 1
		}
		name = choices[id].Name
	}
	// rev-parse checks the branch exists; rev-list below needs a real ref.
	hash, ok := git.Git(root, "rev-parse", "--verify", "--quiet", "refs/heads/"+name)
	if !ok {
		ui.ErrBlock(fmt.Sprintf("Error: there is no local branch called '%s'. Aborting.", name))
		fmt.Println("Run 'ezgit branch -d' without a name to pick from a list.")
		return 1
	}
	hash = strings.TrimSpace(hash)
	if !head.Detached && head.Branch == name {
		ui.ErrBlock(fmt.Sprintf("Error: you're on '%s', and Git can't delete the branch you're on. Aborting.", name))
		fmt.Println("Switch to another branch first (ezgit switch), then run this again.")
		return 1
	}
	if inWorktree[name] {
		ui.ErrBlock(fmt.Sprintf("Error: '%s' is checked out in another worktree, so Git won't delete it. Aborting.", name))
		return 1
	}

	ui.Say("DarkGray", "Checking for commits only on this branch: "+ui.DisplayCommand(append([]string{"rev-list", "--count"}, onlyOnBranchArgs(name)...)))
	countOut, ok := git.Git(root, append([]string{"rev-list", "--count"}, onlyOnBranchArgs(name)...)...)
	lost, err := strconv.Atoi(strings.TrimSpace(countOut))
	if !ok || err != nil {
		ui.ErrBlock("Error: could not work out which commits are only on '" + name + "'. Aborting.")
		return 1
	}
	upstream := git.UpstreamOf(root, name)
	if lost == 0 {
		fmt.Printf("Every commit on '%s' is also on another branch or tag, so no work is lost by deleting it.\n", name)
		if !confirmYes(fmt.Sprintf("Delete the branch '%s'?", name)) {
			fmt.Println("Quit.")
			return 0
		}
	} else {
		ui.Say("Yellow", fmt.Sprintf("Warning: %d commit(s) exist only on '%s'. Once it's deleted, no branch will show them:", lost, name))
		// -n 10 keeps the list readable; the count above says how many there are in total.
		logArgs := append([]string{"log", "-n", "10", "--format=%h  %ad  %s", "--date=short"}, onlyOnBranchArgs(name)...)
		if out, ok := git.Git(root, logArgs...); ok {
			for _, line := range git.NonEmptyLines(out) {
				fmt.Println("  " + line)
			}
			if lost > 10 {
				fmt.Printf("  ...and %d more\n", lost-10)
			}
		}
		if upstream != "" {
			fmt.Printf("Its upstream '%s' may still have some of them; this only deletes your local copy.\n", upstream)
		}
		if force {
			if !confirmYes(fmt.Sprintf("Delete '%s' anyway?", name)) {
				fmt.Println("Quit.")
				return 0
			}
		} else {
			answer, _ := ui.Prompt(fmt.Sprintf("To delete it anyway, type the branch name '%s' and press enter; anything else quits", name))
			fmt.Println()
			if strings.TrimSpace(answer) != name {
				fmt.Println("Quit. The branch was not deleted.")
				return 0
			}
		}
	}

	// -D is used because the check above already did the safety work: plain -d only compares
	// with the current branch/upstream, so it would refuse branches that are safely on main.
	ui.Say("DarkGray", "Deleting the branch: "+ui.DisplayCommand([]string{"branch", "-D", "--", name}))
	if !git.RunGitQuiet(root, "branch", "-D", "--", name) {
		ui.ErrBlock(fmt.Sprintf("Error: Git could not delete '%s'. Aborting.", name))
		return 1
	}
	ui.Say("Green", fmt.Sprintf("Deleted the branch '%s' (it pointed at %s).", name, git.ShortHash(hash)))
	fmt.Println("Changed your mind? Bring it back with:")
	ui.Say("Magenta", fmt.Sprintf("git branch %s %s", name, hash))
	if remote, remoteBranch, found := strings.Cut(upstream, "/"); found {
		// "origin/feature" -> remote "origin", branch "feature" (the remote name may differ from yours)
		fmt.Printf("The copy on '%s' is still there. To delete that too, run:\n", remote)
		ui.Say("Magenta", fmt.Sprintf("git push %s --delete %s", remote, remoteBranch))
	}
	return 0
}

func pruneBranches(o *options, root string, noFetch bool) int {
	showTip(*o, "Pruning removes remote-tracking names that no longer exist on the server; deleting merged local branches removes labels, not commits still reachable from trunk.\nThis function protects your current, trunk, unmerged, and worktree branches.")
	if !noFetch && !runFetch(root, "Updating and pruning remote references", fetchRequest{all: true, prune: true}) {
		ui.ErrBlock("Error: failed to fetch and prune remote references. Aborting.")
		fmt.Println("Run ezgit prune --no-fetch to inspect merged branches without fetching.")
		return 1
	}
	trunk := git.ResolveTrunk(root)
	if !trunk.Ok {
		ui.ErrBlock("Error: could not determine the trunk branch. " + trunk.Err + " Aborting.")
		return 1
	}
	ui.Say("DarkGray", fmt.Sprintf("Finding local branches merged into %s: git for-each-ref --merged=%s refs/heads/", trunk.RemoteName, trunk.RemoteName))
	out, ok := git.Git(root, "for-each-ref", "--merged="+trunk.RemoteName, "--sort=-committerdate",
		"--format=%(refname:short)%00%(committerdate:format:%Y-%m-%d %H:%M:%S)%00%(upstream:short)%00%(upstream:track)", "refs/heads")
	if !ok {
		ui.ErrBlock("Error: failed to find branches merged into '" + trunk.RemoteName + "'. Aborting.")
		return 1
	}
	current := git.CheckedOutBranch(root)
	inWorktree, ok := worktreeBranches(root)
	if !ok {
		ui.ErrBlock("Error: failed to inspect Git worktrees. Aborting.")
		return 1
	}
	var names, dates, upstreams, statuses []string
	for _, line := range git.NonEmptyLines(out) {
		p := strings.SplitN(line, "\x00", 4)
		if len(p) < 4 {
			continue
		}
		name := strings.TrimSpace(p[0])
		// Protect trunk, the current branch, and branches active in another worktree.
		if name == trunk.Name || name == current || inWorktree[name] {
			continue
		}
		upstream := strings.TrimSpace(p[2])
		if upstream == "" {
			upstream = "-"
		}
		status := "Local only"
		if _, _, gone := git.ParseUpstreamTrack(p[3]); gone {
			status = "Gone"
		} else if strings.TrimSpace(p[2]) != "" {
			status = "Tracked"
		}
		names = append(names, name)
		dates = append(dates, strings.TrimSpace(p[1]))
		upstreams = append(upstreams, upstream)
		statuses = append(statuses, status)
	}
	if len(names) == 0 {
		fmt.Println("No merged local branches are available to clean up.")
		return 0
	}
	rows := make([][]ui.Cell, len(names))
	for i := range names {
		color := ""
		if statuses[i] == "Gone" {
			color = "Yellow"
		}
		rows[i] = []ui.Cell{{dates[i], "Gray"}, {names[i], ""}, {upstreams[i], ""}, {statuses[i], color}}
	}
	ui.Table("Local branches already merged into "+trunk.RemoteName+":", []string{"Latest Commit", "Branch Name", "Upstream", "Status"}, rows, true)
	ui.Say("DarkGray", "Syntax: separate by spaces for the listed IDs, hyphenate for the IDs in a range, prefix IDs with ^ to exclude them e.g. 1-3 5 ^2")
	answer, got := ui.Prompt("Input ID(s) of branches to delete, 'a' for all, or 'q' to quit, and press enter")
	fmt.Println()
	answer = strings.TrimSpace(answer)
	if !got || strings.EqualFold(answer, "q") || answer == "" {
		fmt.Println("Quit.")
		return 0
	}
	ids, reason := ui.ResolveSelection(expandAllSelection(answer, len(names)), len(names))
	if reason != "" {
		ui.ErrBlock("Error: " + reason + " Aborting.")
		return 1
	}
	if len(ids) == 0 {
		fmt.Println("No branches remain after exclusions. Aborting.")
		return 0
	}
	fmt.Println("Branches selected for safe deletion:")
	selected := make([]string, 0, len(ids))
	for _, id := range ids {
		selected = append(selected, names[id-1])
		fmt.Println(" - " + names[id-1])
	}
	confirm, _ := ui.Prompt(fmt.Sprintf("Delete these %d local branch(es) with git branch -d? Input 'y' to confirm, or anything else to quit", len(selected)))
	fmt.Println()
	if !strings.EqualFold(strings.TrimSpace(confirm), "y") && !strings.EqualFold(strings.TrimSpace(confirm), "delete") {
		fmt.Println("Quit.")
		return 0
	}
	deleteArgs := append([]string{"branch", "-d", "--"}, selected...)
	ui.Say("DarkGray", "Deleting merged local branches: "+ui.DisplayCommand(append([]string{"-C", root}, deleteArgs...)))
	if !git.RunGit(root, deleteArgs...) {
		ui.ErrBlock("Error: Git refused to delete one or more selected branches. Aborting.")
		fmt.Println("The branches Git did delete are already gone; review the messages above before trying again.")
		return 1
	}
	ui.Say("Green", fmt.Sprintf("Deleted %d merged local branch(es).", len(selected)))
	return 0
}

func RunPrune(args []string) int {
	// Prune is deliberately conservative: only branches Git reports as merged are offered.
	fs, o := flagsFor("prune")
	noFetch := fs.Bool("no-fetch", false, "skip `git fetch --all --prune`")
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	root := preflight()

	return pruneBranches(o, root, *noFetch)
}

func localBranches(root string) ([]git.BranchItem, bool) {
	// Rename only considers local refs, unlike the base-branch picker.
	refs, ok := git.ListRefs(root, "refs/heads")
	if !ok {
		return nil, false
	}
	branches := make([]git.BranchItem, 0, len(refs))
	for _, r := range refs {
		branches = append(branches, r.ToBranchItem())
	}
	return branches, true
}

func renameBranch(o *options, root, oldName, newName string) int {

	showTip(*o, "Renaming a branch changes its label, not the commits on it.\nThis function updates the local name only; published branches need a separate push if the new name should reach the remote.")
	ui.Say("DarkGray", "Listing local branches: git for-each-ref refs/heads/")
	branches, ok := localBranches(root)
	if !ok {
		ui.ErrBlock("Error: failed to list local branches. Aborting.")
		return 1
	}
	if len(branches) == 0 {
		ui.ErrBlock("Error: no local branches found. Aborting.")
		return 1
	}
	current := git.CheckedOutBranch(root)
	detached := current == ""
	for i := range branches {
		branches[i].Current = branches[i].Name == current
	}
	defaultDescription := "1"
	for i, branch := range branches {
		if branch.Current {
			defaultDescription = strconv.Itoa(i + 1)
			break
		}
	}
	var old git.BranchItem
	if oldName != "" {
		found := false
		for _, b := range branches {
			if b.Name == oldName {
				old, found = b, true
			}
		}
		if !found {
			ui.ErrBlock(fmt.Sprintf("Error: there is no local branch called '%s'. Aborting.", oldName))
			return 1
		}
	} else {
		var selected bool
		old, selected = selectBranch(branches, "Local branches available to rename:", defaultDescription, detached, false, false)
		if !selected {
			fmt.Println("Quit.")
			return 0
		}
	}
	if newName == "" {
		newName, _ = ui.Prompt(fmt.Sprintf("Input the new branch name for '%s', or leave blank to quit", old.Name))
	}
	newName = normalizedBranchName(newName)
	if newName == "" {
		fmt.Println("Quit.")
		return 0
	}
	if _, c := git.GitCode(root, "check-ref-format", "--branch", newName); c != 0 {
		ui.ErrBlock(fmt.Sprintf("Error: Invalid Git branch name '%s'. Aborting.", newName))
		return 1
	}
	if newName == old.Name {
		ui.ErrBlock("Error: the new branch name is the same as the current name. Aborting.")
		return 1
	}
	renameArgs := []string{"branch", "-m", old.Name, newName}
	renameCommand := ui.DisplayCommand(append([]string{"-C", root}, renameArgs...))
	ui.Say("Yellow", fmt.Sprintf("Ready to rename '%s' to '%s'.", old.Name, newName))
	confirm, _ := ui.Prompt(fmt.Sprintf("Input 'y' to run %s, or anything else to quit", renameCommand))
	fmt.Println()
	if !strings.EqualFold(strings.TrimSpace(confirm), "y") && !strings.EqualFold(strings.TrimSpace(confirm), "rename") {
		fmt.Println("Quit.")
		return 0
	}
	ui.Say("DarkGray", "Renaming branch: "+renameCommand)
	if !git.RunGit(root, renameArgs...) {
		ui.ErrBlock(fmt.Sprintf("Error: failed to rename '%s' to '%s'. Aborting.", old.Name, newName))
		return 1
	}
	ui.Say("Green", fmt.Sprintf("Renamed branch '%s' to '%s'.", old.Name, newName))
	return 0
}

func RunRename(args []string) int {
	// Renaming changes the local ref name; it does not update a remote automatically.
	fs, o := flagsFor("rename", "[new-name]")
	pos, code, ok := parseFlagsPos(fs, args, 1)
	if !ok {
		return code
	}
	root := preflight()
	newName := ""
	if len(pos) > 0 {
		newName = normalizedBranchName(pos[0])
	}
	return renameBranch(o, root, "", newName)
}

// branchMenu is what plain `ezgit branch` does: list the local branches, then take one letter
// (optionally followed by a branch ID, e.g. "d 2") to create, delete, rename or prune.
func branchMenu(o *options, root string, maxBranches int) int {
	ui.Say("DarkGray", "Listing local branches: git for-each-ref refs/heads/")
	branches, ok := localBranches(root)
	if !ok {
		ui.ErrBlock("Error: failed to list local branches. Aborting.")
		return 1
	}
	current := git.CheckedOutBranch(root)
	rows := make([][]ui.Cell, len(branches))
	for i := range branches {
		branches[i].Current = branches[i].Name == current
		marker, color := "", ""
		if branches[i].Current {
			marker, color = "(current)", "Cyan"
		}
		rows[i] = []ui.Cell{{branches[i].Date.Format(git.LogDateLayout), "Gray"}, {marker, "Cyan"}, {branches[i].Name, color}}
	}
	if len(branches) == 0 {
		fmt.Println("There are no local branches yet.")
	} else {
		ui.Table("Local branches:", []string{"Latest Commit", "Current", "Branch Name"}, rows, true)
	}

	fmt.Println()
	ui.Say("DarkGray", "Switches: 'n' new branch (or 'n 2' to base it on branch 2), 'd' delete, 'r' rename, 'p' prune merged branches")
	ui.Say("DarkGray", "Add a branch ID to skip the question, e.g. 'd 2'. To switch branches, run: ezgit switch")
	line, got := ui.Prompt("Input a switch, [blank] = n (new branch), or 'q' to quit, and press enter")
	fmt.Println()
	fields := strings.Fields(strings.ToLower(line))
	if !got || (len(fields) > 0 && fields[0] == "q") {
		fmt.Println("Quit.")
		return 0
	}
	if len(fields) == 0 {
		fields = []string{"n"}
	}
	if len(fields) > 2 {
		ui.ErrBlock("Error: too many values. Use a letter, then optionally a branch ID, e.g. 'd 2'. Aborting.")
		return 1
	}
	letter := fields[0]
	if len(letter) != 1 || !strings.Contains("ndrp", letter) {
		ui.ErrBlock(fmt.Sprintf("Error: Invalid input '%s'. Aborting.", letter))
		return 1
	}
	if letter == "p" {
		if len(fields) > 1 {
			ui.ErrBlock("Error: 'p' works on every merged branch, so it doesn't take a branch ID. Aborting.")
			return 1
		}
		return pruneBranches(o, root, false)
	}

	// which branch? an ID typed after the letter, otherwise ask for one when the letter needs it
	pickedName, pickedRef := "", ""
	needsID := letter == "d" || letter == "r"
	if needsID || len(fields) > 1 {
		if len(branches) == 0 {
			ui.ErrBlock("Error: there are no local branches to choose from. Aborting.")
			return 1
		}
		answer := ""
		if len(fields) > 1 {
			answer = fields[1]
		} else {
			verb := map[string]string{"d": "delete", "r": "rename"}[letter]
			a, got := ui.Prompt(fmt.Sprintf("Input the ID of the branch to %s, or 'q' (or blank) to quit, and press enter", verb))
			fmt.Println()
			answer = strings.TrimSpace(a)
			if !got || answer == "" || strings.EqualFold(answer, "q") {
				fmt.Println("Quit.")
				return 0
			}
		}
		id, err := strconv.Atoi(answer)
		if err != nil || id < 1 || id > len(branches) {
			ui.ErrBlock(fmt.Sprintf("Error: Invalid branch ID '%s' (1-%d). Aborting.", answer, len(branches)))
			return 1
		}
		pickedName, pickedRef = branches[id-1].Name, branches[id-1].Ref
	}

	switch letter {
	case "d":
		return deleteBranch(o, root, pickedName, false)
	case "r":
		return renameBranch(o, root, pickedName, "")
	default: // "n"
		return createBranch(o, root, "", pickedRef, false, maxBranches)
	}
}
