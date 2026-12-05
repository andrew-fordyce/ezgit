package commands

import (
	gitpkg "ezgit/internal/git"
	"ezgit/internal/ui"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type stagedRow struct {
	fileChange
	fullState string // the original two column porcelain code
}

var unstageConflictCodes = map[string]bool{
	"UU": true, "AA": true, "DD": true, "UA": true, "AU": true, "UD": true, "DU": true,
}

func parseStagedRows(raw, root, numstat string) []stagedRow {
	// Match numstat paths to porcelain entries so the table can show line counts
	// can probably use z in the future, just porting rn
	stats := parseGitNumstat(numstat)
	var rows []stagedRow
	for _, record := range parseGitNameStatusZ(raw) {
		code, path, orig := record.code, record.path, record.orig
		// don't try to resolve conflicts with restore --staged
		if code[0] == ' ' || code == "??" || unstageConflictCodes[code] {
			continue
		}
		t := time.Time{}
		// a file deleted in the working tree has nothing to stat so skip it
		if code[1] != 'D' {
			if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err == nil {
				st.ModTime()
			}
		}
		rows = append(rows, stagedRow{
			fileChange: fileChange{
				gitPath:  gitPath{path: path, orig: orig},
				code:     string(code[0]) + " ",
				modified: t,
				stats:    stats[path],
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
	fs, o := flagsFor("unstage")
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	root := preflight()
	showTip(*o, "Unstaging takes a file back out of the index, your edits stay on disc as unstaged changes.")

	ui.Say("DarkGray", "Checking working tree status: git status")
	raw, ok := gitpkg.Output(root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if !ok {
		ui.ErrBlock("Error: could not retrieve git status. Aborting")
		return 1
	}

	ui.Say("DarkGray", "Retrieving line-change volume: git diff --cached --numstat")
	num, _ := gitpkg.Output(root, "-c", "core.quotepath=off", "diff", "--cached", "--numstat")
	rows := parseStagedRows(raw, root, num)
	if len(rows) == 0 {
		fmt.Println("Nothing is staged, nothing to unstage. Aborting.")
		return 0
	}

	// the most recent modified time, to highlight (compared to the minute, as displayed)
	const minuteLayout = "2006-01-02 15:04"
	latest := time.Time{}
	for _, r := range rows {
		if r.modified.After(latest) {
			latest = r.modified
		}
	}

	tableRows := make([][]ui.Cell, len(rows))
	for i, r := range rows {
		label, color := describe(r.code)
		mt := r.modified.Format(minuteLayout)
		dateColor := "DarkGray"
		if mt == latest.Format(minuteLayout) {
			dateColor = "Cyan"
		}
		adds, dels := strconv.Itoa(r.stats.insertions), strconv.Itoa(r.stats.deletions)
		if r.stats.binary {
			adds, dels = "-", "-"
		}
		tableRows[i] = []ui.Cell{
			{label, color},
			{mt, dateColor},
			{filepath.Base(filepath.FromSlash(r.path)), ""},
			{adds, "DarkGray"},
			{dels, "DarkGray"},
			{filepath.Dir(filepath.FromSlash(r.path)), ""},
		}
	}
	ui.Table("Staged changes that can be unstaged:", []string{"Status", "Modified", "File Name", "+", "-", "Path"}, tableRows, true)

	for _, r := range rows {
		if len(r.fullState) == 2 && r.fullState[1] != ' ' {
			ui.Say("DarkGray", "Note: some of these files also have unstaged edits; unstaging folds the staged edits back in with them.")
			break
		}
	}

	ui.Say("DarkGray", "Syntax: separate by spaces for the listed IDs, hyphenate for the IDs in a range, prefix IDs with ^ to exclude them e.g. 1-3 5 ^2")
	pick, gotInput := ui.Prompt("Input ID(s) of file(s) to unstage, [blank] = default, 'a' for all, 'n' for none, or 'q' to quit, and press enter")
	pick = strings.TrimSpace(strings.ToLower(pick))
	if !gotInput { // don't treat input closed as blank
		pick = "q"
	}
	if pick == "" {
		var defaults []string
		for i, r := range rows {
			if r.modified.Format(minuteLayout) == latest.Format(minuteLayout) {
				defaults = append(defaults, strconv.Itoa(i+1))
			}
		}
		if len(defaults) == 0 {
			defaults = []string{"1"}
		}
		pick = strings.Join(defaults, " ")
	}
	if pick == "q" {
		fmt.Println("Quit.")
		return 0
	}
	if pick == "n" {
		fmt.Println("No files selected for unstaging, everything staged will remain staged. Aborting.")
		return 0
	}

	var ids []int
	if pick == "a" {
		for i := range rows {
			ids = append(ids, i+1)
		}
	} else {
		var reason string
		ids, reason = resolveSelection(pick, len(rows))
		if reason != "" {
			ui.ErrBlock("Error: " + reason + " Aborting.")
			return 1
		}
		if len(ids) == 0 {
			fmt.Println("No files remain after exclusions. Aborting.")
			return 0
		}
	}

	// does HEAD exist? git returns ok=false in a repo with no commits yet
	_, head := gitpkg.Output(root, "rev-parse", "-q", "--verify", "HEAD")

	fmt.Printf("Preparing to unstage %d file(s)\n", len(ids))
	for position, id := range ids {
		r := rows[id-1]
		paths := []string{r.path}
		if r.orig != "" {
			// git status reports the old path separately for renames and copies
			paths = append(paths, r.orig)
		}
		cmd := unstageFileArgs(head, paths)
		description := fmt.Sprintf("Unstaging file %d of %d", position+1, len(ids))
		if !head {
			description += " (no commits yet, so no HEAD to restore from)"
		}
		ui.Say("DarkGray", description+": "+ui.DisplayCommand(cmd))
		if !gitpkg.Run(root, cmd...) {
			ui.ErrBlock("Error: Git failed while unstaging '" + r.path + "'. Aborting.")
			return 1
		}
	}
	ui.Say("DarkGray", "Checking unstaging result: git status")
	after, ok := readStatus(root)
	remaining := 0
	if !ok { // if we can't actually verify, then don't assume
		remaining = len(ids)
	} else {
		// read status because each file may have had a different result
		for _, id := range ids {
			for _, e := range after {
				if e.path == rows[id-1].path && e.code[0] != ' ' && e.code != "??" {
					remaining++
				}
			}
		}
	}
	if remaining == 0 {
		ui.Say("Green", fmt.Sprintf("Unstaging complete: all %d selected file(s) unstaged. Your edits are still on disk.", len(ids)))
	} else {
		ui.Say("Yellow", fmt.Sprintf("Unstaging complete. Warning: %d of %d selected file(s) still have staged changes.", remaining, len(ids)))
	}
	return 0
}

// unstageFileArgs is the git command that takes whole files back out of the staging area. Without
// a HEAD there is nothing to restore them from, so they are removed from the index instead,
// either way the files on disk are left alone.
func unstageFileArgs(head bool, paths []string) []string {
	if head {
		return append([]string{"restore", "--staged", "--"}, paths...)
	}
	return append([]string{"rm", "--cached", "--quiet", "--"}, paths...)
}
