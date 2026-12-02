// undo.go - `ezgit undo`: take back changes safely.
package main

import (
	"fmt"
	"os"
	"path/filepath"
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
	return 0
}