package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

var unstageConflictCodes = map[string]bool{
	"UU": true, "AA": true, "DD": true, "UA": true, "AU": true, "UD": true, "DU": true,
}

type stagedRow struct {
	fileChange
	fullState string // original two-column porcelain code, including working-tree state
}

func parseStagedRows(raw, root, numstat string) []stagedRow {
	// Match numstat paths to porcelain entries so the table can show line counts.
	stats := parseGitNumstat(numstat)
	var rows []stagedRow
	for _, record := range parseGitStatusZ(raw) {
		code, path, orig := record.code, record.path, record.orig
		// Conflicts are left alone; restore --staged cannot safely resolve them.
		if code[0] == ' ' || code == "??" || unstageConflictCodes[code] {
			continue
		}
		t := time.Time{}
		if code[1] != 'D' {
			if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err == nil {
				t = st.ModTime()
			}
		}
		s := stats[path]
		rows = append(rows, stagedRow{
			fileChange: fileChange{
				gitPath:   gitPath{path: path, orig: orig},
				code:      string(code[0]) + " ",
				modified:  t,
				stats:     s,
			},
			fullState: code,
		})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		iDir, jDir := strings.ToLower(filepath.Dir(rows[i].path)), strings.ToLower(filepath.Dir(rows[j].path))
		if iDir != jDir {
			return iDir < jDir
		}
		return strings.ToLower(filepath.Base(rows[i].path)) < strings.ToLower(filepath.Base(rows[j].path))
	})
	return rows
}

func runUnstage(args []string) int {
	// Unstaging changes only the index; the working-tree files remain untouched.
	fs, o := flagsFor("unstage")
	var patchMode bool
	fs.BoolVar(&patchMode, "p", false, "pick hunks (parts of files) to unstage, after picking the files")
	fs.BoolVar(&patchMode, "patch", false, "the same as -p")
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	root := preflight()
	showTip(*o, "Unstaging takes a file back out of the index (what's lined up for your next commit).\nYour edits stay on disk as unstaged changes - nothing is thrown away. To discard edits, use gitundo instead.\nWith -p you then see each file's staged changes in hunks and unstage only the hunks you pick.")
	say("DarkGray", "Checking working tree status: git status")
	raw, ok := git(root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if !ok {
		errBlock("Error: could not retrieve Git status. Aborting.")
		return 1
	}
	say("DarkGray", "Retrieving line-change volume: git diff --cached --numstat")
	num, _ := git(root, "-c", "core.quotepath=off", "diff", "--cached", "--numstat")
	rows := parseStagedRows(raw, root, num)
	if len(rows) == 0 {
		fmt.Println("Nothing is staged, so there's nothing to unstage.")
		for _, e := range parseStatus(raw) {
			if len(e.code) == 2 && e.code[1] != ' ' {
				fmt.Print("To stage files, run: ")
				say("Magenta", "gitadd")
				break
			}
		}
		return 0
	}
	latest := time.Time{}
	for _, r := range rows {
		if r.modified.After(latest) {
			latest = r.modified
		}
	}
	tableRows := make([][]cell, len(rows))
	for i, r := range rows {
		label, color := describe(r.code)
		mt := r.modified.Format("2006-01-02 15:04")
		adds, dels := strconv.Itoa(r.stats.insertions), strconv.Itoa(r.stats.deletions)
		if r.stats.binary {
			adds, dels = "-", "-"
		}
		tableRows[i] = []cell{{label, color}, {mt, func() string {
			if r.modified.Format("2006-01-02 15:04") == latest.Format("2006-01-02 15:04") {
				return "Cyan"
			}
			return "DarkGray"
		}()}, {filepath.Base(filepath.FromSlash(r.path)), ""}, {adds, "DarkGray"}, {dels, "DarkGray"}, {filepath.Dir(filepath.FromSlash(r.path)), ""}}
	}
	table("Staged changes that can be unstaged:", []string{"Status", "Modified", "File Name", "+", "-", "Path"}, tableRows, true)
	for _, r := range rows {
		if len(r.fullState) == 2 && r.fullState[1] != ' ' {
			say("DarkGray", "Note: some of these files also have unstaged edits; unstaging folds the staged edits back in with them.")
			break
		}
	}
	say("DarkGray", "Syntax: separate by spaces for the listed IDs, hyphenate for the IDs in a range, prefix IDs with ^ to exclude them e.g. 1-3 5 ^2")
	answer, _ := prompt("Input ID(s) of files to unstage, [blank] = default, 'a' for all, 'n' for none, or 'q' to quit, and press enter")
	answer = strings.TrimSpace(strings.ToLower(answer))
	if answer == "" {
		var defaults []string
		for i, r := range rows {
			if r.modified.Format("2006-01-02 15:04") == latest.Format("2006-01-02 15:04") {
				defaults = append(defaults, strconv.Itoa(i+1))
			}
		}
		if len(defaults) == 0 {
			defaults = []string{"1"}
		}
		answer = strings.Join(defaults, " ")
	}
	if answer == "q" || answer == "n" {
		fmt.Println("No files selected for unstaging. Everything staged will remain staged.")
		return 0
	}
	var ids []int
	if answer == "a" {
		for i := range rows {
			ids = append(ids, i+1)
		}
	} else {
		var reason string
		ids, reason = resolveSelection(answer, len(rows))
		if reason != "" {
			errBlock("Error: " + reason + " Aborting.")
			return 1
		}
		if len(ids) == 0 {
			fmt.Println("No files remain after exclusions. Aborting.")
			return 0
		}
	}
	_, head := git(root, "rev-parse", "-q", "--verify", "HEAD")
	if patchMode {
		picked := make([]stagedRow, 0, len(ids))
		for _, id := range ids {
			picked = append(picked, rows[id-1])
		}
		return unstageHunks(root, picked, head)
	}
	fmt.Printf("Preparing to unstage %d file(s)\n", len(ids))
	for position, id := range ids {
		r := rows[id-1]
		paths := []string{r.path}
		if r.orig != "" {
			// Git status reports the old path separately for renames and copies.
			paths = append(paths, r.orig)
		}
		cmd := unstageFileArgs(head, paths)
		description := fmt.Sprintf("Unstaging file %d of %d", position+1, len(ids))
		if !head {
			description += " (no commits yet, so no HEAD to restore from)"
		}
		say("DarkGray", description+": "+displayCommand(cmd))
		if !runGit(root, cmd...) {
			errBlock("Error: Git failed while unstaging '" + r.path + "'. Aborting.")
			return 1
		}
	}
	say("DarkGray", "Checking unstaging result: git status")
	after, statusOK := readStatus(root)
	remaining := 0
	if !statusOK {
		remaining = len(ids)
	}
	if statusOK {
		// Re-read status because each selected file may have had a different result.
		for _, id := range ids {
			for _, e := range after {
				if e.path == rows[id-1].path && e.code[0] != ' ' && e.code != "??" {
					remaining++
				}
			}
		}
	}
	if remaining == 0 {
		say("Green", fmt.Sprintf("Unstaging complete: all %d selected file(s) unstaged. Your edits are still on disk.", len(ids)))
	} else {
		say("Yellow", fmt.Sprintf("Unstaging complete. Warning: %d of %d selected file(s) still have staged changes.", remaining, len(ids)))
	}
	return 0
}

// unstageFileArgs is the git command that takes whole files back out of the staging area. Without
// a first commit (no HEAD) there is nothing to restore them from, so they are removed from the
// index instead; either way the files on disk are left alone.
func unstageFileArgs(head bool, paths []string) []string {
	if head {
		return append([]string{"restore", "--staged", "--"}, paths...)
	}
	return append([]string{"rm", "--cached", "--quiet", "--"}, paths...)
}

// unstageHunks is the -p half of `ezgit unstage`: the picked files' staged changes are shown hunk
// by hunk, and only the hunks chosen are taken back out. Your files on disk don't change.
func unstageHunks(root string, picked []stagedRow, head bool) int {
	var paths []string
	for _, r := range picked {
		paths = append(paths, r.path)
		if r.orig != "" {
			paths = append(paths, r.orig) // a renamed file's old name is part of the staged change too
		}
	}

	fmt.Println()
	say("DarkGray", "Reading the staged changes hunk by hunk: "+displayCommand(hunkDiffArgs(paths, true)))
	files, ok := fileHunks(root, paths, true)
	if !ok {
		errBlock("Error: could not read the staged changes of the chosen files. Aborting.")
		return 1
	}
	if len(files) == 0 {
		fmt.Println("The chosen files have no staged changes left to unstage.")
		return 0
	}

	choices, code, quit := pickHunks(files, "unstage")
	if code != 0 || quit {
		return code
	}
	if len(choices) == 0 {
		fmt.Println("No hunks selected for unstaging. Everything staged will remain staged.")
		return 0
	}

	fmt.Println()
	if _, ok := applyHunkChoices(root, choices, true, func(f filePatch) []string {
		return unstageFileArgs(head, []string{f.path})
	}); !ok {
		return 1
	}

	hunks, wholeFiles := countHunkChoices(choices)
	say("Green", fmt.Sprintf("Unstaging complete: %d hunk(s) and %d whole file(s) unstaged. Your edits are still on disk.", hunks, wholeFiles))
	// `git diff --cached --quiet` exits with 1 when something is still staged
	if _, left := gitCode(root, append([]string{"diff", "--cached", "--quiet", "--"}, paths...)...); left == 1 {
		say("DarkGray", "The hunks you didn't pick are still staged. To pick more, run: ezgit unstage -p")
	}
	return 0
}
