package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// workChange is kept as a named alias so stash code stays descriptive while
// sharing the common file-change representation with other workflows.
type workChange = fileChange

// stashPushArgs builds a `git stash push` command. Paths must come after "--" so git
// treats them as paths and not options.
func stashPushArgs(include, keep bool, message string, paths []string) []string {

	args := []string{"stash", "push"}
	if include {
		args = append(args, "-u") // also stash untracked
	}
	if keep {
		args = append(args, "--keep-index") //leave staged changes staged
	}
	if strings.TrimSpace(message) != "" {
		args = append(args, "-m", message)
	}
	if len(paths) > 0 {
		args = append(args, "--")
		args = append(args, paths...)
	}

	return args
}

func pushStash(root string, include bool, keep bool, message string, paths []string) bool {
	args := stashPushArgs(include, keep, message, paths)
	say("DarkGray", "Stashing changes: "+displayCommand(args))
	if !runGit(root, args...) {
		return false
	}
	say("Green", "Stash created successfully")
	return true
}

func workingChanges(root string) ([]workChange, bool) {
	// -z matters because git paths can contain spaces or unusual characters
	say("DarkGray", "Checking working tree: git status --untracked-files=all")
	raw, ok := git(root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if !ok {
		return nil, false
	}
	var out []workChange
	for _, record := range parseGitStatusZ(raw) {
		code, path, orig := record.code, record.path, record.orig
		t := time.Time{}
		if code[1] != 'D' { // a file deleted in the working tree has nothing to stat
			if s, e := os.Stat(filepath.Join(root, filepath.FromSlash(path))); e == nil {
				t = s.ModTime()
			}
		}
		out = append(out, workChange{
			gitPath:   gitPath{path: path, orig: orig},
			code:      code,
			state:     code,
			untracked: code == "??",
			modified:  t,
		})
	}
	return out, true
}

func stashChangeRows(changes []workChange) [][]cell {
	rows := make([][]cell, len(changes))
	latest := time.Time{}
	for _, change := range changes {
		if change.modified.After(latest) {
			latest = change.modified
		}
	}
	for i, change := range changes {
		modified := ""
		if !change.modified.IsZero() {
			modified = change.modified.Format("2006-01-02 15:04")
		}
		label, colour := describe(change.state)
		modifiedColour := "DarkGray"
		if modified != "" && modified == latest.Format("2006-01-02 15:04") {
			modifiedColour = "Cyan"
		}
		dir := filepath.Dir(filepath.FromSlash(change.path))
		rows[i] = []cell{{modified, modifiedColour}, {label, colour}, {filepath.Base(filepath.FromSlash(change.path)), ""}, {dir, ""}}
	}
	return rows
}

func runStash(args []string) int {
	fs, _ := flagsFor("stash")
	push := fs.Bool("push", false, "create a stash without opening the interactive manager")
	inc := fs.Bool("include-untracked", false, "include untracked files")
	keep := fs.Bool("keep-index", false, "leave staged changes in the index")
	msg := fs.String("message", "", "stash message")
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	root := preflight()

	if *push {
		if !pushStash(root, *inc, *keep, *msg, nil) {
			errBlock("Error: Failed to create stash. Aborting.")
			return 1
		}
		return 0
	}

	changes, ok := workingChanges(root)
	if !ok {
		errBlock("Error: could not retrieve Git status. Aborting.")
		return 1
	}
	if len(changes) == 0 {
		fmt.Println("Working tree is clean, no changes to stash.")
		return 0
	}
	table(fmt.Sprintf("You have %d uncommitted change(s) in your working tree:", len(changes)),
		[]string{"Modified", "Status", "File Name", "Path"}, stashChangeRows(changes), true)
	return 0
}
