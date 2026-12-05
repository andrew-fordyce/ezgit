// remote.go - `ezgit remote`: see which remotes (copies of this repository on a server, such as
// GitHub) are set up, and add a new one.
//
//	ezgit remote    					  list the remotes, then add, remove, rename, re-point, prune, show or fix one from a prompt
//	ezgit remote add                      add a remote, asking for its name and URL
//	ezgit remote add origin https://...   add the remote 'origin' with that URL
//	ezgit remote prune [name]             delete your copies of branches that were deleted on the server
//	ezgit remote show [name]              what the server has: its branches, which are new or stale
//	ezgit remote set-head [name] [branch] fix which branch the remote counts as its default
//
// A remote is just a saved name for a URL, so you can type `origin` instead of the whole address.
package commands

import (
	gitpkg "ezgit/internal/git"
	"ezgit/internal/ui"
	"fmt"
	"strconv"
	"strings"
)

// showRemotes prints a table of the configured remotes. The push URL column only appears when some
// remote pushes somewhere different from where it fetches, which is unusual.
func showRemotes(remotes []remoteInfo, ids bool) {
	splitPush := false
	for _, r := range remotes {
		if r.pushURL != "" && r.pushURL != r.fetchURL {
			splitPush = true
		}
	}
	headers := []string{"Name", "URL"}
	if splitPush {
		headers = []string{"Name", "Fetch URL", "Push URL"}
	}
	rows := make([][]ui.Cell, len(remotes))
	for i, r := range remotes {
		rows[i] = []ui.Cell{{r.name, "Cyan"}, {r.fetchURL, ""}}
		if splitPush {
			rows[i] = append(rows[i], ui.Cell{r.pushURL, ""})
		}
	}
	ui.Table("Remotes:", headers, rows, ids)
}

// remoteMenu is what plain `ezgit remote` does: show the remotes, then take one letter (optionally
// followed by a remote ID, e.g. "d 2") to add, remove, rename, re-point, prune, show or fix the
// default branch of one.
func remoteMenu(root string, remotes []remoteInfo) int {
	if len(remotes) == 0 {
		fmt.Println("This repository has no remotes yet, so it only exists on your computer.")
	} else {
		showRemotes(remotes, true)
	}

	fmt.Println()
	if len(remotes) == 0 {
		ui.Say("DarkGray", "Switches: you can input 'a' to add a remote (e.g. an empty GitHub repository)")
	} else {
		ui.Say("DarkGray", "Switches: 'a' add a remote, 'd' remove, 'r' rename, 'u' change its URL, 'p' prune deleted branches, 's' show what the server has, 'h' fix its default branch")
		ui.Say("DarkGray", "Add a remote ID to skip the question, e.g. 'd 2'. To change only the push URL, run: ezgit remote set-url --push")
	}
	line, got := ui.Prompt("Input a switch, or 'q' to quit, and press enter")
	fmt.Println()
	fields := strings.Fields(strings.ToLower(line))
	if !got || len(fields) == 0 || fields[0] == "q" {
		fmt.Println("Quit.")
		return 0
	}
	if len(fields) > 2 {
		ui.ErrBlock("Error: too many values. Use a letter, then optionally a remote ID, e.g. 'd 2'. Aborting.")
		return 1
	}
	letter := fields[0]

	if letter == "a" {
		if len(fields) > 1 {
			ui.ErrBlock("Error: 'a' adds a new remote, so it doesn't take a remote ID. Aborting.")
			return 1
		}
		return addRemote(root, "", "", remotes)
	}

	if !strings.Contains("drupsh", letter) || len(letter) != 1 {
		ui.ErrBlock(fmt.Sprintf("Error: Invalid input '%s'. Aborting.", letter))
		return 1
	}
	if len(remotes) == 0 {
		ui.ErrBlock("Error: there are no remotes yet, so the only switch is 'a'. Aborting.")
		return 1
	}

	// which remote? an ID typed after the letter, otherwise ask (the table is already on screen)
	answer := ""
	if len(fields) > 1 {
		answer = fields[1]
	} else if len(remotes) == 1 {
		answer = "1" // nothing to choose between
	} else {
		a, got := ui.Prompt("Input the ID of the remote, or 'q' to quit, and press enter")
		fmt.Println()
		answer = strings.TrimSpace(a)
		if !got || answer == "" || strings.EqualFold(answer, "q") {
			fmt.Println("Quit.")
			return 0
		}
	}
	id, err := strconv.Atoi(answer)
	if err != nil || id < 1 || id > len(remotes) {
		ui.ErrBlock(fmt.Sprintf("Error: Invalid remote ID '%s' (1-%d). Aborting.", answer, len(remotes)))
		return 1
	}
	name := remotes[id-1].name

	switch letter {
	case "d":
		return removeRemote(root, name, remotes)
	case "r":
		return renameRemote(root, name, "", remotes)
	case "u":
		return setRemoteURL(root, name, "", false, remotes)
	case "p":
		return pruneRemote(root, name, remotes)
	case "s":
		return showRemote(root, name, remotes)
	default: // "h"
		return setRemoteHead(root, name, "", remotes)
	}
}

// remoteAddRequest is one `git remote add <name> <url>`.
type remoteAddRequest struct {
	name, url string
}

// args turns the request into git arguments. "--" stops a URL or name that starts with "-" being
// read as an option.
func (r remoteAddRequest) args() []string {
	return []string{"remote", "add", "--", r.name, r.url}
}

// checkRemoteName explains what's wrong with a remote name, or returns "" when it's fine. Git
// stores remotes under refs/remotes/<name>/, so the name must be usable in a ref.
func checkRemoteName(root, name string, existing []remoteInfo) string {
	for _, r := range existing {
		if r.name == name {
			return fmt.Sprintf("there is already a remote called '%s' (%s)", name, r.fetchURL)
		}
	}
	if strings.HasPrefix(name, "-") || strings.ContainsAny(name, " \t/") {
		return fmt.Sprintf("'%s' isn't a usable remote name: use letters, numbers, '-' or '_', e.g. origin or upstream", name)
	}
	if _, code := gitpkg.ExitCode(root, "check-ref-format", "refs/remotes/"+name+"/x"); code != 0 {
		return fmt.Sprintf("'%s' isn't a usable remote name: use letters, numbers, '-' or '_', e.g. origin or upstream", name)
	}
	return ""
}

// remoteActionArgs is how many arguments each action takes after its name.
var remoteActionArgs = map[string]int{"add": 2, "remove": 1, "rename": 2, "set-url": 2, "prune": 1, "show": 1, "set-head": 2}

// findRemote looks up a remote by name
func findRemote(remotes []remoteInfo, name string) (remoteInfo, bool) {
	for _, r := range remotes {
		if r.name == name {
			return r, true
		}
	}
	return remoteInfo{}, false
}

// chooseRemote returns the remote named, or lists them and asks when no name was given.
// ok is false when there is nothing to do (code 0) or something went wrong (code 1).
func chooseRemote(remotes []remoteInfo, name, doing string) (r remoteInfo, code int, ok bool) {
	if len(remotes) == 0 {
		fmt.Println("This repository has no remotes yet, so there is nothing to " + doing + ".")
		return remoteInfo{}, 0, false
	}
	if name != "" {
		if found, exists := findRemote(remotes, name); exists {
			return found, 0, true
		}
		names := make([]string, len(remotes))
		for i, x := range remotes {
			names[i] = x.name
		}
		ui.ErrBlock(fmt.Sprintf("Error: there is no remote called '%s'. Configured remotes: %s.", name, strings.Join(names, ", ")))
		return remoteInfo{}, 1, false
	}
	rows := make([][]ui.Cell, len(remotes))
	for i, x := range remotes {
		rows[i] = []ui.Cell{{x.name, "Cyan"}, {x.fetchURL, ""}}
	}
	ui.Table("Remotes:", []string{"Name", "URL"}, rows, true)
	answer, got := ui.Prompt(fmt.Sprintf("Input the ID of the remote to %s, or 'q' to quit, and press enter", doing))
	fmt.Println()
	answer = strings.TrimSpace(answer)
	if !got || answer == "" || strings.EqualFold(answer, "q") {
		fmt.Println("Quit.")
		return remoteInfo{}, 0, false
	}
	id, err := strconv.Atoi(answer)
	if err != nil || id < 1 || id > len(remotes) {
		ui.ErrBlock(fmt.Sprintf("Error: Invalid remote ID '%s'. Aborting.", answer))
		return remoteInfo{}, 1, false
	}
	return remotes[id-1], 0, true
}

// branchesTracking lists the local branches whose upstream is on the given remote.
func branchesTracking(root, remote string) []string {
	out, ok := gitpkg.Output(root, "for-each-ref", "--format=%(refname:short)%00%(upstream:remotename)", "refs/heads")
	if !ok {
		return nil
	}
	var names []string
	for _, line := range gitpkg.NonEmptyLines(out) {
		name, up, _ := strings.Cut(line, "\x00")
		if strings.TrimSpace(up) == remote {
			names = append(names, name)
		}
	}
	return names
}

// addRemote asks for anything missing, adds the remote, and offers to fetch from it.
func addRemote(root, name, url string, remotes []remoteInfo) int {
	if name == "" {
		// the first remote is almost always called origin, so make that the default
		suggestion := "origin"
		if len(remotes) > 0 {
			suggestion = "upstream"
		}
		answer, got := ui.Prompt(fmt.Sprintf("Input a name for the remote, [blank] = %s, or 'q' to quit, and press enter", suggestion))
		fmt.Println()
		answer = strings.TrimSpace(answer)
		if !got || strings.EqualFold(answer, "q") {
			fmt.Println("Quit.")
			return 0
		}
		name = answer
		if name == "" {
			name = suggestion
		}
	}
	if problem := checkRemoteName(root, name, remotes); problem != "" {
		ui.ErrBlock("Error: " + problem + ". Aborting.")
		return 1
	}
	if url == "" {
		fmt.Println("The URL is the address you'd clone from, e.g. https://github.com/you/project.git or git@github.com:you/project.git")
		answer, got := ui.Prompt(fmt.Sprintf("Input the URL for '%s', or 'q' (or blank) to quit, and press enter", name))
		fmt.Println()
		url = strings.TrimSpace(answer)
		if !got || url == "" || strings.EqualFold(url, "q") {
			fmt.Println("Quit.")
			return 0
		}
	}

	req := remoteAddRequest{name: name, url: url}
	ui.Say("DarkGray", "Adding the remote: "+ui.DisplayCommand(req.args()))
	if !gitpkg.Run(root, req.args()...) {
		ui.ErrBlock(fmt.Sprintf("Error: Git could not add the remote '%s'. Aborting.", name))
		return 1
	}
	ui.Say("Green", fmt.Sprintf("Added the remote '%s' -> %s", name, url))

	// fetching straight away checks the URL works and shows which branches the remote has
	if confirmYes(fmt.Sprintf("Fetch from '%s' now, to check it works and see its branches?", name)) {
		if !runFetch(root, "Fetching", fetchRequest{remote: name}) {
			ui.ErrBlock(fmt.Sprintf("Error: the fetch from '%s' failed. Check the URL and that you have access.", name))
			fmt.Println("To fix a wrong URL, run:")
			ui.Say("Magenta", fmt.Sprintf("git remote set-url %s <the right URL>", name))
			return 1
		}
		ui.Say("Green", fmt.Sprintf("Fetched from '%s'.", name))
	}
	fmt.Println("To upload your current branch there, run:")
	ui.Say("Magenta", "ezgit push "+name)
	return 0
}

// removeRemote forgets a remote after explaining what that does and doesn't touch.
func removeRemote(root, name string, remotes []remoteInfo) int {
	r, code, ok := chooseRemote(remotes, name, "remove")
	if !ok {
		return code
	}
	tracking := branchesTracking(root, r.name)

	fmt.Println()
	ui.Say("Yellow", fmt.Sprintf("This removes the remote '%s' (%s) from this repository.", r.name, r.fetchURL))
	fmt.Println("Only your computer changes: nothing on the server is deleted.")
	fmt.Printf("Your copies of its branches (such as %s/main) are deleted too; they come back if you add the remote again and fetch.\n", r.name)
	if len(tracking) > 0 {
		fmt.Printf("These local branches track it and will stop having an upstream: %s\n", strings.Join(tracking, ", "))
	}
	fmt.Println()
	if !confirmYes(fmt.Sprintf("Remove the remote '%s'?", r.name)) {
		fmt.Println("Quit. Nothing was changed.")
		return 0
	}

	args := []string{"remote", "remove", "--", r.name}
	ui.Say("DarkGray", "Removing the remote: "+ui.DisplayCommand(args))
	if !gitpkg.Run(root, args...) {
		ui.ErrBlock(fmt.Sprintf("Error: Git could not remove the remote '%s'. Aborting.", r.name))
		return 1
	}
	ui.Say("Green", fmt.Sprintf("Removed the remote '%s'.", r.name))
	fmt.Println("To add it back, run:")
	ui.Say("Magenta", fmt.Sprintf("ezgit remote add %s %s", r.name, r.fetchURL))
	return 0
}

// renameRemote changes a remote's name. Git moves its remote-tracking branches and updates the
// branches that track it, so nothing is lost.
func renameRemote(root, oldName, newName string, remotes []remoteInfo) int {
	r, code, ok := chooseRemote(remotes, oldName, "rename")
	if !ok {
		return code
	}
	if newName == "" {
		answer, got := ui.Prompt(fmt.Sprintf("Input the new name for '%s', or 'q' (or blank) to quit, and press enter", r.name))
		fmt.Println()
		newName = strings.TrimSpace(answer)
		if !got || newName == "" || strings.EqualFold(newName, "q") {
			fmt.Println("Quit.")
			return 0
		}
	}
	if problem := checkRemoteName(root, newName, remotes); problem != "" {
		ui.ErrBlock("Error: " + problem + ". Aborting.")
		return 1
	}

	args := []string{"remote", "rename", "--", r.name, newName}
	ui.Say("DarkGray", "Renaming the remote: "+ui.DisplayCommand(args))
	if !gitpkg.Run(root, args...) {
		ui.ErrBlock(fmt.Sprintf("Error: Git could not rename '%s'. Aborting.", r.name))
		return 1
	}
	ui.Say("Green", fmt.Sprintf("Renamed '%s' to '%s'. Its URL and branches are unchanged.", r.name, newName))
	fmt.Printf("Anything that typed '%s' (scripts, CI settings, your muscle memory) needs updating.\n", r.name)
	return 0
}

// setRemoteURL points a remote at a new address. With pushOnly it changes only where pushes go.
func setRemoteURL(root, name, url string, pushOnly bool, remotes []remoteInfo) int {
	r, code, ok := chooseRemote(remotes, name, "change the URL of")
	if !ok {
		return code
	}
	current, which := r.fetchURL, "URL"
	if pushOnly {
		which = "push URL"
		if r.pushURL != "" {
			current = r.pushURL
		}
	}
	fmt.Printf("The current %s of '%s' is %s\n", which, r.name, current)
	if url == "" {
		answer, got := ui.Prompt(fmt.Sprintf("Input the new %s, or 'q' (or blank) to quit, and press enter", which))
		fmt.Println()
		url = strings.TrimSpace(answer)
		if !got || url == "" || strings.EqualFold(url, "q") {
			fmt.Println("Quit.")
			return 0
		}
	}
	if url == current {
		fmt.Println("That is already its " + which + ", so there is nothing to do.")
		return 0
	}

	args := []string{"remote", "set-url"}
	if pushOnly {
		args = append(args, "--push")
	}
	args = append(args, "--", r.name, url)
	ui.Say("DarkGray", "Changing the "+which+": "+ui.DisplayCommand(args))
	if !gitpkg.Run(root, args...) {
		ui.ErrBlock(fmt.Sprintf("Error: Git could not change the %s of '%s'. Aborting.", which, r.name))
		return 1
	}
	ui.Say("Green", fmt.Sprintf("'%s' now uses %s", r.name, url))

	// a fetch proves a new fetch URL works; a push URL can only be tested by pushing
	if !pushOnly && confirmYes(fmt.Sprintf("Fetch from '%s' now, to check the new URL works?", r.name)) {
		if !runFetch(root, "Fetching", fetchRequest{remote: r.name}) {
			ui.ErrBlock(fmt.Sprintf("Error: the fetch failed. Check the URL and that you have access. To change it again, run: ezgit remote set-url %s <URL>", r.name))
			return 1
		}
		ui.Say("Green", fmt.Sprintf("Fetched from '%s'.", r.name))
	}
	return 0
}

// parseWouldPrune reads `git remote prune --dry-run` output: one " * [would prune] origin/x"
// line per remote-tracking branch that no longer exists on the server.
func parseWouldPrune(raw string) []string {
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		if _, rest, ok := strings.Cut(line, "[would prune]"); ok {
			if ref := strings.TrimSpace(rest); ref != "" {
				out = append(out, ref)
			}
		}
	}
	return out
}

// localsTrackingAny lists local branches whose upstream is one of the given remote-tracking refs.
func localsTrackingAny(root string, refs []string) []string {
	want := map[string]bool{}
	for _, r := range refs {
		want[r] = true
	}
	out, ok := gitpkg.Output(root, "for-each-ref", "--format=%(refname:short)%00%(upstream:short)", "refs/heads")
	if !ok {
		return nil
	}
	var names []string
	for _, line := range gitpkg.NonEmptyLines(out) {
		name, up, _ := strings.Cut(line, "\x00")
		if want[strings.TrimSpace(up)] {
			names = append(names, name)
		}
	}
	return names
}

// remoteDefaultBranch is the branch refs/remotes/<name>/HEAD points at ("" when it isn't set).
func remoteDefaultBranch(root, name string) string {
	out, code := gitpkg.ExitCode(root, "symbolic-ref", "--short", "-q", "refs/remotes/"+name+"/HEAD")
	if code != 0 {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(out), name+"/")
}

// pruneRemote deletes remote-tracking branches whose originals were deleted on the server.
// A dry run comes first, so the person sees exactly what would go.
func pruneRemote(root, name string, remotes []remoteInfo) int {
	r, code, ok := chooseRemote(remotes, name, "prune")
	if !ok {
		return code
	}
	dry := []string{"remote", "prune", "--dry-run", "--", r.name}
	ui.Say("DarkGray", "Checking what the server no longer has (this contacts it): "+ui.DisplayCommand(dry))
	out, ok := gitpkg.Output(root, dry...)
	if !ok {
		ui.ErrBlock(fmt.Sprintf("Error: could not check '%s'. Check your connection and access to the remote. Aborting.", r.name))
		return 1
	}
	stale := parseWouldPrune(out)
	if len(stale) == 0 {
		fmt.Println()
		ui.Say("Green", fmt.Sprintf("Nothing to prune: every copy of a '%s' branch still exists on the server.", r.name))
		fmt.Println()
		return 0
	}

	rows := make([][]ui.Cell, len(stale))
	for i, s := range stale {
		rows[i] = []ui.Cell{{s, "Red"}}
	}
	fmt.Println()
	ui.Table(fmt.Sprintf("Branches deleted on '%s' (%d), whose copies on your computer will go:", r.name, len(stale)), []string{"Remote-tracking branch"}, rows, false)
	if locals := localsTrackingAny(root, stale); len(locals) > 0 {
		fmt.Printf("These local branches track them. They stay, but will show as 'gone': %s\n", strings.Join(locals, ", "))
	}
	fmt.Println("Only your computer's copies of the remote's branches are deleted. Your own branches and the server are untouched.")
	fmt.Println()
	if !confirmYes(fmt.Sprintf("Delete these %d remote-tracking branch(es)?", len(stale))) {
		fmt.Println("Quit. Nothing was changed.")
		return 0
	}

	args := []string{"remote", "prune", "--", r.name}
	ui.Say("DarkGray", "Pruning: "+ui.DisplayCommand(args))
	if !gitpkg.Run(root, args...) {
		ui.ErrBlock(fmt.Sprintf("Error: Git could not prune '%s'. Aborting.", r.name))
		return 1
	}
	ui.Say("Green", fmt.Sprintf("Pruned %d branch(es).", len(stale)))
	return 0
}

// showRemote turns `git remote show` into a table of the server's branches.
func showRemote(root, name string, remotes []remoteInfo) int {
	r, code, ok := chooseRemote(remotes, name, "show")
	if !ok {
		return code
	}
	args := []string{"remote", "show", "--", r.name}
	ui.Say("DarkGray", "Asking the server (this contacts it): "+ui.DisplayCommand(args))
	out, ok := gitpkg.Output(root, args...)
	if !ok {
		ui.ErrBlock(fmt.Sprintf("Error: could not read '%s'. Check your connection and access to the remote. Aborting.", r.name))
		return 1
	}

	// the "Remote branches:" block lists "    name   tracked | new (...) | stale (...)"
	var rows [][]ui.Cell
	head, inBranches, stale := "", false, 0
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "HEAD branch:"):
			head = strings.TrimSpace(strings.TrimPrefix(trimmed, "HEAD branch:"))
		case strings.HasPrefix(trimmed, "Remote branch"):
			inBranches = true
		case inBranches && strings.HasPrefix(line, "    "):
			fields := strings.Fields(trimmed)
			if len(fields) < 2 {
				continue
			}
			status, color := strings.Join(fields[1:], " "), ""
			switch {
			case strings.HasPrefix(status, "stale"):
				color = "Yellow"
				stale++
			case strings.HasPrefix(status, "new"):
				color = "Cyan"
			}
			rows = append(rows, []ui.Cell{{fields[0], ""}, {status, color}})
		default:
			inBranches = false
		}
	}
	if len(rows) == 0 {
		// output in an unexpected shape (another language, or no branches): show it as Git wrote it
		fmt.Println(out)
		return 0
	}
	fmt.Println()
	fmt.Printf("Default branch on '%s': %s\n", r.name, head)
	ui.Table(fmt.Sprintf("Branches on '%s':", r.name), []string{"Branch", "Status"}, rows, false)
	if stale > 0 {
		fmt.Printf("%d stale branch(es) were deleted on the server. To remove your copies, run:\n", stale)
		ui.Say("Magenta", "ezgit remote prune "+r.name)
	}
	return 0
}

// setRemoteHead fixes which branch the remote counts as its default (refs/remotes/<name>/HEAD).
// With no branch it asks the server, which is right after a rename such as master to main.
func setRemoteHead(root, name, branch string, remotes []remoteInfo) int {
	r, code, ok := chooseRemote(remotes, name, "set the default branch of")
	if !ok {
		return code
	}
	before := remoteDefaultBranch(root, r.name)
	if before == "" {
		fmt.Printf("'%s' has no default branch recorded on your computer.\n", r.name)
	} else {
		fmt.Printf("Your computer thinks the default branch of '%s' is '%s'.\n", r.name, before)
	}

	args := []string{"remote", "set-head", r.name}
	if branch == "" {
		args = append(args, "--auto")
		ui.Say("DarkGray", "Asking the server for its default branch (this contacts it): "+ui.DisplayCommand(args))
	} else {
		if !refExists(root, "refs/remotes/"+r.name+"/"+branch) {
			ui.ErrBlock(fmt.Sprintf("Error: there is no branch '%s/%s' here. Run 'ezgit fetch %s' first, or check the name. Aborting.", r.name, branch, r.name))
			return 1
		}
		args = append(args, branch)
		ui.Say("DarkGray", "Setting the default branch: "+ui.DisplayCommand(args))
	}
	if !gitpkg.Run(root, args...) {
		ui.ErrBlock(fmt.Sprintf("Error: Git could not set the default branch of '%s'. Aborting.", r.name))
		return 1
	}
	after := remoteDefaultBranch(root, r.name)
	switch {
	case after == before:
		ui.Say("Green", fmt.Sprintf("Already correct: the default branch of '%s' is '%s'.", r.name, after))
	default:
		ui.Say("Green", fmt.Sprintf("The default branch of '%s' is now '%s'.", r.name, after))
	}
	return 0
}

// runRemote is `ezgit remote [add [name] [url]]`. Returns the exit code.
func runRemote(args []string) int {
	fs, o := flagsFor("remote", "[add|remove|rename|set-url|prune|show|set-head] [name] [value]")
	push := fs.Bool("push", false, "set-url: change only where pushes go, not where fetches come from")
	pos, code, ok := logParseArgs(fs, args, 3)
	if !ok {
		return code
	}
	action := ""
	if len(pos) > 0 {
		action = pos[0]
		if action == "rm" {
			action = "remove"
		}
		limit, known := remoteActionArgs[action]
		if !known {
			return usageError(fmt.Sprintf("unknown remote action '%s'; use add, remove, rename, set-url, prune, show or set-head, or no action for the menu", pos[0]))
		}
		if len(pos)-1 > limit {
			return usageError(fmt.Sprintf("'ezgit remote %s' takes at most %d argument(s)", action, limit))
		}
	}
	if *push && action != "set-url" {
		return usageError("--push only applies to 'ezgit remote set-url'")
	}

	root := preflight()
	showTip(*o, "A remote is a copy of this repository somewhere else, usually a server like GitHub. Its name (normally 'origin')\n"+
		"is a shortcut for its URL: fetch, pull and push use it to know where to download from and upload to.")
	ui.Say("DarkGray", "Listing remotes: git remote -v")
	remotes, ok := listRemotes(root)
	if !ok {
		ui.ErrBlock("Error: could not list the remotes. Aborting.")
		return 1
	}

	arg := func(i int) string {
		if len(pos) > i {
			return strings.TrimSpace(pos[i])
		}
		return ""
	}
	switch action {
	case "add":
		return addRemote(root, arg(1), arg(2), remotes)
	case "remove":
		return removeRemote(root, arg(1), remotes)
	case "rename":
		return renameRemote(root, arg(1), arg(2), remotes)
	case "set-url":
		return setRemoteURL(root, arg(1), arg(2), *push, remotes)
	case "prune":
		return pruneRemote(root, arg(1), remotes)
	case "show":
		return showRemote(root, arg(1), remotes)
	case "set-head":
		return setRemoteHead(root, arg(1), arg(2), remotes)
	}

	return remoteMenu(root, remotes)
}

// chooseRemoteInteractively shows the configured remotes and returns the selected one. When
// allowAll is true, 'a' and a blank answer with no suggested remote select every remote.
// quit distinguishes a deliberate quit or end-of-input from invalid input.
// to do: move this workflow to commands/ui after their exported apis are in place
func chooseRemoteInteractively(remotes []remoteInfo, suggested, action string, allowAll bool) (name string, all, quit, ok bool) {
	rows := make([][]ui.Cell, len(remotes))
	defaultID := 0
	for i, remote := range remotes {
		fetchURL, pushURL := remote.fetchURL, remote.pushURL
		if fetchURL == "" {
			fetchURL = "-"
		}
		if pushURL == "" {
			pushURL = "-"
		}
		rows[i] = []ui.Cell{{remote.name, ""}, {fetchURL, "DarkGray"}, {pushURL, "DarkGray"}}
		if strings.EqualFold(remote.name, suggested) {
			defaultID = i + 1
		}
	}
	ui.Table("Configured remotes:", []string{"Remote", "Fetch URL", "Push URL"}, rows, true)
	if allowAll {
		ui.Say("DarkGray", "Switches: input 'a' to fetch from all remotes")
	}

	promptText := "Input the ID of the remote to " + action
	if defaultID > 0 {
		promptText += fmt.Sprintf(", [blank] = default: %d", defaultID)
	} else if allowAll {
		promptText += ", [blank] = all remotes"
	}
	promptText += ", or 'q' to quit, and press enter"
	answer, got := ui.Prompt(promptText)
	if !got || strings.EqualFold(strings.TrimSpace(answer), "q") {
		return "", false, true, false
	}
	answer = strings.TrimSpace(answer)
	if answer == "" {
		if defaultID > 0 {
			return remotes[defaultID-1].name, false, false, true
		}
		if allowAll {
			return "", true, false, true
		}
		return "", false, true, false
	}
	if allowAll && strings.EqualFold(answer, "a") {
		return "", true, false, true
	}
	id, err := strconv.Atoi(answer)
	if err != nil || id < 1 || id > len(remotes) {
		ui.ErrBlock(fmt.Sprintf("Error: Invalid remote ID '%s'. Aborting.", answer))
		return "", false, false, false
	}
	return remotes[id-1].name, false, false, true
}
