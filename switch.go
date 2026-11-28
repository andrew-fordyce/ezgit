// switch.go - `ezgit switch`: interactive branch switcher with search. Port of Switch-GitBranch.ps1.
//
//	ezgit switch                 the 20 most recently committed-to local branches
//	ezgit switch taxi            local branches matching "taxi" (falls back to the remote if none)
//	ezgit switch "feature/*"     wildcards work too: * ? [abc]
//	ezgit switch 2917 --remote   fetch first, then search the default remote's branches
//
// Remote branches you pick get a local tracking branch created for them. Uncommitted changes can be
// carried over or stashed first, and after switching it reports the upstream status.
package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// psWildcard converts a small PowerShell-style wildcard pattern into a regular expression.
func psWildcard(pattern string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("(?i)^")
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch c {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteByte('.')
		case '[':
			j := i + 1
			if j < len(pattern) && pattern[j] == '!' {
				j++
			}
			for j < len(pattern) && pattern[j] != ']' {
				j++
			}
			if j < len(pattern) {
				chars := pattern[i+1 : j]
				if strings.HasPrefix(chars, "!") {
					chars = "^" + chars[1:]
				}
				b.WriteByte('[')
				b.WriteString(chars)
				b.WriteByte(']')
				i = j
			} else {
				b.WriteString(regexp.QuoteMeta(string(c)))
			}
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

// matchesFilter reports whether a branch name matches the text filter: no filter matches everything,
// a filter containing * or ? is a wildcard pattern, anything else matches anywhere in the name.
func matchesFilter(name, filter string) bool {
	if strings.TrimSpace(filter) == "" {
		return true
	}
	pattern := "*" + filter + "*"
	if strings.ContainsAny(filter, "*?") {
		pattern = filter
	}
	return psWildcard(pattern).MatchString(name)
}

// getRefs lists the branches under refPath (refs/heads/ or refs/remotes/<remote>/), newest commit
// first, keeping those that match the filter. Symbolic refs such as origin/HEAD are ignored. ok is
// false if git failed (an error has been printed), which is different from a valid empty list.
func getRefs(root, refPath, kind, filter string) (refs []branchItem, ok bool) {
	say("DarkGray", "Getting list of "+strings.ToLower(kind)+" branches: git for-each-ref --sort=-creatordate "+refPath)
	all, ok := listRefs(root, refPath)
	if !ok {
		errBlock(fmt.Sprintf("Error: failed to retrieve %s branches. Aborting.", strings.ToLower(kind)))
		return nil, false
	}
	for _, r := range all {
		if r.symref != "" || !matchesFilter(r.name, filter) { // skip aliases such as origin/HEAD
			continue
		}
		// name keeps the remote prefix (origin/main) because the switch flow shows it as typed.
		refs = append(refs, branchItem{ref: r.name, name: r.name, date: r.date, kind: kind})
	}
	return refs, true
}

// fetchRemoteBranches updates the local view of a remote and lists its branches.
func fetchRemoteBranches(root, remote, filter string) (refs []branchItem, ok bool) {
	if !runFetch(root, "Updating local list of remote branches", fetchRequest{remote: remote}) {
		errBlock(fmt.Sprintf("Error: Failed to fetch from %s. Aborting.", remote))
		return nil, false
	}
	return getRefs(root, "refs/remotes/"+remote+"/", "Remote", filter)
}

// arrange sorts branches newest first and, when not searching, keeps only the newest `limit`.
// latest is the newest commit date among all the matches.
func arrange(branches []branchItem, searching bool, limit int) (arranged []branchItem, latest time.Time) {
	latest = latestBranchDate(branches)
	arranged = append([]branchItem(nil), branches...)
	sortBranchItems(arranged)
	if !searching && len(arranged) > limit {
		arranged = arranged[:limit]
	}
	return arranged, latest
}

// firstWithDate is the index of the first branch whose commit date is `latest` (the default pick).
func firstWithDate(branches []branchItem, latest time.Time) int {
	for i, b := range branches {
		if b.date.Equal(latest) {
			return i
		}
	}
	return 0
}

// branchTable prints the numbered branch table; the newest commit date is highlighted.
func branchTable(title string, branches []branchItem, latest time.Time) {
	rows := make([][]cell, len(branches))
	for i, b := range branches {
		color := "Gray"
		if b.date.Equal(latest) {
			color = "Cyan"
		}
		rows[i] = []cell{{b.date.Format(logDateLayout), color}, {b.name, ""}, {b.kind, ""}}
	}
	renderTable(makeTable(title, []string{"Latest Commit", "Branch Name", "Type"}, rows, true))
}

// stripRemote removes a leading "<remote>/" from a remote branch name.
func stripRemote(name, remote string) string {
	if hasPrefixFold(name, remote+"/") {
		return name[len(remote)+1:]
	}
	return name
}

// quoteName wraps a branch name in single quotes (doubling any inside it), PowerShell style.
func quoteName(name string) string {
	return "'" + strings.ReplaceAll(name, "'", "''") + "'"
}

func runSwitch(args []string) int {
	// Create the command-line parser for `ezgit switch`.
	// The optional positional argument is the text used to filter branch names.
	fs, o := flagsFor("switch", "[filter]")
	// When --remote is used, fetch the default remote before displaying branches.
	remoteFlag := fs.Bool("remote", false, "fetch the default remote first and search its branches straight away")
	var maxBranches int
	// Both spellings change the same variable so they are aliases for one option.
	fs.IntVar(&maxBranches, "n", 20, "most recent branches to show when there is no filter (see --max-branches)")
	fs.IntVar(&maxBranches, "max-branches", 20, "most recent branches to show when there is no filter")

	// Parse flags and positional arguments. Starting at index 1 skips the command name.
	pos, code, ok := parseFlagsPos(fs, args, 1)
	if !ok {
		return code
	}

	// There can be at most one filter. An empty filter means "show recent branches".
	filter := ""
	if len(pos) > 0 {
		filter = pos[0]
	}

	// --- setup
	// Check that the repository is usable and determine its root directory.
	root := preflight()

	// Establish a default remote if one is configured.
	// Remote searches and tracking-branch creation need this name.
	remotes, good := listRemotes(root)
	if !good {
		errBlock("Error: could not list configured Git remotes. Aborting.")
		return 1
	}
	defaultRemoteName := ""
	if len(remotes) > 0 {
		defaultRemoteName = pickDefaultRemote(remotes)
	}

	// A slice cannot be limited to fewer than one branch.
	if maxBranches < 1 {
		errBlock("Error: MaxBranches must be at least 1. Aborting.")
		return 1
	}

	// A non-empty filter means search mode; no filter means recent-branches mode.
	// This value can change later when the user enters a new filter.
	searching := strings.TrimSpace(filter) != ""

	// Explain the command before showing the interactive branch picker.
	showTip(*o, "Switching branches changes which version of the code you're working on; "+
		"your commits stay safe on their own branch.\nThis function lists your recent or matching branches, and switches you to the one you pick.")

	// --- find branches, show them and ask which to switch to; repeats if the filter is changed
	// These variables are declared outside the loop because the selected branch is
	// needed after the loop finishes.
	var branches []branchItem
	var defaultIndex int
	var selection string
	for {
		// Start each pass with a fresh branch list.
		branches = nil
		hasSearchedRemote := false

		// --remote only makes sense when Git has at least one configured remote.
		if *remoteFlag && defaultRemoteName == "" {
			errBlock("Error: No configured remote found. Cannot search remote branches. Aborting.")
			return 1
		}

		if *remoteFlag {
			// Explicit --remote searches the remote immediately, regardless of
			// whether the user supplied a text filter.
			if searching {
				say("DarkGray", fmt.Sprintf("Searching for remote branches that match '%s'", filter))
			} else {
				say("DarkGray", fmt.Sprintf("No text filter specified, showing %d most recent remote branches", maxBranches))
			}
			refs, ok := fetchRemoteBranches(root, defaultRemoteName, filter)
			if !ok {
				return 1
			}
			branches, hasSearchedRemote = refs, true
		} else {
			// Without --remote, local branches are the first source searched.
			if searching {
				say("DarkGray", fmt.Sprintf("Searching for local branches that match '%s'", filter))
			} else {
				say("DarkGray", fmt.Sprintf("No text filter specified, showing %d most recent local branches", maxBranches))
			}
			refs, ok := getRefs(root, "refs/heads/", "Local", filter)
			if !ok {
				return 1
			}
			branches = refs

			// If a filtered local search found nothing, try the default remote.
			// This fallback is not used when no filter was supplied.
			if len(branches) == 0 && searching {
				if defaultRemoteName == "" {
					errBlock("Error: No local branches found and no remote is configured, so there is nothing further to search. Aborting.")
					return 1
				}
				fmt.Println()
				fmt.Println("No local branches found, checking remote")
				refs, ok := fetchRemoteBranches(root, defaultRemoteName, filter)
				if !ok {
					return 1
				}
				branches, hasSearchedRemote = refs, true
			}
		}

		// At this point every search path has been tried.
		if len(branches) == 0 {
			errBlock("Error: No branches found. Aborting.")
			return 1
		}

		// --- show the table
		var latest time.Time
		// Sort the results and limit them in recent mode. In search mode all
		// matching branches remain visible.
		branches, latest = arrange(branches, searching, maxBranches)
		// The newest branch is selected when the user presses Enter without input.
		defaultIndex = firstWithDate(branches, latest)

		// Use a different label when the list includes branches from a remote.
		sourceText := "Local"
		if hasSearchedRemote {
			sourceText = "Local & remote"
		}
		title := fmt.Sprintf("%d most recent %s branches:", maxBranches, strings.ToLower(sourceText))
		if searching {
			title = fmt.Sprintf("%s branches matching text filter: '%s':", sourceText, filter)
		}
		// Display the numbered choices the user can select.
		branchTable(title, branches, latest)

		// --- ask which branch
		// Build the short list of commands accepted at the branch prompt.
		hints := []string{}
		if !hasSearchedRemote && defaultRemoteName != "" {
			hints = append(hints, "'r' to search remotes")
		}
		hints = append(hints, "'t' to input a new text filter")
		say("DarkGray", "Switches: you can input "+strings.Join(hints, ", "))

		// Keep prompting logic in small functions so it can be reused after
		// an interactive remote search.
		askBranch := func() string {
			// The displayed index is one-based, while the slice index used later
			// is zero-based.
			line, gotInput := prompt(fmt.Sprintf("Input ID of branch to switch to, [blank] = default: %d, a switch, or 'q' to quit, and press enter", defaultIndex+1))
			fmt.Println()
			if !gotInput {
				// Treat an input failure the same as choosing to quit.
				return "q"
			}
			return strings.TrimSpace(line)
		}
		askFilter := func() {
			// An empty new filter returns the command to recent-branches mode.
			line, _ := prompt("Input a text filter (matches anywhere in the branch name), [blank] = list all and press enter")
			filter = strings.TrimSpace(line)
			searching = filter != ""
			fmt.Println()
		}

		// Ask what the user wants to do with the displayed list.
		selection = askBranch()

		// q exits without switching branches.
		if strings.EqualFold(selection, "q") {
			fmt.Println("Quit.")
			fmt.Println()
			return 0
		}
		// t changes the filter and restarts the search/display loop.
		if strings.EqualFold(selection, "t") {
			askFilter()
			continue
		}

		// --- optional interactive remote re-search
		// r combines the current local results with matching remote results.
		if strings.EqualFold(selection, "r") && !hasSearchedRemote {
			if defaultRemoteName == "" {
				errBlock("Error: No configured remote found. Cannot search remote branches. Aborting.")
				return 1
			}
			if searching {
				say("DarkGray", fmt.Sprintf("Searching for remote branches that match '%s'", filter))
			} else {
				say("DarkGray", fmt.Sprintf("No text filter specified, showing %d most recent remote branches", maxBranches))
			}
			remoteRefs, ok := fetchRemoteBranches(root, defaultRemoteName, filter)
			if !ok {
				return 1
			}

			// Avoid showing the same branch twice when a local branch already
			// represents one of the remote branches.
			shownLocal := map[string]bool{}
			for _, b := range branches {
				shownLocal[strings.ToLower(b.name)] = true
			}
			for _, r := range remoteRefs {
				if !shownLocal[strings.ToLower(stripRemote(r.name, defaultRemoteName))] {
					branches = append(branches, r)
				}
			}

			// Re-sort the combined list and display it again.
			branches, latest = arrange(branches, searching, maxBranches)
			defaultIndex = firstWithDate(branches, latest)
			title = fmt.Sprintf("%d most recent local & remote branches:", maxBranches)
			if searching {
				title = fmt.Sprintf("Local & remote branches matching text filter: '%s':", filter)
			}
			branchTable(title, branches, latest)

			// After adding remote branches, only filtering or selecting remains.
			say("DarkGray", "Switches: you can input 't' to input a new text filter")
			selection = askBranch()
			if strings.EqualFold(selection, "q") {
				fmt.Println("Quit.")
				fmt.Println()
				return 0
			}
			if strings.EqualFold(selection, "t") {
				askFilter()
				continue
			}
		}
		// Any other input is treated as a branch ID and handled below.
		break
	}

	// --- parse the selection
	// Default to the newest branch. A typed number replaces this index.
	idx := defaultIndex
	if selection != "" {
		// Parse only positive decimal IDs. The regular expression gives a
		// clearer error for inputs such as "abc" or "1x".
		n, err := strconv.Atoi(selection)
		if !regexp.MustCompile(`^\d+$`).MatchString(selection) {
			errBlock(fmt.Sprintf("Error: Invalid input '%s'. Aborting.", selection))
			return 1
		}
		if err != nil {
			// A number too large for int cannot identify a valid displayed row.
			n = 0 // too large to be a valid ID
		}
		// Convert the user's one-based ID into a zero-based slice index.
		idx = n - 1
	}
	// Reject IDs outside the list, including zero and numbers that are too large.
	if idx < 0 || idx >= len(branches) {
		errBlock(fmt.Sprintf("Error: Invalid branch ID '%s'. Aborting.", selection))
		return 1
	}

	// Read the selected branch. Remote names include the remote prefix, while
	// the local branch name is the part after that prefix.
	target := branches[idx]
	localName := target.name
	if target.kind == "Remote" {
		localName = stripRemote(target.name, defaultRemoteName)
	}

	// Check whether the selected branch already exists locally.
	say("DarkGray", fmt.Sprintf("Checking if branch exists locally: git -C %s show-ref --verify --quiet 'refs/heads/%s'", root, localName))
	// --quiet makes a missing ref exit 1 instead of a fatal 128, so 1 can mean "not found"
	localExists := false
	switch _, code := gitCode(root, "show-ref", "--verify", "--quiet", "refs/heads/"+localName); code {
	case 0:
		localExists = true
	case 1:
	default:
		errBlock(fmt.Sprintf("Error: Git show-ref failed (exit code %d). Aborting.", code))
		return 1
	}

	// --- check uncommitted changes
	// Git normally carries compatible working-tree changes across a branch
	// switch, so ask the user whether to carry or stash them first.
	changesStashed := false
	say("DarkGray", "Checking for uncommitted changes: git status")
	dirty, ok := readStatus(root)
	if !ok {
		errBlock("Error: failed to read git status. Aborting.")
		return 1
	}
	if len(dirty) > 0 {
		fmt.Println()
		say("Yellow", fmt.Sprintf("Warning: You have uncommitted changes in %d file(s) on your current branch:", len(dirty)))
		for _, e := range dirty {
			say("DarkGray", " - "+e.path)
		}
		fmt.Println()
		fmt.Println("If you switch branches, these changes normally remain in your working tree and will carry over to the branch you switch to.")
		fmt.Println("Stashing them first leaves the working tree clean. The changes will remain in the stash until you restore them.")
		line, gotInput := prompt("Input 'c' to carry the changes to the branch you switch to, 's' to stash them before switching, or 'q' to quit, and press enter")
		choice := strings.TrimSpace(line)
		if !gotInput {
			choice = "q"
		}
		fmt.Println()
		switch strings.ToLower(choice) {
		case "q":
			// Quit before changing branches, leaving the working tree untouched.
			fmt.Println("Quit.")
			fmt.Println()
			return 0
		case "s":
			// Save all changes in a stash so the switch starts with a clean tree.
			if !stashPush(root, true, false, "gitswitch auto-stash before branch switch") {
				errBlock("Error: Failed to stash local changes. Aborting.")
				return 1
			}
			changesStashed = true
			fmt.Println("Local changes stashed before switching branch, to restore them later, first make sure you are on the intended branch, and then run:")
			say("Magenta", "git stash pop")
		case "c":
			// Leave the changes in place and let Git decide whether they can carry over.
			fmt.Println("Continuing with the changes in your working tree. Git will only allow you to switch branches if these changes can safely carry over.")
			fmt.Println()
		default:
			// Do not guess what an unknown response means.
			errBlock(fmt.Sprintf("Error: Invalid input '%s'. Aborting.", choice))
			return 1
		}
	}

	// --- do the switch
	// Build the Git command and explanatory text based on the selected branch.
	// A remote branch without a local counterpart needs a new tracking branch.
	var gitArgs []string
	var shown, description string
	switch {
	case target.kind == "Remote" && !localExists:
		gitArgs = []string{"switch", "-q", "-c", localName, "--track", target.name}
		shown = fmt.Sprintf("git switch -c %s --track %s", quoteName(localName), quoteName(target.name))
		description = "Creating local branch and tracking remote:"
	case target.kind == "Remote":
		gitArgs = []string{"switch", "-q", localName}
		shown = "git switch " + quoteName(localName)
		description = "Remote branch selected; switching to existing local branch:"
	default:
		gitArgs = []string{"switch", "-q", localName}
		shown = "git switch " + quoteName(localName)
		description = "Switching to existing local branch:"
	}
	say("DarkGray", description+" "+shown)

	// Run the switch. Git prints the detailed failure reason, while this command
	// explains what happens to any stash if the switch does not succeed.
	if !runGit(root, gitArgs...) {
		fmt.Println()
		say("Red", "Error: git switch failed. Aborting.")
		if changesStashed {
			fmt.Println("Your changes were stashed, to retrieve them, run:")
			say("Magenta", "git stash pop")
		}
		fmt.Println()
		return 1
	}
	// PowerShell also adds the command to up-arrow history; here it is printed above, ready to copy.

	// --- report the switch and check the upstream
	// Ask Git which branch is now checked out and which remote branch it tracks.
	currentBranch := checkedOutBranch(root)
	upstreamFull := upstreamOf(root, currentBranch)
	fmt.Println()
	say("Green", fmt.Sprintf("Switched to branch '%s'.", currentBranch))

	if upstreamFull == "" {
		// An empty upstream means this local branch is not tracking a remote branch.
		fmt.Println()
		say("Yellow", "Warning: This branch is not tracking a remote (upstream) branch")
		if defaultRemoteName != "" {
			fmt.Println("To make sure your work is backed up and visible to the team, run:")
			say("Magenta", "git push -u "+defaultRemoteName+" HEAD")
			fmt.Println("This will push your local branch to the remote and configure your local branch to track the remote branch.")
		} else {
			fmt.Println("No remote is configured for this repository, so there is no remote branch to track.")
		}
	} else {
		// Fetch first so the comparison below uses the current remote state.
		upstreamRemote := strings.SplitN(upstreamFull, "/", 2)[0]
		fetched := runFetch(root, "Checking current remote status", fetchRequest{remote: upstreamRemote, quiet: true})
		fmt.Println()
		if !fetched {
			say("Yellow", "Warning: Git fetch failed, so the reported status of the remote branch may be stale.")
		}

		// Remove the remote name so we can compare the local and upstream
		// branch names separately.
		upstreamNameOnly := upstreamFull
		if i := strings.Index(upstreamFull, "/"); i >= 0 {
			upstreamNameOnly = upstreamFull[i+1:]
		}
		if !strings.EqualFold(currentBranch, upstreamNameOnly) {
			say("Yellow", "This branch appears to be tracking a different remote branch.")
			fmt.Println("Local Branch:    " + currentBranch)
			fmt.Println("Upstream Branch: " + upstreamFull)
			fmt.Println("To fix this and track a remote branch with the same name, run:")
			say("Magenta", "git push -u "+upstreamRemote+" HEAD")
			fmt.Println("This will push your local branch to the remote and configure your local branch to track the remote branch.")
			fmt.Println()
		}

		// aheadBehind compares the two branches after the fetch above:
		//   ahead = commits in the current branch but not upstream
		//   behind = commits in upstream but not the current branch
		if ahead, behind, ok := aheadBehind(root, currentBranch, upstreamFull); ok {
			switch {
			case ahead == 0 && behind == 0:
				// Both branches point to the same history.
				fmt.Printf("This branch is up to date with %s.\n", upstreamFull)
			case ahead > 0 && behind == 0:
				// Local commits exist that have not been pushed yet.
				fmt.Printf("This branch is %d commit(s) ahead of %s.\n", ahead, upstreamFull)
			case ahead == 0 && behind > 0:
				// The remote has commits that are not present locally.
				fmt.Printf("This branch is %d commit(s) behind %s, to bring your local branch up to date, run:\n", behind, upstreamFull)
				say("Magenta", "git pull")
			default:
				// Both sides have unique commits, so pulling may require a merge.
				say("Yellow", fmt.Sprintf("This branch has diverged from %s (%d ahead, %d behind).", upstreamFull, ahead, behind))
				fmt.Println("Your local branch and the remote both contain commits. Review the changes before pulling.")
			}
		}
	}

	fmt.Println()
	return 0
}
