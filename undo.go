// undo.go - `ezgit undo`: take back changes safely.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"sort"
)

// undoItem is one path that differs from the target.
type undoItem struct {
	RelPath, TargetPath, FullPath string
	status                        string
	modified                      time.Time
}

// resolveUndoTarget deliberately returns a commit, rather than a ref. For a branch it finds the
// point where your branch forked from it, so a file match compares your work with where you started.
func resolveUndoTarget(root, ref string) (string, bool) {
	if ref == "HEAD" {
		out, code := gitCode(root, "rev-parse", "HEAD^{commit}")
		return strings.TrimSpace(out), code == 0
	}
	out, code := gitCode(root, "merge-base", "HEAD", ref)
	return strings.TrimSpace(out), code == 0 && strings.TrimSpace(out) != ""
}

// parseUndoDiff decodes `git diff --name-status -z` into items. Normal records are two fields
// (status, path); renames and copies are three (status, old path, new path).
func parseUndoDiff(raw string) ([]undoItem, bool) {
	t := strings.Split(raw, "\x00")
	var items []undoItem
	for i := 0; i < len(t); {
		if t[i] == "" {
			i++
			continue
		}
		status := t[i]
		i++
		if i >= len(t) || t[i] == "" {
			return nil, false
		}
		if strings.HasPrefix(status, "R") || strings.HasPrefix(status, "C") {
			if i+1 >= len(t) || t[i] == "" || t[i+1] == "" {
				return nil, false
			}
			// RelPath is where the file is now; TargetPath is what it was called at the target
			items = append(items, undoItem{RelPath: t[i+1], TargetPath: t[i], status: status})
			i += 2
		} else {
			items = append(items, undoItem{RelPath: t[i], status: status})
			i++
		}
	}
	return items, true
}

// changedUndoItems builds the full list: tracked changes (staged, unstaged, deleted, renamed)
// plus untracked files, each with its path at the target and its modified time.
func changedUndoItems(root, target string) ([]undoItem, bool) {
	raw, ok := git(root, "diff", target, "--name-status", "--find-renames", "-z", "--")
	if !ok {
		return nil, false
	}
	items, good := parseUndoDiff(raw)
	if !good {
		return nil, false
	}

	// git diff never lists untracked files, so add them from status
	status, ok := readStatus(root)
	if !ok {
		return nil, false
	}
	seen := map[string]bool{}
	for _, x := range items {
		seen[x.RelPath] = true
	}
	for _, x := range status {
		if x.code == "??" && !seen[x.path] {
			items = append(items, undoItem{RelPath: x.path, status: "??"})
			seen[x.path] = true
		}
	}

	// which paths exist at the target? that decides "restore" versus "delete"
	tree, ok := git(root, "ls-tree", "-r", "--name-only", target)
	if !ok {
		return nil, false
	}
	inTree := map[string]bool{}
	for _, p := range nonEmptyLines(tree) {
		inTree[p] = true
	}
	for i := range items {
		if items[i].TargetPath == "" && inTree[items[i].RelPath] {
			items[i].TargetPath = items[i].RelPath
		}
		items[i].FullPath = filepath.Join(root, filepath.FromSlash(items[i].RelPath))
		if info, err := os.Stat(items[i].FullPath); err == nil {
			items[i].modified = info.ModTime()
		}
	}
	return items, true
}

// undoItemAction turns an item into the plain-language action shown to the person.
func undoItemAction(item undoItem) string {
	if item.TargetPath == "" {
		return "Delete (Untracked)"
	}
	if item.TargetPath != item.RelPath {
		return "Restore (Rename)"
	}
	return "Restore (Undo Your Edit)"
}

// undoFileRows converts items into table rows: file name, folder, action.
func undoFileRows(items []undoItem) [][]cell {
	rows := make([][]cell, len(items))
	for i, item := range items {
		folder := filepath.ToSlash(filepath.Dir(filepath.FromSlash(item.RelPath)))
		if folder == "." || folder == "" {
			folder = "/"
		}
		action := undoItemAction(item)
		color := "Cyan"
		if strings.HasPrefix(action, "Delete") {
			color = "Red"
		}
		rows[i] = []cell{{filepath.Base(filepath.FromSlash(item.RelPath)), ""}, {folder, ""}, {action, color}}
	}
	return rows
}

// targetTree records which paths exist in the target commit, so we know what can be restored.
func targetTree(root, ref string) (map[string]bool, bool) {
	out, ok := git(root, "ls-tree", "-r", "--name-only", ref)
	if !ok {
		return nil, false
	}
	m := map[string]bool{}
	for _, p := range nonEmptyLines(out) {
		m[p] = true
	}
	return m, true
}

// undoRunGitSilent runs a git change without echoing its normal output.
func undoRunGitSilent(root string, args ...string) bool {
	_, code := gitCode(root, args...)
	return code == 0
}

// restoreUndoItems puts each item back the way it was at ref. It returns how many succeeded and
// the paths that failed. lookup (used from Step 7) maps a commit to a file's older path.
func restoreUndoItems(root, ref string, items []undoItem, lookup map[string]string) (int, []string) {
	tree, ok := targetTree(root, ref)
	if !ok {
		return 0, []string{"<target tree>"}
	}
	done := 0
	var failed []string
	for _, item := range items {
		target := item.TargetPath
		if target == "" {
			target = item.RelPath
			if lookup != nil && lookup[ref] != "" {
				target = lookup[ref]
			}
		}
		if tree[target] {
			// a renamed file: remove the new name first, then bring the old one back
			if target != item.RelPath {
				removed := undoRunGitSilent(root, "rm", "-f", "--", item.RelPath)
				if _, statErr := os.Stat(item.FullPath); !removed && statErr == nil {
					failed = append(failed, item.RelPath)
					continue
				}
			}
			restore := []string{"restore", "--source=" + ref, "--worktree", "--staged", "--", target}
			say("DarkGray", "Restoring target content: "+displayCommand(restore))
			if undoRunGitSilent(root, restore...) {
				done++
			} else {
				failed = append(failed, item.RelPath)
			}
			continue
		}
		// the path didn't exist at the target, so undoing means removing it
		say("DarkGray", "Removing path absent at target: "+displayCommand([]string{"rm", "-f", "--", item.RelPath}))
		if undoRunGitSilent(root, "rm", "-f", "--", item.RelPath) {
			done++
			continue
		}
		// untracked files aren't known to git rm, so delete them from disk directly
		if err := os.RemoveAll(item.FullPath); err != nil {
			failed = append(failed, item.RelPath)
			continue
		}
		_ = undoRunGitSilent(root, "add", "-u", "--", item.RelPath) // stage the removal if it was tracked
		done++
	}
	return done, failed
}

// undoFlowResult is what a mode returns: an exit code, and (from Step 8) the mode to switch to.
type undoFlowResult struct {
	code int
	mode string
}

// undoCommitRows formats commits as choices for commit-level undo.
func undoCommitRows(commits []commitInfo) [][]cell {
	rows := make([][]cell, len(commits))
	for i, c := range commits {
		color := "Gray"
		if i == 0 {
			color = "Cyan" // ID 1 is HEAD
		}
		rows[i] = []cell{{c.date.Format("2006-01-02 15:04"), color}, {c.hash, color}, {truncate(c.author, 20), color}, {truncate(c.message, 80), color}}
	}
	return rows
}

// undoPickCommit asks which commit to act on. picked is false if the person quit; bad is true
// after an error message has been printed.
func undoPickCommit(commits []commitInfo, action string) (chosen commitInfo, picked, bad bool) {
	wording := "reverse"
	if action != "r" {
		wording = "roll the branch back to"
	}
	a, got := prompt(fmt.Sprintf("Input the commit ID to %s, [blank] = default: 1, or 'q' to quit, and press enter", wording))
	a = strings.TrimSpace(a)
	if !got || strings.EqualFold(a, "q") {
		fmt.Println("Quit.")
		return commitInfo{}, false, false
	}
	if a == "" {
		a = "1"
	}
	id, err := strconv.Atoi(a)
	if err != nil || id < 1 || id > len(commits) {
		errBlock(fmt.Sprintf("Error: Invalid commit ID '%s'. Aborting.", a))
		return commitInfo{}, false, true
	}
	return commits[id-1], true, false
}

// runUndoCommitFlow is commit-level undo. This step only does revert.
func runUndoCommitFlow(root string, max int) undoFlowResult {
	branch := checkedOutBranch(root)
	if branch == "" {
		errBlock("Error: Detached HEAD detected. Commit mode currently expects a branch checkout. Aborting.")
		return undoFlowResult{code: 1}
	}
	commits, ok := recentCommits(root, max, "", "", nil)
	if !ok {
		return undoFlowResult{code: 1}
	}
	if len(commits) == 0 {
		say("Yellow", "No commits found. Aborting.")
		return undoFlowResult{}
	}
	table("Recent commits reachable from '"+branch+"':", []string{"Date", "Hash", "Author", "Message"}, undoCommitRows(commits), true)
	fmt.Println("ID 1 is current HEAD.")
	fmt.Println("Choose how you want to undo your changes:")
	fmt.Println("Revert operates on one selected commit; reset rolls the branch back to a selected point in history.")
	fmt.Println("  r = revert            add a new commit that reverses one selected commit")
	fmt.Println("  s = reset --soft      keep the undone commits' changes staged")
	fmt.Println("  m = reset --mixed     keep the undone commits' changes unstaged")
	fmt.Println("  h = reset --hard      discard the undone commits' changes")
	action, got := prompt("Input an undo option or 'q' to quit, and press enter")
	action = strings.ToLower(strings.TrimSpace(action))
	if !got || action == "q" {
		fmt.Println("Quit.")
		return undoFlowResult{}
	}
	if action != "r" && action != "s" && action != "m" && action != "h" {
		errBlock(fmt.Sprintf("Error: Invalid undo option '%s'. Aborting.", action))
		return undoFlowResult{code: 1}
	}

	chosen, picked, bad := undoPickCommit(commits, action)
	if bad {
		return undoFlowResult{code: 1}
	}
	if !picked {
		return undoFlowResult{}
	}
	head, headOK := git(root, "rev-parse", "--short", "HEAD")
	if !headOK {
		errBlock("Error: failed to determine HEAD revision. Aborting.")
		return undoFlowResult{code: 1}
	}
	if action != "r" && chosen.hash == strings.TrimSpace(head) {
		errBlock("Error: the selected commit is already HEAD; resetting to HEAD would not change the branch. Aborting.")
		return undoFlowResult{code: 1}
	}
	aheadRaw, _ := git(root, "rev-list", "--count", chosen.hash+"..HEAD")
	if action == "r" {
		fmt.Printf("Selected commit to reverse: %s %s\n", chosen.hash, chosen.message)
	} else {
		fmt.Printf("Selected branch rollback target: %s %s\nCommits above target: %s\n", chosen.hash, chosen.message, strings.TrimSpace(aheadRaw))
	}

	// a revert needs a clean tree; offer to stash instead of failing halfway
	if action == "r" {
		dirty, statusOK := readStatus(root)
		if !statusOK {
			errBlock("Error: failed to read git status. Aborting.")
			return undoFlowResult{code: 1}
		}
		if len(dirty) > 0 {
			say("Yellow", fmt.Sprintf("You have uncommitted changes in %d file(s), and git revert is likely to be blocked:", len(dirty)))
			for _, item := range dirty {
				fmt.Println(" - " + item.path)
			}
			choice, _ := prompt("Input 's' to stash changes and continue with revert, or 'q' to quit, and press enter")
			choice = strings.ToLower(strings.TrimSpace(choice))
			if choice == "q" {
				fmt.Println("Quit.")
				return undoFlowResult{}
			}
			if choice != "s" {
				errBlock(fmt.Sprintf("Error: Invalid input '%s'. Aborting.", choice))
				return undoFlowResult{code: 1}
			}
			if !stashPush(root, true, false, "ezgit undo auto-stash before revert of "+chosen.hash) {
				return undoFlowResult{code: 1}
			}
			fmt.Println("Local changes stashed. Inspect them before running git stash pop if the reverted commit touched the same files.")
		}

		// a merge commit has several parents, so git needs to know which side counts as "the mainline"
		parentList, parentOK := commitParents(root, chosen.hash)
		if !parentOK || len(parentList) == 0 {
			errBlock(fmt.Sprintf("Error: Could not determine parent information for '%s'. Aborting.", chosen.hash))
			return undoFlowResult{code: 1}
		}
		args := []string{"revert", "--no-edit"}
		if len(parentList) > 1 {
			say("Yellow", fmt.Sprintf("Selected commit is a merge commit with %d parents.", len(parentList)))
			for i, parent := range parentList {
				fmt.Printf("  %d = %s\n", i+1, parent)
			}
			mainline, _ := prompt(fmt.Sprintf("Input mainline parent number (1-%d) or 'q' to quit, and press enter", len(parentList)))
			if strings.EqualFold(strings.TrimSpace(mainline), "q") {
				fmt.Println("Quit.")
				return undoFlowResult{}
			}
			n, err := strconv.Atoi(strings.TrimSpace(mainline))
			if err != nil || n < 1 || n > len(parentList) {
				errBlock(fmt.Sprintf("Error: Invalid mainline parent '%s'. Aborting.", mainline))
				return undoFlowResult{code: 1}
			}
			args = append(args, "-m", strconv.Itoa(n))
		}
		args = append(args, chosen.hash)

		say("DarkGray", "Reverting commit with default git message: "+displayCommand(args))
		if !runGit(root, args...) {
			errBlock("Error: Revert failed.")
			if unmerged, _ := unmergedPaths(root); len(unmerged) > 0 {
				steps := opRevert.steps()
				fmt.Printf("Revert produced conflicts. Resolve them and run `%s`, or cancel with `%s`.\n", steps.continueHint(), steps.abortHint())
			} else {
				fmt.Println("Check git status for details, then retry when ready.")
			}
			return undoFlowResult{code: 1}
		}
		say("Green", "Revert complete. History preserved with a new inverse commit.")
		return undoFlowResult{}
	}
	// ---- reset: soft, mixed or hard ----
	dirty, statusOK := readStatus(root)
	if !statusOK {
		errBlock("Error: failed to read git status. Aborting.")
		return undoFlowResult{code: 1}
	}
	if len(dirty) > 0 {
		say("Yellow", "Working tree is not clean. Rewrite modes are blocked to keep this safe.")
		fmt.Println("Commit, stash, or clean your changes first, then rerun: ezgit undo --commit")
		return undoFlowResult{code: 1}
	}
	if upstream := upstreamOf(root, ""); upstream != "" {
		countRaw, countCode := gitCode(root, "rev-list", "--count", chosen.hash+".."+upstream)
		count, _ := strconv.Atoi(strings.TrimSpace(countRaw))
		if countCode == 0 && count > 0 {
			say("Red", fmt.Sprintf("Warning: %d commit(s) beyond your target are already on '%s'.", count, upstream))
			fmt.Println("Rewriting history will diverge from the shared remote and require a force-push.")
			answer, _ := prompt("Input 'y' to continue anyway, or anything else to cancel, and press enter")
			if strings.TrimSpace(answer) != "y" {
				fmt.Println("Cancelled.")
				return undoFlowResult{}
			}
		}
	}

	mode := map[string]string{"s": "soft", "m": "mixed", "h": "hard"}[action]
	if action == "h" {
		say("Red", "WARNING: reset --hard discards local state to match the target commit exactly.")
		phrase, _ := prompt("Type 'hard reset' exactly to continue")
		if phrase != "hard reset" {
			say("Yellow", "Confirmation failed. Aborting.")
			return undoFlowResult{}
		}
	}
	backup, backupOK := createBackupBranch(root, "HEAD")
	if !backupOK {
		errBlock("Error: Failed to create safety branch. Aborting.")
		return undoFlowResult{code: 1}
	}
	resetArgs := []string{"reset", "--" + mode, chosen.hash}
	say("DarkGray", "Executing reset: "+displayCommand(resetArgs))
	if !runGit(root, resetArgs...) {
		errBlock(fmt.Sprintf("Error: %s reset failed. Backup branch retained: %s", strings.ToUpper(mode[:1])+mode[1:], backup))
		fmt.Printf("Recover with: git switch %s\n", backup)
		return undoFlowResult{code: 1}
	}
	say("Green", fmt.Sprintf("Reset complete. Backup branch: %s", backup))
	switch action {
	case "s":
		fmt.Println("Your undone commits are now staged as changes.")
	case "m":
		fmt.Println("Your undone commits are now local unstaged changes.")
	case "h":
		fmt.Printf("If needed, recover with: git switch %s\n", backup)
	}
	return undoFlowResult{}
}

// createBackupBranch protects the current commit before undo rewrites the branch.
func createBackupBranch(root, target string) (string, bool) {
	branch := checkedOutBranch(root)
	if branch == "" {
		branch = "detached"
	}
	invalid := regexp.MustCompile(`[^a-zA-Z0-9._/-]`)
	branch = invalid.ReplaceAllString(branch, "-")
	now := time.Now()
	stamp := fmt.Sprintf("%s-%03d", now.Format("20060102-150405"), now.Nanosecond()/1_000_000)
	name := fmt.Sprintf("undo-backup/%s-%s", stamp, branch)
	say("DarkGray", "Creating safety backup branch: "+displayCommand([]string{"branch", name}))
	return name, runGit(root, "branch", name, target)
}

// historyPathLookup finds the path a file had at each recent commit, following renames.
func historyPathLookup(root, path string, count int) (map[string]string, bool) {
	out, ok := git(root, "log", "--follow", "-z", "-n", strconv.Itoa(count), "--format=C=%h", "--name-status", "--", path)
	if !ok {
		return nil, false
	}
	t := strings.Split(out, "\x00")
	m := map[string]string{}
	var hash string
	for i := 0; i < len(t); i++ {
		if t[i] == "" {
			continue
		}
		if strings.HasPrefix(t[i], "C=") {
			hash = strings.TrimSpace(t[i][2:])
			continue
		}
		if i+1 >= len(t) {
			break
		}
		if strings.HasPrefix(t[i], "R") {
			if i+2 >= len(t) {
				return nil, false
			}
			m[hash] = t[i+2]
			i += 2
		} else {
			m[hash] = t[i+1]
			i++
		}
	}
	return m, true
}

// undoTrackedFiles lists tracked files matching the filter, sorted by folder then name.
func undoTrackedFiles(root, filter string) ([]string, bool) {
	out, ok := git(root, "ls-files")
	if !ok {
		errBlock("Error: failed to list tracked files. Aborting.")
		return nil, false
	}
	var paths []string
	for _, p := range nonEmptyLines(out) {
		if matchesFilter(p, filter) {
			paths = append(paths, p)
		}
	}
	sort.Slice(paths, func(i, j int) bool {
		di, dj := filepath.Dir(paths[i]), filepath.Dir(paths[j])
		if di == dj {
			return filepath.Base(paths[i]) < filepath.Base(paths[j])
		}
		return di < dj
	})
	return paths, true
}

func undoRollbackFileRows(paths []string) [][]cell {
	rows := make([][]cell, len(paths))
	for i, p := range paths {
		dir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(p)))
		if dir == "" {
			dir = "."
		}
		rows[i] = []cell{{filepath.Base(filepath.FromSlash(p)), ""}, {dir, ""}}
	}
	return rows
}

// runUndoFileRollbackFlow picks a tracked file, then an older commit, and restores the file to it.
func runUndoFileRollbackFlow(root, filter, explicit string, max int) undoFlowResult {
	selectedPath := ""
	if explicit != "" {
		if filepath.IsAbs(explicit) {
			errBlock("Error: --path must be relative to the repository root.")
			return undoFlowResult{code: 1}
		}
		selectedPath = filepath.ToSlash(filepath.Clean(explicit))
		if _, code := gitCode(root, "ls-files", "--error-unmatch", "--", selectedPath); code != 0 {
			errBlock(fmt.Sprintf("Error: tracked path '%s' was not found.", selectedPath))
			return undoFlowResult{code: 1}
		}
	} else {
		paths, ok := undoTrackedFiles(root, filter)
		if !ok {
			return undoFlowResult{code: 1}
		}
		if len(paths) == 0 {
			fmt.Printf("No tracked files found (filter: '%s').\n", filter)
			return undoFlowResult{}
		}
		table("Tracked files:", []string{"File Name", "Path"}, undoRollbackFileRows(paths), true)
		a, got := prompt("Input file ID to browse history, or 'q' to quit, and press enter")
		a = strings.ToLower(strings.TrimSpace(a))
		if !got || a == "q" {
			fmt.Println("Quit.")
			return undoFlowResult{}
		}
		id, err := strconv.Atoi(a)
		if err != nil || id < 1 || id > len(paths) {
			errBlock(fmt.Sprintf("Error: Invalid file ID '%s'. Aborting.", a))
			return undoFlowResult{code: 1}
		}
		selectedPath = paths[id-1]
	}

	commits, ok := recentCommits(root, max, "History for '"+selectedPath+"':", "", []string{selectedPath})
	if !ok {
		return undoFlowResult{code: 1}
	}
	if len(commits) == 0 {
		say("Yellow", fmt.Sprintf("No commit history found for '%s'.", selectedPath))
		return undoFlowResult{}
	}
	lookup, lookupOK := historyPathLookup(root, selectedPath, max)
	if !lookupOK {
		errBlock(fmt.Sprintf("Error: failed to determine historical paths for '%s'. Aborting.", selectedPath))
		return undoFlowResult{code: 1}
	}
	a, got := prompt("Input commit ID to restore this file to, or 'q' to quit, and press enter")
	a = strings.ToLower(strings.TrimSpace(a))
	if !got || a == "q" {
		fmt.Println("Quit.")
		return undoFlowResult{}
	}
	id, err := strconv.Atoi(a)
	if err != nil || id < 1 || id > len(commits) {
		errBlock(fmt.Sprintf("Error: Invalid commit ID '%s'. Aborting.", a))
		return undoFlowResult{code: 1}
	}
	chosen := commits[id-1]

	status, ok := readStatus(root)
	if !ok {
		errBlock("Error: failed to read git status. Aborting.")
		return undoFlowResult{code: 1}
	}
	for _, e := range status {
		if e.path == selectedPath {
			say("Yellow", fmt.Sprintf("'%s' has uncommitted changes that will be discarded by this restore.", selectedPath))
			break
		}
	}
	for {
		confirm, _ := prompt(fmt.Sprintf("Input 'y' to restore '%s' to its state at %s (%s), 'd' to preview the diff first, or anything else to cancel, and press enter", selectedPath, chosen.hash, chosen.message))
		if strings.TrimSpace(confirm) == "d" {
			diffPath := selectedPath
			if old := lookup[chosen.hash]; old != "" {
				diffPath = old
			}
			say("DarkGray", "Previewing what this restore would change: "+displayCommand([]string{"diff", chosen.hash, "--", diffPath}))
			_ = runGit(root, "diff", chosen.hash, "--", diffPath)
			continue
		}
		if strings.TrimSpace(confirm) != "y" {
			fmt.Println("Cancelled.")
			return undoFlowResult{}
		}
		break
	}
	item := undoItem{RelPath: selectedPath, FullPath: filepath.Join(root, filepath.FromSlash(selectedPath))}
	done, failed := restoreUndoItems(root, chosen.hash, []undoItem{item}, lookup)
	if done != 1 || len(failed) > 0 {
		errBlock("Error: Restore failed. Check git status for details.")
		return undoFlowResult{code: 1}
	}
	fmt.Printf("'%s' restored to its state at %s and staged. To finalise, run: ezgit commit\n", selectedPath, chosen.hash)
	return undoFlowResult{}
}

func runUndo(args []string) int {
	fs, _ := flagsFor("undo")
	var target, filter string
	var commit bool
	var max int
	for _, name := range []string{"commit", "Commit"} {
		fs.BoolVar(&commit, name, false, "revert or reset to a selected commit")
	}
	fs.IntVar(&max, "n", 20, "maximum commits to show")
	fs.IntVar(&max, "max-commits", 20, "maximum commits to show")
	for _, name := range []string{"branch-target", "BranchTarget"} {
		fs.StringVar(&target, name, "", "compare against this revision (default: the trunk branch)")
	}
	for _, name := range []string{"text-filter", "TextFilter"} {
		fs.StringVar(&filter, name, "", "only list files whose path contains this text (wildcards work)")
	}
	for _, name := range []string{"file-rollback", "FileRollback"} {
		fs.BoolVar(&fileRollback, name, false, "restore a tracked file from an older commit")
	}
	for _, name := range []string{"path", "Path"} {
		fs.StringVar(&path, name, "", "path for File Rollback (relative to the repository root)")
	}
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	root := preflight()

	if max < 1 {
		return usageError("--max-commits must be at least 1")
	}
	if commit {
		return runUndoCommitFlow(root, max).code
	}

	if commit && fileRollback {
		return usageError("undo modes are mutually exclusive")
	}
	if fileRollback {
		return runUndoFileRollbackFlow(root, filter, path, max).code
	}

	// default comparison point: the trunk branch
	if target == "" {
		trunk := resolveTrunk(root)
		if !trunk.ok {
			errBlock("Error: could not determine a trunk branch. " + trunk.err + " Specify --branch-target and try again. Aborting.")
			return 1
		}
		target = trunk.remoteName
	}
	if !isCommit(root, target) {
		errBlock(fmt.Sprintf("Error: Target ref '%s' does not exist. Aborting.", target))
		return 1
	}
	effective, ok := resolveUndoTarget(root, target)
	if !ok {
		errBlock(fmt.Sprintf("Error: could not resolve a comparison point for '%s'.", target))
		return 1
	}
	head, _ := git(root, "rev-parse", "HEAD")
	atHead := strings.TrimSpace(head) == effective
	if atHead {
		fmt.Printf("Comparing against HEAD (commit %s), only uncommitted changes will be found.\n", effective)
	} else {
		fmt.Printf("Comparing against the commit where your branch diverged from %s (%s)\n", target, effective)
	}

	items, ok := changedUndoItems(root, effective)
	if !ok {
		errBlock("Error: could not inspect working tree differences. Aborting.")
		return 1
	}
	if len(items) == 0 {
		fmt.Printf("No changes of yours detected vs %s.\n", target)
		return 0 // Step 8 turns this into a mode-switch prompt
	}
	var candidates []undoItem
	for _, item := range items {
		if matchesFilter(item.RelPath, filter) {
			candidates = append(candidates, item)
		}
	}
	if len(candidates) == 0 {
		fmt.Printf("No files matching text filter: '%s' found.\n", filter)
		return 0
	}

	// blank = the most recently modified file
	defaultID := 1
	for i := 1; i < len(candidates); i++ {
		if candidates[i].modified.After(candidates[defaultID-1].modified) {
			defaultID = i + 1
		}
	}
	table("File changes vs "+target+":", []string{"File Name", "Folder", "Action"}, undoFileRows(candidates), true)
	fmt.Println("Syntax: separate IDs with spaces, use ranges, and prefix exclusions with ^ (for example 1-3 5 ^2).")
	a, got := prompt(fmt.Sprintf("Input ID(s) of files to revert, [blank] = default: %d, 'a' for all, or 'q' to quit, and press enter", defaultID))
	a = strings.ToLower(strings.TrimSpace(a))
	if !got || a == "q" {
		fmt.Println("Quit.")
		return 0
	}
	if a == "" {
		a = strconv.Itoa(defaultID)
	}
	ids, reason := resolveSelection(expandAllSelection(a, len(candidates)), len(candidates))
	if reason != "" {
		errBlock("Error: " + reason + " Aborting.")
		return 1
	}
	if len(ids) == 0 {
		say("Yellow", "No files remain after exclusions. Aborting.")
		return 0
	}
	selected := make([]undoItem, 0, len(ids))
	for _, id := range ids {
		selected = append(selected, candidates[id-1])
	}

	fmt.Println()
	table("The following files will be reverted:", []string{"File Name", "Folder", "Action"}, undoFileRows(selected), true)
	fmt.Println("Files marked Restore: content will be reverted to before your changes, and staged.")
	fmt.Println("Files marked Delete: removed because they don't exist at the target commit.")
	confirm, _ := prompt("Input 'y' to confirm, or anything else to cancel, and press enter")
	if strings.TrimSpace(confirm) != "y" {
		fmt.Println("Cancelled.")
		return 0
	}

	done, failed := restoreUndoItems(root, effective, selected, nil)
	if len(failed) > 0 {
		errBlock(fmt.Sprintf("Restore incomplete: %d of %d file(s) completed. Failed file(s): %s", done, len(selected), strings.Join(failed, ", ")))
		return 1
	}
	if done == 0 {
		fmt.Println("No files were changed.")
		return 0
	}
	fmt.Printf("%d of %d file(s) reverted and staged.\n", done, len(selected))
	remaining, _ := git(root, "status", "--porcelain")
	if atHead {
		if n := len(nonEmptyLines(remaining)); n == 0 {
			fmt.Println("Your working tree is now clean and matches your last commit.")
		} else {
			fmt.Printf("%d file(s) still have uncommitted changes. Run ezgit undo to revert them, or ezgit commit to keep them.\n", n)
		}
	} else {
		fmt.Println("To finalise these changes, make a commit by running: ezgit commit")
	}
	return 0
}
