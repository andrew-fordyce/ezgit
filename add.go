// add.go - `ezgit add`: interactive staging of changes with a coloured table. Port of
// Add-GitChange.ps1.
//
// Shows files that still have changes to stage, highlights the most recently edited ones, and lets
// you pick files by ID ("1-3 5 ^2"). Files that are already fully staged are not shown; a file with
// both staged and unstaged changes stays visible because there is still something left to stage.
package main

import (
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const timeLayout = "2006-01-02 15:04" // Go's way of writing yyyy-MM-dd HH:mm

// changedFile is one row of the staging table. The shared fileChange holds
// Git's path, status, timestamp, and numstat data; these fields are specific
// to how the add workflow presents that data.
type changedFile struct {
	fileChange
	fileName string
	dir      string // folder part of the path, "." for the repo root
}

// stashPush runs `git stash push` (the 's' switch). Returns false if git failed. With quiet, git's
// own "Saved working directory..." line is not shown (that is how `merge` uses it).
func stashPush(root string, includeUntracked, quiet bool, message string) bool {
	// Build the command first so the same arguments can be shown to the user.
	args := stashPushArgs(includeUntracked, false, message, nil)
	say("DarkGray", "Stashing changes: "+displayCommand(args))
	run := runGit
	if quiet {
		// Some callers use a stash as an implementation detail and do not need Git's summary.
		run = runGitQuiet
	}
	if !run(root, args...) {
		fmt.Println()
		say("Red", "Error: Failed to create stash. Aborting.")
		fmt.Println()
		return false
	}
	say("Green", "Stash created successfully.")
	return true
}

// formatSeconds rounds to 2 decimal places and drops trailing zeros (1.5, 0.05, 0).
func formatSeconds(d time.Duration) string {
	// Round before formatting so short operations do not produce noisy precision.
	return strconv.FormatFloat(math.Round(d.Seconds()*100)/100, 'f', -1, 64)
}

// runAdd is `ezgit add`: the interactive staging table. Returns the exit code.
func runAdd(args []string) int {
	code, _ := addChanges(args)
	return code
}

// addChanges does the work of `ezgit add`. carryOn tells a command that runs add first (such as
// `ezgit commit -a`) whether to keep going: true once files were staged, or when nothing needed
// staging; false if the person quit, stashed, switched to unstage, or something failed.
func addChanges(args []string) (code int, carryOn bool) {
	// Parse options before preflight so invalid input never touches the repository.
	fs, o := flagsFor("add")
	var patchMode bool
	fs.BoolVar(&patchMode, "p", false, "pick hunks (parts of files) to stage, after picking the files")
	fs.BoolVar(&patchMode, "patch", false, "the same as -p")
	if code, ok := parseFlags(fs, args); !ok {
		return code, false
	}

	// 1. preflight and tip
	root := preflight()

	showTip(*o, "Staging tells Git which changes you want included in your next commit.\n"+
		"This function shows your unstaged changes and lets you choose which ones to stage.\n"+
		"With -p you then see each file's changes in hunks (blocks of nearby lines) and stage only the hunks you pick.\n"+
		"To take staged files back out instead (your edits stay on disk), use ezgit unstage.")

	// 2. changed files
	say("DarkGray", "Checking working tree status: git status")
	entries, ok := readStatus(root)
	if !ok {
		fmt.Println()
		say("Red", "Error: could not retrieve Git status. Aborting.")
		fmt.Println()
		return 1, false
	}

	// Offer the unstage hand-off only when at least one entry has an index change.
	// anything staged makes the 'u' hand-off to unstage worth offering
	stagedExists := false
	for _, e := range entries {
		if e.code[0] != ' ' && e.code != "??" {
			stagedExists = true
		}
	}

	say("DarkGray", "Retrieving line-change volume: git diff --numstat")
	numOut, _ := git(root, "-c", "core.quotepath=off", "diff", "--numstat")
	stats := parseGitNumstat(numOut)

	var files []changedFile
	for _, e := range entries {
		// porcelain status is XY: X = index (staged), Y = working tree (unstaged).
		// only show entries that still have working-tree changes to stage
		if e.code[1] == ' ' {
			continue
		}

		fullPath := filepath.Join(root, filepath.FromSlash(e.path))
		state, _ := describe(e.code)

		// An untracked path may disappear between status and the filesystem check.
		if e.code == "??" {
			if _, err := os.Lstat(fullPath); err != nil {
				continue
			}
		}

		var modified time.Time
		if state != "Deleted" {
			if info, err := os.Lstat(fullPath); err == nil {
				modified = info.ModTime()
			}
		}

		stat, haveStat := stats[e.path]
		if e.code == "??" && !haveStat {
			d, _ := untrackedNumstat(root, fullPath)
			stat = d.stats()
		}

		trimmed := strings.TrimRight(e.path, "/") // untracked folders are reported as "dir/"
		files = append(files, changedFile{
			fileChange: fileChange{
				gitPath:   gitPath{path: e.path},
				code:      e.code,
				state:     state,
				modified:  modified,
				stats:     stat,
			},
			fileName: path.Base(trimmed),
			dir:      path.Dir(trimmed),
		})
	}

	if len(files) == 0 {
		fmt.Println()
		fmt.Println("No unstaged changes found. Any remaining changes are already staged.")
		if stagedExists {
			fmt.Print("To take files back out of the index, run: ")
			say("Magenta", "ezgit unstage")
		}
		fmt.Println()
		return 0, true
	}

	sort.SliceStable(files, func(i, j int) bool {
		a, b := strings.ToLower(files[i].dir), strings.ToLower(files[j].dir)
		if a != b {
			return a < b
		}
		return strings.ToLower(files[i].fileName) < strings.ToLower(files[j].fileName)
	})

	// 3. file table. The most recently edited minute is highlighted and becomes the default pick.
	latest := files[0].modified
	for _, f := range files {
		if f.modified.After(latest) {
			latest = f.modified
		}
	}
	latestStamp := latest.Format(timeLayout)

	var defaultIDs []string
	rows := make([][]cell, len(files))
	for i, f := range files {
		stamp := f.modified.Format(timeLayout)
		stampColor := "DarkGray"
		if stamp == latestStamp {
			stampColor = "Cyan"
			defaultIDs = append(defaultIDs, strconv.Itoa(i+1))
		}
		plus, minus := strconv.Itoa(f.stats.insertions), strconv.Itoa(f.stats.deletions)
		if f.stats.binary {
			plus, minus = "-", "-"
		}
		_, stateColor := describe(f.code)
		rows[i] = []cell{
			{f.state, stateColor},
			{stamp, stampColor},
			{f.fileName, ""},
			{plus, "DarkGray"},
			{minus, "DarkGray"},
			{f.dir, ""},
		}
	}
	table("Unstaged changes ready to stage:",
		[]string{"Status", "Modified", "File Name", "+", "-", "Path"}, rows, true)

	// explain the "staged and then edited again" case without complicating the table
	for _, f := range files {
		if f.code[0] != ' ' && f.code[0] != '?' && f.code[1] != ' ' {
			say("DarkGray", "Note: files with both staged and unstaged changes are shown because they still have changes available to stage.")
			break
		}
	}

	// 4. file selection
	defaultStr := strings.Join(defaultIDs, " ")

	say("DarkGray", "Syntax: separate by spaces for the listed IDs, hyphenate for the IDs in a range, prefix IDs with ^ to exclude them e.g. 1-3 5 ^2")
	switchText := "Switches: you can input 's' to stash your changes instead"
	if stagedExists {
		switchText += ", 'u' to unstage files instead (hands over to ezgit unstage)"
	}
	say("DarkGray", switchText)

	line, gotInput := prompt(fmt.Sprintf("Input ID(s) of files to stage, [blank] = default: %s, 'a' for all, 'n' for none, "+
		"a switch, or 'q' to quit, and press enter", defaultStr))
	selection := strings.TrimSpace(line)
	if !gotInput {
		selection = "q" // input ended: quit rather than silently staging the default
	} else if selection == "" {
		selection = defaultStr
	}
	is := func(word string) bool { return strings.EqualFold(selection, word) }

	if is("q") {
		fmt.Println()
		fmt.Println("Quit.")
		fmt.Println()
		return 0, false
	}

	// one-way hand-off to unstage: it reads status fresh, and this list would be stale afterwards.
	if is("u") && stagedExists {
		fmt.Println()
		say("DarkGray", "Handing over to: ezgit unstage")
		var unstageArgs []string
		if o.noTip {
			unstageArgs = []string{"--no-tip"} // tips were switched off for add, so keep them off
		}
		if patchMode {
			unstageArgs = append(unstageArgs, "-p") // and hunk picking stays on too
		}
		return runUnstage(unstageArgs), false
	}

	if is("s") {
		if !stashPush(root, true, false, "gitadd stash") {
			fmt.Println()
			say("Red", "Error: Failed to stash local changes. Aborting.")
			fmt.Println()
			return 1, false
		}
		fmt.Println()
		fmt.Println("Local changes stashed, if you want these changes back, run:")
		say("Magenta", "git stash pop")
		return 0, false
	}

	if is("n") {
		fmt.Println()
		fmt.Println("No files selected for staging. Any files already staged will remain staged.")
		fmt.Println()
		return 0, true
	}

	// Resolve the user's one-based IDs only after handling the simple switches.
	var valid []changedFile
	if is("a") {
		valid = files
	} else {
		ids, reason := resolveSelection(selection, len(files))
		if reason != "" {
			fmt.Println()
			say("Red", "Error: "+reason+" Aborting.")
			fmt.Println()
			return 1, false
		}
		if len(ids) == 0 {
			fmt.Println()
			say("Yellow", "No files remain after exclusions. Aborting.")
			fmt.Println()
			return 1, false
		}
		for _, id := range ids {
			valid = append(valid, files[id-1])
		}
	}

	// with -p the picked files are staged hunk by hunk instead of whole
	if patchMode {
		return addHunks(root, valid)
	}

	// 5. staging
	fmt.Println()
	fmt.Printf("Preparing to stage %d file(s)\n", len(valid))
	start := time.Now()

	for i, item := range valid {
		// drop control characters from the path before handing it to git
		clean := strings.Map(func(r rune) rune {
			if r < 0x20 {
				return -1
			}
			return r
		}, item.path)
		onDisk := filepath.Join(root, filepath.FromSlash(clean))

		// Deleted files need git rm; existing files can be staged with git add.
		if item.state == "Deleted" {
			say("DarkGray", fmt.Sprintf("Staging file %d of %d: git rm --quiet --ignore-unmatch -- \"%s\"", i+1, len(valid), clean))
			// PowerShell also adds each command to up-arrow history. A standalone program can't touch
			// the shell's history, so the exact command is printed above instead, ready to copy.
			if !runGit(root, "rm", "--quiet", "--ignore-unmatch", "--", clean) {
				fmt.Println()
				say("Red", fmt.Sprintf("Error: Git rm failed while staging '%s'. Aborting.", clean))
				fmt.Println()
				return 1, false
			}
		} else if _, err := os.Lstat(onDisk); err == nil {
			say("DarkGray", fmt.Sprintf("Staging file %d of %d: git add -- \"%s\"", i+1, len(valid), clean))
			if !runGit(root, "add", "--", clean) {
				fmt.Println()
				say("Red", fmt.Sprintf("Error: Git add failed while staging '%s'. Check for locked files. Aborting.", clean))
				fmt.Println()
				return 1, false
			}
		} else {
			fmt.Printf("Skipping missing/unreachable file: %s\n", clean)
		}
	}
	fmt.Printf("Successfully processed %d file(s) in %s second(s).\n", len(valid), formatSeconds(time.Since(start)))

	// 6. check results: staging is done for a file when nothing is left unstaged
	fmt.Println()
	say("DarkGray", "Checking staging result: git status")
	notDone := 0
	after, afterOK := readStatus(root)
	if afterOK {
		for _, item := range valid {
			for _, e := range after {
				if e.path == item.path {
					if e.code[1] != ' ' {
						notDone++
					}
					break
				}
			}
		}
	} else {
		notDone = len(valid)
	}

	if afterOK && notDone == 0 {
		say("Green", fmt.Sprintf("Staging complete: all %d selected file(s) staged successfully.", len(valid)))
	} else {
		say("Yellow", fmt.Sprintf("Staging complete. Warning: %d of %d selected file(s) were not fully staged.", notDone, len(valid)))
	}
	fmt.Println()
	return 0, true
}

// addHunks is the -p half of `ezgit add`: the picked files' changes are shown hunk by hunk, and only
// the hunks chosen are staged. Returns the same as addChanges.
func addHunks(root string, picked []changedFile) (code int, carryOn bool) {
	var paths, untracked []string
	for _, f := range picked {
		paths = append(paths, f.path)
		if f.code == "??" {
			untracked = append(untracked, f.path)
		}
	}

	// Git has nothing to compare a brand-new file against, so it can't show its hunks yet. Marking
	// it "going to be added" (git add -N) fixes that without staging its contents; any new file that
	// doesn't end up staged is taken back out again at the end, so it's untracked as before.
	staged := map[string]bool{}
	var prepared []string
	if len(untracked) > 0 {
		args := intentToAddArgs(untracked)
		fmt.Println()
		say("DarkGray", "Preparing new files so their hunks can be shown: "+displayCommand(args))
		if out, ok := git(root, args...); !ok {
			errBlock("Error: Git couldn't prepare the new files. Aborting.")
			say("DarkGray", strings.TrimSpace(out))
			return 1, false
		}
		defer func() {
			var undo []string
			for _, p := range prepared {
				if !staged[p] {
					undo = append(undo, p)
				}
			}
			if len(undo) == 0 {
				return
			}
			args := append([]string{"rm", "--cached", "--quiet", "--"}, undo...)
			say("DarkGray", "Putting back the new files you didn't stage: "+displayCommand(args))
			if out, ok := git(root, args...); !ok {
				say("Yellow", "Warning: couldn't put them back. They show as added in git status; ezgit unstage takes them out.")
				say("DarkGray", strings.TrimSpace(out))
			}
		}()
	}

	say("DarkGray", "Reading the changes hunk by hunk: "+displayCommand(hunkDiffArgs(paths, false)))
	files, ok := fileHunks(root, paths, false)
	if !ok {
		errBlock("Error: could not read the changes of the chosen files. Aborting.")
		return 1, false
	}
	// remember which of the files were only just prepared above (an untracked folder covers every
	// new file in it), so they can be put back if they aren't staged
	for _, f := range files {
		for _, u := range untracked {
			if f.isNew && (f.path == u || (strings.HasSuffix(u, "/") && strings.HasPrefix(f.path, u))) {
				prepared = append(prepared, f.path)
				break
			}
		}
	}
	if len(files) == 0 {
		fmt.Println()
		fmt.Println("The chosen files have no changes left to stage.")
		fmt.Println()
		return 0, true
	}

	choices, code, quit := pickHunks(files, "stage")
	if code != 0 || quit {
		return code, false
	}
	if len(choices) == 0 {
		fmt.Println()
		fmt.Println("No hunks selected for staging. Any changes already staged will remain staged.")
		fmt.Println()
		return 0, true
	}

	fmt.Println()
	start := time.Now()
	done, ok := applyHunkChoices(root, choices, false, func(f filePatch) []string {
		// git add stages a whole file as it is now, including a deletion
		return []string{"add", "--", f.path}
	})
	for _, c := range choices[:done] {
		staged[c.file.path] = true
	}
	if !ok {
		return 1, false
	}

	hunks, wholeFiles := countHunkChoices(choices)
	say("Green", fmt.Sprintf("Staging complete: %d hunk(s) and %d whole file(s) staged in %s second(s).",
		hunks, wholeFiles, formatSeconds(time.Since(start))))
	// `git diff --quiet` exits with 1 when there are still differences
	if _, left := gitCode(root, append([]string{"diff", "--quiet", "--"}, paths...)...); left == 1 {
		say("DarkGray", "The hunks you didn't pick are still unstaged, and your files are unchanged. To pick more, run: ezgit add -p")
	}
	fmt.Println()
	return 0, true
}
