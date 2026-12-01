package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// workChange is kept as a named alias so stash code stays descriptive while
// sharing the common file-change representation with other workflows.
type workChange = fileChange

type stashRow struct {
	ref, message string
	created      time.Time
	files        int // -1 = unknown, shown as "?"
}

func listStashes(root string) ([]stashRow, bool) {
	// keep the ref and message together; stash indexes change after every push or drop
	say("DarkGray", `Listing stash entries: git stash list --date=format:"%Y-%m-%d %H:%M:%S" --pretty=format:"%gd|%cd|%gs"`)
	out, ok := git(root, "stash", "list", "--date=format:%Y-%m-%d %H:%M:%S", "--pretty=format:%gd%x00%cd%x00%gs")
	if !ok {
		return nil, false
	}
	var rows []stashRow
	for _, l := range nonEmptyLines(out) {
		p := strings.SplitN(l, "\x00", 3)
		if len(p) < 3 {
			continue
		}
		t, _ := time.Parse(logDateLayout, p[1]) // zero time (shown blank) if unreadable
		count := -1
		// a failed stash show shouldn't hide the stash; -1 means the file count is unknown
		if files, good := git(root, "stash", "show", "--name-only", "--include-untracked", p[0]); good {
			count = len(nonEmptyLines(files))
		}
		rows = append(rows, stashRow{p[0], p[2], t, count})
	}
	return rows, true
}

func stashTruncate(value string, width int) string {
	// work in runes so truncating never splits a multi-byte character
	runes := []rune(value)
	if len(runes) <= width {
		return value
	}
	if width < 4 {
		return string(runes[:width])
	}
	return string(runes[:width-3]) + "..."
}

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
	rows, ok := listStashes(root)
	if !ok {
		errBlock("Error: could not list Git stashes. Aborting.")
		return 1
	}
	if len(changes) == 0 && len(rows) == 0 {
		fmt.Println("Working tree is clean and there are no stashes, ezgit stash has nothing to do. Exiting.")
		return 0
	}

	if len(changes) > 0 {
		table(fmt.Sprintf("You have %d uncommitted change(s) in your working tree:", len(changes)),
			[]string{"Modified", "Status", "File Name", "Path"}, stashChangeRows(changes), true)
	} else {
		fmt.Println("Working tree is clean, no changes to stash.")
	}
	if len(rows) == 0 {
		fmt.Println("No stashes exist yet.")
		return 0 // Step 5 adds "create a stash" here
	}

	tr := make([][]cell, len(rows))
	for i, r := range rows {
		d := ""
		if !r.created.IsZero() {
			d = r.created.Format("2006-01-02 15:04")
		}
		fc := "?"
		if r.files >= 0 {
			fc = strconv.Itoa(r.files)
		}
		dateColor := "Gray"
		if i == 0 {
			dateColor = "Cyan" // stash@{0} is the newest
		}
		tr[i] = []cell{{d, dateColor}, {r.ref, ""}, {fc, ""}, {stashTruncate(r.message, 70), ""}}
	}
	table("Current stash entries:", []string{"Created", "Stash", "Files", "Message"}, tr, true)

	id, _ := prompt("Input stash ID to manage, [blank] = default: 1, or 'q' to quit, and press enter")
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		id = "1"
	}
	if id == "q" {
		fmt.Println("Quit.")
		return 0
	}
	n, err := strconv.Atoi(id)
	if err != nil || n < 1 || n > len(rows) {
		errBlock(fmt.Sprintf("Error: Invalid stash ID '%s'. Aborting.", id))
		return 1
	}
	r := rows[n-1]
	fmt.Println("Selected stash: " + r.ref)
	return 0 // placeholder
}
