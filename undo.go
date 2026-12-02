// undo.go - `ezgit undo`: take back changes safely.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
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

func runUndo(args []string) int {
	fs, _ := flagsFor("undo")
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	root := preflight()

	target, ok := resolveUndoTarget(root, "HEAD")
	if !ok {
		errBlock("Error: could not resolve HEAD. Does this repository have any commits yet? Aborting.")
		return 1
	}
	say("DarkGray", "Comparing your files with the last commit: git diff HEAD --name-status")
	items, ok := changedUndoItems(root, target)
	if !ok {
		errBlock("Error: could not inspect working tree differences. Aborting.")
		return 1
	}
	if len(items) == 0 {
		fmt.Println("No uncommitted changes to undo.")
		return 0
	}
	table("File changes vs HEAD:", []string{"File Name", "Folder", "Action"}, undoFileRows(items), true)

	// blank = the most recently modified file
	defaultID := 1
	for i := 1; i < len(items); i++ {
		if items[i].modified.After(items[defaultID-1].modified) {
			defaultID = i + 1
		}
	}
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
	ids, reason := resolveSelection(expandAllSelection(a, len(items)), len(items))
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
		selected = append(selected, items[id-1])
	}

	fmt.Println()
	table("The following files will be reverted:", []string{"File Name", "Folder", "Action"}, undoFileRows(selected), true)
	fmt.Println("Files marked Restore: content goes back to the last commit, and is staged.")
	fmt.Println("Files marked Delete: removed because they don't exist in the last commit.")
	confirm, _ := prompt("Input 'y' to confirm, or anything else to cancel, and press enter")
	if strings.TrimSpace(confirm) != "y" {
		fmt.Println("Cancelled.")
		return 0
	}

	done, failed := restoreUndoItems(root, target, selected, nil)
	if len(failed) > 0 {
		errBlock(fmt.Sprintf("Restore incomplete: %d of %d file(s) completed. Failed: %s", done, len(selected), strings.Join(failed, ", ")))
		return 1
	}
	fmt.Printf("%d of %d file(s) reverted and staged.\n", done, len(selected))
	return 0
}
