// undo.go - `ezgit undo`: take back changes safely.
package main

import (
	"fmt"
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
	raw, ok := git(root, "diff", target, "--name-status", "--find-renames", "-z", "--")
	if !ok {
		errBlock("Error: could not inspect working tree differences. Aborting.")
		return 1
	}
	items, good := parseUndoDiff(raw)
	if !good {
		errBlock("Error: could not read git's list of changed files. Aborting.")
		return 1
	}
	if len(items) == 0 {
		fmt.Println("No uncommitted changes to undo.")
		return 0
	}
	for i, it := range items {
		fmt.Printf("%d  %-4s %s\n", i+1, it.status, it.RelPath)
	}
	return 0
}
