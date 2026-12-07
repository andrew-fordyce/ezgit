package commands

import (
	"ezgit/internal/git"
	"ezgit/internal/ui"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// workChange is kept as a named alias so stash code stays descriptive while
// sharing the common file-change representation with other workflows.
type workChange = git.FileChange

type stashRow struct {
	ref, fullRef, message string
	created               time.Time
	files                 int
}

func listStashes(root string) ([]stashRow, bool) {
	// keep the ref and message together; stash indexes change after every push or drop
	// no --date option: it would also turn %gD into a date selector (stash@{2024-05-01 14:30:00}),
	// which pop, drop and branch read as "the stash as it was at that time", not this entry
	//
	// the displayed command below uses %x00 (a NUL byte), same as the one actually run: a message
	// containing a literal "|" would otherwise be split in the wrong place
	ui.Say("DarkGray", `Listing stash entries: git stash list --pretty=format:"%gd%x00%gD%x00%ct%x00%gs"`)
	out, ok := git.Git(root, "stash", "list", "--pretty=format:%gd%x00%gD%x00%ct%x00%gs")
	if !ok {
		return nil, false
	}
	var rows []stashRow
	for _, l := range git.NonEmptyLines(out) {
		p := strings.SplitN(l, "\x00", 4)
		if len(p) < 4 {
			continue
		}
		var t time.Time // zero time (shown blank) if unreadable
		if secs, err := strconv.ParseInt(p[2], 10, 64); err == nil {
			t = time.Unix(secs, 0)
		}
		count := -1
		// a failed stash show shouldn't hide the stash; -1 means the file count is unknown
		if files, good := git.Git(root, "stash", "show", "--name-only", "--include-untracked", p[1]); good {
			count = len(git.NonEmptyLines(files))
		}
		rows = append(rows, stashRow{p[0], p[1], p[3], t, count})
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

// stashPushArgs builds the common portion of `git stash push` commands.
func stashPushArgs(include, keep bool, message string, paths []string) []string {
	return buildStashPushArgs(include, keep, message, paths, false, false)
}

// buildStashPushArgs does the real work. The interactive flow always passes a message
// (includeEmptyMessage) and puts -m first (messageFirst); --push mode does neither.
func buildStashPushArgs(include, keep bool, message string, paths []string, includeEmptyMessage, messageFirst bool) []string {
	var args []string
	// --literal-pathspecs only matters once paths are listed; it stops a name such as a[1].txt
	// from being read as a pattern that also matches a1.txt
	if len(paths) > 0 {
		args = append(args, "--literal-pathspecs")
	}
	args = append(args, "stash", "push")
	hasMessage := includeEmptyMessage || strings.TrimSpace(message) != ""
	if messageFirst && hasMessage {
		args = append(args, "-m", message)
	}
	if include {
		args = append(args, "-u")
	}
	if keep {
		args = append(args, "--keep-index")
	}
	if !messageFirst && hasMessage {
		args = append(args, "-m", message)
	}
	if len(paths) > 0 {
		args = append(args, "--")
		args = append(args, paths...)
	}
	return args
}

// stashCreate is the interactive variant: it always supplies a message.
func stashCreate(root string, include, keep bool, message string, paths []string) bool {
	args := buildStashPushArgs(include, keep, message, paths, true, true)
	ui.Say("DarkGray", "Creating stash: "+ui.DisplayCommand(args))
	out, ok := git.Git(root, args...)
	fmt.Print(out)
	if !ok {
		return false
	}
	if strings.Contains(out, "No local changes to save") {
		// Git's own message above already explained nothing was stashed
		return true
	}
	ui.Say("Green", "Stash created successfully.")
	return true
}

func stashShowChanges(title string, changes []workChange) {
	ui.Table(title, []string{"Modified", "Status", "File Name", "Path"}, stashChangeRows(changes), true)
}

func pushStash(root string, include bool, keep bool, message string, paths []string) bool {
	args := stashPushArgs(include, keep, message, paths)
	ui.Say("DarkGray", "Stashing changes: "+ui.DisplayCommand(args))
	out, ok := git.Git(root, args...)
	fmt.Print(out)
	if !ok {
		return false
	}
	if strings.Contains(out, "No local changes to save") {
		// Git's own message above already explained nothing was stashed
		return true
	}
	ui.Say("Green", "Stash created successfully")
	return true
}

func workingChanges(root string) ([]workChange, bool) {
	// -z matters because git paths can contain spaces or unusual characters
	ui.Say("DarkGray", "Checking working tree: git status --untracked-files=all")
	raw, ok := git.Git(root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if !ok {
		return nil, false
	}
	var out []workChange
	for _, record := range git.ParseGitStatusZ(raw) {
		code, path, orig := record.Code, record.Path, record.Orig
		t := time.Time{}
		if code[1] != 'D' { // a file deleted in the working tree has nothing to stat
			if s, e := os.Stat(filepath.Join(root, filepath.FromSlash(path))); e == nil {
				t = s.ModTime()
			}
		}
		out = append(out, workChange{
			GitPath:   git.GitPath{Path: path, Orig: orig},
			Code:      code,
			State:     code,
			Untracked: code == "??",
			Modified:  t,
		})
	}
	return out, true
}

func stashChangeRows(changes []workChange) [][]ui.Cell {
	rows := make([][]ui.Cell, len(changes))
	latest := time.Time{}
	for _, change := range changes {
		if change.Modified.After(latest) {
			latest = change.Modified
		}
	}
	for i, change := range changes {
		modified := ""
		if !change.Modified.IsZero() {
			modified = change.Modified.Format("2006-01-02 15:04")
		}
		label, colour := ui.Describe(change.State)
		modifiedColour := "DarkGray"
		if modified != "" && modified == latest.Format("2006-01-02 15:04") {
			modifiedColour = "Cyan"
		}
		dir := filepath.Dir(filepath.FromSlash(change.Path))
		rows[i] = []ui.Cell{{modified, modifiedColour}, {label, colour}, {filepath.Base(filepath.FromSlash(change.Path)), ""}, {dir, ""}}
	}
	return rows
}

func createInteractiveStash(root string) int {
	// re-read the working tree: it may have changed since the first table was drawn
	changes, ok := workingChanges(root)
	if !ok {
		ui.ErrBlock("Error: could not retrieve Git status. Aborting.")
		return 1
	}
	if len(changes) == 0 {
		ui.Say("Yellow", "No local changes to stash.")
		return 0
	}
	stashShowChanges("Changed files:", changes)

	mode, got := ui.Prompt("Input 'a' to stash all tracked changes, 'u' to stash tracked + untracked, 'k' to stash tracked and keep staged index, or 's' to stash selected files by ID/range, or 'q' to quit and press enter")
	mode = strings.ToLower(strings.TrimSpace(mode))
	if !got || mode == "q" {
		fmt.Println("Quit.")
		return 0
	}

	var paths []string
	include, keep := false, false
	switch mode {
	case "a":
		// defaults: tracked files only
	case "u":
		include = true
	case "k":
		keep = true
	case "s":
		ui.Say("DarkGray", "Syntax: separate by spaces for the listed IDs, hyphenate for the IDs in a range, prefix IDs with ^ to exclude them e.g. 1-3 5 ^2")
		sel, _ := ui.Prompt("Input ID(s) of files to stash, and press enter")
		ids, reason := ui.ResolveSelection(strings.TrimSpace(sel), len(changes))
		if reason != "" {
			ui.ErrBlock("Error: " + reason + " Aborting.")
			return 1
		}
		if len(ids) == 0 {
			fmt.Println("No files remain after exclusions. Aborting.")
			return 0
		}
		for _, id := range ids {
			paths = append(paths, changes[id-1].Path)
			if changes[id-1].Untracked {
				include = true // an untracked file is only stashed with -u
			}
		}
	default:
		ui.ErrBlock(fmt.Sprintf("Error: Invalid mode '%s'. Aborting.", mode))
		return 1
	}

	msg, _ := ui.Prompt("Optional stash message (leave blank for auto message)")
	if strings.TrimSpace(msg) == "" {
		msg = "wip: " + time.Now().Format("2006-01-02 15:04")
	}
	if !stashCreate(root, include, keep, msg, paths) {
		ui.ErrBlock("Error: Failed to create stash. Aborting.")
		return 1
	}
	return 0
}

func RunStash(args []string) int {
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
			ui.ErrBlock("Error: Failed to create stash. Aborting.")
			return 1
		}
		return 0
	}

	changes, ok := workingChanges(root)
	if !ok {
		ui.ErrBlock("Error: could not retrieve Git status. Aborting.")
		return 1
	}
	rows, ok := listStashes(root)
	if !ok {
		ui.ErrBlock("Error: could not list Git stashes. Aborting.")
		return 1
	}
	if len(changes) == 0 && len(rows) == 0 {
		fmt.Println("Working tree is clean and there are no stashes, ezgit stash has nothing to do. Exiting.")
		return 0
	}

	if len(changes) > 0 {
		ui.Table(fmt.Sprintf("You have %d uncommitted change(s) in your working tree:", len(changes)),
			[]string{"Modified", "Status", "File Name", "Path"}, stashChangeRows(changes), true)
	} else {
		fmt.Println("Working tree is clean, no changes to stash.")
	}
	if len(rows) == 0 {
		fmt.Println("No stashes exist yet.")
		if len(changes) == 0 {
			return 0
		}
		a, _ := ui.Prompt("Input 'c' to create a stash for your changes, or 'q' to quit")
		a = strings.ToLower(strings.TrimSpace(a))
		switch a {
		case "c":
			return createInteractiveStash(root)
		case "q", "":
			fmt.Println("Quit.")
			return 0
		}
		ui.ErrBlock(fmt.Sprintf("Error: Invalid input '%s'. Aborting.", a))
		return 1
	}

	tr := make([][]ui.Cell, len(rows))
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
		tr[i] = []ui.Cell{{d, dateColor}, {r.ref, ""}, {fc, ""}, {stashTruncate(r.message, 70), ""}}
	}
	ui.Table("Current stash entries:", []string{"Created", "Stash", "Files", "Message"}, tr, true)

	idPrompt := "Input stash ID to manage, [blank] = default: 1, or 'q' to quit, and press enter"
	if len(changes) > 0 {
		ui.Say("DarkGray", "Switches: you can input 's' to stash your current changes")
		idPrompt = "Input stash ID to manage, [blank] = default: 1, a switch, or 'q' to quit, and press enter"
	}
	id, _ := ui.Prompt(idPrompt)
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "s" && len(changes) > 0 {
		return createInteractiveStash(root)
	}
	if id == "" {
		id = "1"
	}
	if id == "q" {
		fmt.Println("Quit.")
		return 0
	}
	n, err := strconv.Atoi(id)
	if err != nil || n < 1 || n > len(rows) {
		ui.ErrBlock(fmt.Sprintf("Error: Invalid stash ID '%s'. Aborting.", id))
		return 1
	}
	r := rows[n-1]
	fmt.Println("Selected stash: " + r.ref)
	action, got := ui.Prompt("Input 'f' to show files, 'v' to view patch, 'a' to apply, 'p' to pop (apply and delete), 'd' to drop (delete), 'b' to create a branch, or 'q' to quit, and press enter")
	action = strings.ToLower(strings.TrimSpace(action))
	if !got || action == "q" {
		fmt.Println("Quit.")
		return 0
	}

	switch action {
	case "f":
		cmd := []string{"stash", "show", "--name-only", "--include-untracked", r.fullRef}
		ui.Say("DarkGray", "Showing files: "+ui.DisplayCommand(cmd))
		if !git.RunGit(root, cmd...) {
			ui.ErrBlock(fmt.Sprintf("Error: Failed to show files for stash '%s'. Aborting.", r.fullRef))
			return 1
		}
	case "v":
		cmd := []string{"stash", "show", "-p", r.fullRef}
		ui.Say("DarkGray", "Showing patch: "+ui.DisplayCommand(cmd))
		if !git.RunGit(root, cmd...) {
			ui.ErrBlock(fmt.Sprintf("Error: Failed to show patch for stash '%s'. Aborting.", r.fullRef))
			return 1
		}
	case "a":
		cmd := []string{"stash", "apply", r.fullRef}
		ui.Say("DarkGray", "Applying stash: "+ui.DisplayCommand(cmd))
		if !git.RunGit(root, cmd...) {
			ui.ErrBlock(fmt.Sprintf("Error: Failed to apply stash '%s'. Aborting.", r.fullRef))
			return 1
		}
		ui.Say("Green", "Stash applied. The stash itself is still saved, your working tree now also includes these changes.")
	case "p":
		c, got := ui.Prompt(fmt.Sprintf("Pop will apply and remove the stash %s. Input 'y' to continue or 'n' to cancel and press enter", r.fullRef))
		if !got || !strings.EqualFold(strings.TrimSpace(c), "y") {
			fmt.Println("Cancelled.")
			return 0
		}
		cmd := []string{"stash", "pop", r.fullRef}
		ui.Say("DarkGray", "Popping stash: "+ui.DisplayCommand(cmd))
		if !git.RunGit(root, cmd...) {
			ui.ErrBlock(fmt.Sprintf("Error: Failed to pop stash '%s'. Changes may have been applied with conflicts while the stash remains saved. Aborting.", r.fullRef))
			return 1
		}
		ui.Say("Green", "Stash popped and removed from the list. Your working tree now includes these changes.")
	case "d":
		c, got := ui.Prompt(fmt.Sprintf("Drop permanently deletes %s. This cannot be undone. Input 'y' to continue or 'n' to cancel and press enter", r.fullRef))
		if !got || !strings.EqualFold(strings.TrimSpace(c), "y") {
			fmt.Println("Cancelled.")
			return 0
		}
		cmd := []string{"stash", "drop", r.fullRef}
		ui.Say("DarkGray", "Dropping stash: "+ui.DisplayCommand(cmd))
		if !git.RunGit(root, cmd...) {
			ui.ErrBlock(fmt.Sprintf("Error: Failed to drop stash '%s'. Aborting.", r.fullRef))
			return 1
		}
		ui.Say("Green", "Stash dropped.")
	case "b":
		name, _ := ui.Prompt("Input new branch name and press enter. Leave blank and press enter to cancel")
		name = normalizedBranchName(name) // from branch.go: spaces become hyphens
		if name == "" {
			ui.ErrBlock("Error: Branch name is required. Aborting.")
			return 1
		}
		if _, code := git.GitCode(root, "check-ref-format", "--branch", name); code != 0 {
			ui.ErrBlock(fmt.Sprintf("Error: Invalid branch name '%s'. Aborting.", name))
			return 1
		}
		cmd := []string{"stash", "branch", name, r.fullRef}
		ui.Say("DarkGray", "Creating branch from stash: "+ui.DisplayCommand(cmd))
		if !git.RunGit(root, cmd...) {
			ui.ErrBlock(fmt.Sprintf("Error: Failed to create branch from stash '%s'. Aborting.", r.fullRef))
			return 1
		}
		ui.Say("Green", fmt.Sprintf("Branch '%s' created from stash and checked out.", name))
	default:
		ui.ErrBlock(fmt.Sprintf("Error: Invalid action '%s'. Aborting.", action))
		return 1
	}
	return 0
}
