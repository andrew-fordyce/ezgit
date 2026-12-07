// tag.go - `ezgit tag`: list tags, or put a tag (a permanent name such as v1.0) on a commit.
//
//	ezgit tag                          list the tags, then create, delete, rename or push from a prompt
//	ezgit tag v1.0                     tag your current commit as v1.0 (asks for an optional message)
//	ezgit tag v1.0 1a2b3c4 -m "First release"   tag that commit, with a message
//	ezgit tag delete [name]               delete a tag here (and offer to delete it on the server too)
//	ezgit tag rename [old] [new]          give a tag a new name
//	ezgit tag push [name]                 upload just that one tag
//
// Unlike a branch, a tag never moves: v1.0 keeps pointing at the same commit forever, which is why
// tags are used to mark releases.
package commands

import (
	"ezgit/internal/git"
	"ezgit/internal/ui"
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// tagActionArgs is how many arguments each action takes. These words can't be tag names.
var tagActionArgs = map[string]int{"delete": 1, "rename": 2, "push": 1}

// tagRequest is one `git tag` that creates a tag.
type tagRequest struct {
	name    string
	commit  string // what to tag; "" means HEAD (your current commit)
	message string // "" makes a lightweight tag (just a name); otherwise an annotated tag
}

// args turns the request into git arguments. An annotated tag (-a) also records who made it, when,
// and the message, so it is the usual choice for releases. "--" ends the options, so a tag name
// can never be mistaken for one.
func (t tagRequest) args() []string {
	args := []string{"tag"}
	if t.message != "" {
		args = append(args, "-a", "-m", t.message)
	}
	args = append(args, "--", t.name)
	if t.commit != "" {
		args = append(args, t.commit)
	}
	return args
}

// showTags prints the tags table, newest first.
func showTags(tags []git.GitRef, ids bool) {
	rows := make([][]ui.Cell, len(tags))
	for i, t := range tags {
		kind := "Lightweight"
		if t.Annotated {
			kind = "Annotated"
		}
		rows[i] = []ui.Cell{{t.Name, "Cyan"}, {t.Date.Format("2006-01-02"), "Gray"}, {git.ShortHash(t.Target), "Yellow"},
			{kind, "DarkGray"}, {ui.Truncate(t.Subject, 60), ""}}
	}
	ui.Table("Tags (newest first):", []string{"Tag", "Date", "Commit", "Type", "Message"}, rows, ids)
}

// tagMenu is what plain `ezgit tag` does: show the tags, then take one letter (optionally followed
// by a tag ID, e.g. "d 2") to create, delete, rename or push.
func tagMenu(root string) int {
	ui.Say("DarkGray", "Listing tags: git for-each-ref refs/tags")
	tags, ok := git.ListTags(root)
	if !ok {
		ui.ErrBlock("Error: could not list the tags. Aborting.")
		return 1
	}
	if len(tags) == 0 {
		fmt.Println("There are no tags yet.")
	} else {
		showTags(tags, true)
	}

	fmt.Println()
	if len(tags) == 0 {
		ui.Say("DarkGray", "Switches: you can input 'c' to create a tag")
	} else {
		ui.Say("DarkGray", "Switches: 'c' create a tag, 'd' delete, 'r' rename, 'p' push one to the server. Add a tag ID to skip the question, e.g. 'd 2'")
	}
	line, got := ui.Prompt("Input a switch, or 'q' to quit, and press enter")
	fmt.Println()
	fields := strings.Fields(strings.ToLower(line))
	if !got || len(fields) == 0 || fields[0] == "q" {
		fmt.Println("Quit.")
		return 0
	}
	if len(fields) > 2 {
		ui.ErrBlock("Error: too many values. Use a letter, then optionally a tag ID, e.g. 'd 2'. Aborting.")
		return 1
	}
	letter := fields[0]

	if letter == "c" {
		if len(fields) > 1 {
			ui.ErrBlock("Error: 'c' creates a new tag, so it doesn't take a tag ID. Aborting.")
			return 1
		}
		return createFromMenu(root)
	}

	verbs := map[string]string{"d": "delete", "r": "rename", "p": "push"}
	verb, known := verbs[letter]
	if !known {
		ui.ErrBlock(fmt.Sprintf("Error: Invalid input '%s'. Aborting.", letter))
		return 1
	}
	if len(tags) == 0 {
		ui.ErrBlock("Error: there are no tags yet, so the only switch is 'c'. Aborting.")
		return 1
	}

	answer := ""
	if len(fields) > 1 {
		answer = fields[1]
	} else {
		a, got := ui.Prompt(fmt.Sprintf("Input the ID of the tag to %s, or 'q' to quit, and press enter", verb))
		fmt.Println()
		answer = strings.TrimSpace(a)
		if !got || answer == "" || strings.EqualFold(answer, "q") {
			fmt.Println("Quit.")
			return 0
		}
	}
	id, err := strconv.Atoi(answer)
	if err != nil || id < 1 || id > len(tags) {
		ui.ErrBlock(fmt.Sprintf("Error: Invalid tag ID '%s' (1-%d). Aborting.", answer, len(tags)))
		return 1
	}
	name := tags[id-1].Name

	switch letter {
	case "d":
		return deleteTag(root, name, "")
	case "r":
		return renameTag(root, name, "", "")
	default:
		return pushTag(root, name, "")
	}
}

// createFromMenu asks for a name (and optionally a commit), then hands over to createTag, which
// checks them and asks for the message.
func createFromMenu(root string) int {
	a, got := ui.Prompt("Input a name for the new tag (e.g. v1.0), or 'q' (or blank) to quit, and press enter")
	fmt.Println()
	name := strings.TrimSpace(a)
	if !got || name == "" || strings.EqualFold(name, "q") {
		fmt.Println("Quit.")
		return 0
	}
	c, got := ui.Prompt("Input the commit to tag, [blank] = your current commit, or 'q' to quit, and press enter")
	fmt.Println()
	commit := strings.TrimSpace(c)
	if !got || strings.EqualFold(commit, "q") {
		fmt.Println("Quit.")
		return 0
	}
	return createTag(root, tagRequest{name: name, commit: commit}, false)
}

// chooseTag returns the tag named, or lists the tags and asks when no name was given.
// ok is false when there is nothing to do (code 0) or something went wrong (code 1).
func chooseTag(root, name, doing string) (t git.GitRef, code int, ok bool) {
	tags, listed := git.ListTags(root)
	if !listed {
		ui.ErrBlock("Error: could not list the tags. Aborting.")
		return git.GitRef{}, 1, false
	}
	if len(tags) == 0 {
		fmt.Println("There are no tags yet, so there is nothing to " + doing + ".")
		return git.GitRef{}, 0, false
	}
	if name != "" {
		for _, x := range tags {
			if x.Name == name {
				return x, 0, true
			}
		}
		ui.ErrBlock(fmt.Sprintf("Error: there is no tag called '%s'. Run 'ezgit tag' to see the tags. Aborting.", name))
		return git.GitRef{}, 1, false
	}
	showTags(tags, true)
	answer, got := ui.Prompt(fmt.Sprintf("Input the ID of the tag to %s, or 'q' to quit, and press enter", doing))
	fmt.Println()
	answer = strings.TrimSpace(answer)
	if !got || answer == "" || strings.EqualFold(answer, "q") {
		fmt.Println("Quit.")
		return git.GitRef{}, 0, false
	}
	id, err := strconv.Atoi(answer)
	if err != nil || id < 1 || id > len(tags) {
		ui.ErrBlock(fmt.Sprintf("Error: Invalid tag ID '%s'. Aborting.", answer))
		return git.GitRef{}, 1, false
	}
	return tags[id-1], 0, true
}

// tagRemote picks the remote to use: the one named with --remote, else your usual one.
// An empty result with ok=true means the repository has no remote.
func tagRemote(root, wanted string) (remote string, ok bool) {
	remotes, listed := git.ListRemotes(root)
	if !listed {
		ui.ErrBlock("Error: could not list the configured remotes. Aborting.")
		return "", false
	}
	if wanted != "" {
		if !slices.Contains(git.RemoteNames(remotes), wanted) {
			ui.ErrBlock(fmt.Sprintf("Error: there is no remote called '%s'. Configured remotes: %s.", wanted, strings.Join(git.RemoteNames(remotes), ", ")))
			return "", false
		}
		return wanted, true
	}
	return chooseFetchRemote(remotes, ""), true
}

// remoteTagID asks the server whether it has the tag, and what it points at. exists is false
// when the server has no tag of that name; ok is false when the server couldn't be asked.
func remoteTagID(root, remote, name string) (id string, exists, ok bool) {
	out, ok := git.Git(root, "ls-remote", "--tags", remote, "refs/tags/"+name)
	if !ok {
		return "", false, false
	}
	for _, line := range git.NonEmptyLines(out) {
		if fields := strings.Fields(line); len(fields) == 2 && fields[1] == "refs/tags/"+name {
			return fields[0], true, true
		}
	}
	return "", false, true
}

// createTag checks the name and commit, shows what will be tagged, asks for an optional message
// (unless -m was given) and creates the tag.
func createTag(root string, req tagRequest, messageGiven bool) int {
	if _, isAction := tagActionArgs[req.name]; isAction {
		ui.ErrBlock(fmt.Sprintf("Error: '%s' is the name of an ezgit tag action, so it can't be used as a tag name. Aborting.", req.name))
		return 1
	}
	if _, code := git.GitCode(root, "check-ref-format", "refs/tags/"+req.name); code != 0 || strings.HasPrefix(req.name, "-") {
		ui.ErrBlock(fmt.Sprintf("Error: '%s' isn't a valid tag name (no spaces, '~', '^', ':', '?', '*' or '..'). Aborting.", req.name))
		fmt.Println("Tags usually look like v1.0 or v2.3.1.")
		return 1
	}
	if git.RefExists(root, "refs/tags/"+req.name) {
		ui.ErrBlock(fmt.Sprintf("Error: the tag '%s' already exists. Tags are meant to never move, so pick a new name. Aborting.", req.name))
		fmt.Println("Run 'ezgit tag' to see the existing tags.")
		return 1
	}
	commit := req.commit
	if commit == "" {
		if git.ReadHead(root).Unborn {
			ui.ErrBlock("Error: there are no commits yet, so there is nothing to tag. Make a commit first (ezgit commit). Aborting.")
			return 1
		}
		commit = "HEAD"
	}
	summary, found := git.Git(root, "log", "-1", "--date=short", "--format=%h  %ad  %s", "--end-of-options", commit+"^{commit}")
	if !found {
		ui.ErrBlock(fmt.Sprintf("Error: could not find a commit called '%s'. Aborting.", commit))
		return 1
	}
	fmt.Println()
	fmt.Printf("The tag '%s' will point at this commit:\n", req.name)
	ui.Say("Cyan", "  "+strings.TrimSpace(summary))

	if !messageGiven {
		fmt.Println("A message makes an annotated tag, which also records who tagged it and when (best for releases).")
		answer, got := ui.Prompt("Input a message for the tag, [blank] = no message (a lightweight tag), or 'q' to quit, and press enter")
		fmt.Println()
		answer = strings.TrimSpace(answer)
		if !got || strings.EqualFold(answer, "q") {
			fmt.Println("Quit.")
			return 0
		}
		req.message = answer
	} else if !confirmYes(fmt.Sprintf("Create the tag '%s'?", req.name)) {
		fmt.Println("Quit.")
		return 0
	}

	ui.Say("DarkGray", "Creating the tag: "+ui.DisplayCommand(req.args()))
	if !git.RunGit(root, req.args()...) {
		ui.ErrBlock(fmt.Sprintf("Error: Git could not create the tag '%s'. Aborting.", req.name))
		return 1
	}
	ui.Say("Green", fmt.Sprintf("Created the tag '%s'.", req.name))
	// tags aren't uploaded by a normal push, which surprises people
	fmt.Println("Tags stay on your computer until you push them. To upload your tags, run:")
	ui.Say("Magenta", "ezgit push --tags")
	return 0
}

// deleteTag removes a tag here, then offers to remove it from the server as well.
func deleteTag(root, name, remoteFlag string) int {
	t, code, ok := chooseTag(root, name, "delete")
	if !ok {
		return code
	}
	remote, ok := tagRemote(root, remoteFlag)
	if !ok {
		return 1
	}
	fmt.Println()
	ui.Say("Yellow", fmt.Sprintf("This deletes the tag '%s' (commit %s) from your computer.", t.Name, git.ShortHash(t.Target)))
	fmt.Println("No commits are deleted, only the name pointing at one.")
	if !confirmYes(fmt.Sprintf("Delete the tag '%s'?", t.Name)) {
		fmt.Println("Quit. Nothing was changed.")
		return 0
	}
	args := []string{"tag", "-d", "--", t.Name}
	ui.Say("DarkGray", "Deleting the tag: "+ui.DisplayCommand(args))
	if !git.RunGit(root, args...) {
		ui.ErrBlock(fmt.Sprintf("Error: Git could not delete the tag '%s'. Aborting.", t.Name))
		return 1
	}
	ui.Say("Green", fmt.Sprintf("Deleted the tag '%s' from your computer.", t.Name))
	if t.Annotated {
		fmt.Println("It was annotated, so its message and tagger are lost. A lightweight tag can be put back with:")
	} else {
		fmt.Println("To put it back, run:")
	}
	ui.Say("Magenta", fmt.Sprintf("git tag %s %s", t.Name, t.Target))

	if remote == "" {
		return 0
	}
	ui.Say("DarkGray", fmt.Sprintf("Checking whether '%s' also has it (this contacts the server): git ls-remote --tags %s refs/tags/%s", remote, remote, t.Name))
	_, onRemote, asked := remoteTagID(root, remote, t.Name)
	if !asked {
		ui.Say("Yellow", fmt.Sprintf("Couldn't reach '%s', so only your copy was deleted.", remote))
		return 0
	}
	if !onRemote {
		return 0
	}
	fmt.Println()
	ui.Say("Yellow", fmt.Sprintf("'%s' still has the tag '%s'.", remote, t.Name))
	fmt.Println("Deleting it there removes it for everyone, but anyone who already fetched it keeps their copy,")
	fmt.Println("and a release or build that was triggered by the tag isn't undone.")
	if !confirmYes(fmt.Sprintf("Also delete '%s' from '%s'?", t.Name, remote)) {
		fmt.Println("Left it on the server. To delete it later, run:")
		ui.Say("Magenta", fmt.Sprintf("git push %s --delete refs/tags/%s", remote, t.Name))
		return 0
	}
	del := []string{"push", remote, "--delete", "refs/tags/" + t.Name}
	ui.Say("DarkGray", "Deleting it on the server: "+ui.DisplayCommand(del))
	if !git.RunGit(root, del...) {
		ui.ErrBlock(fmt.Sprintf("Error: Git could not delete the tag on '%s'. Aborting.", remote))
		return 1
	}
	ui.Say("Green", fmt.Sprintf("Deleted '%s' from '%s'.", t.Name, remote))
	return 0
}

// renameTag makes a tag with the new name on the same commit, then deletes the old one. Git has no
// rename for tags, so an annotated tag is recreated with the same message (new tagger and date).
// Note: for a signed tag, %(contents) is the raw tag body, which already includes the trailing PGP
// (or SSH) signature block as plain text, so it comes along for free -- it just won't verify, since
// the new tag object has a different name, tagger and date than what was actually signed.
func renameTag(root, oldName, newName, remoteFlag string) int {
	t, code, ok := chooseTag(root, oldName, "rename")
	if !ok {
		return code
	}
	if newName == "" {
		answer, got := ui.Prompt(fmt.Sprintf("Input the new name for '%s', or 'q' (or blank) to quit, and press enter", t.Name))
		fmt.Println()
		newName = strings.TrimSpace(answer)
		if !got || newName == "" || strings.EqualFold(newName, "q") {
			fmt.Println("Quit.")
			return 0
		}
	}
	if _, isAction := tagActionArgs[newName]; isAction {
		ui.ErrBlock(fmt.Sprintf("Error: '%s' is the name of an ezgit tag action, so it can't be used as a tag name. Aborting.", newName))
		return 1
	}
	if _, c := git.GitCode(root, "check-ref-format", "refs/tags/"+newName); c != 0 || strings.HasPrefix(newName, "-") {
		ui.ErrBlock(fmt.Sprintf("Error: '%s' isn't a valid tag name. Aborting.", newName))
		return 1
	}
	if git.RefExists(root, "refs/tags/"+newName) {
		ui.ErrBlock(fmt.Sprintf("Error: the tag '%s' already exists. Aborting.", newName))
		return 1
	}

	req := tagRequest{name: newName, commit: t.Target}
	signed := false
	if t.Annotated {
		msg, _ := git.Git(root, "for-each-ref", "--format=%(contents)", "refs/tags/"+t.Name)
		req.message = strings.TrimSpace(msg)
		if req.message == "" {
			req.message = t.Subject
		}
		if sig, _ := git.Git(root, "for-each-ref", "--format=%(contents:signature)", "refs/tags/"+t.Name); strings.TrimSpace(sig) != "" {
			signed = true
		}
	}
	ui.Say("DarkGray", "Creating the new name: "+ui.DisplayCommand(req.args()))
	if !git.RunGit(root, req.args()...) {
		ui.ErrBlock(fmt.Sprintf("Error: Git could not create '%s'. Nothing was changed. Aborting.", newName))
		return 1
	}
	del := []string{"tag", "-d", "--", t.Name}
	ui.Say("DarkGray", "Removing the old name: "+ui.DisplayCommand(del))
	if !git.RunGit(root, del...) {
		ui.ErrBlock(fmt.Sprintf("Error: '%s' was created, but Git could not delete '%s'. Delete it with: ezgit tag delete %s", newName, t.Name, t.Name))
		return 1
	}
	ui.Say("Green", fmt.Sprintf("Renamed '%s' to '%s' (still on commit %s).", t.Name, newName, git.ShortHash(t.Target)))
	if signed {
		fmt.Println("It was signed, so the new tag keeps the original signature text in its message, but as plain text: it can't verify, since the new tag has a different name, tagger and date.")
	} else if t.Annotated {
		fmt.Println("It's annotated, so it was recreated with the same message but a new tagger and date.")
	}

	remote, ok := tagRemote(root, remoteFlag)
	if !ok || remote == "" {
		return 0
	}
	if _, onRemote, asked := remoteTagID(root, remote, t.Name); asked && onRemote {
		fmt.Println()
		ui.Say("Yellow", fmt.Sprintf("'%s' still has the old name '%s'. Renaming here doesn't change the server. To finish, run:", remote, t.Name))
		ui.Say("Magenta", fmt.Sprintf("git push %s --delete refs/tags/%s", remote, t.Name))
		ui.Say("Magenta", "ezgit tag push "+newName)
	}
	return 0
}

// pushTag uploads one tag, refusing to overwrite a server tag that points somewhere else.
func pushTag(root, name, remoteFlag string) int {
	t, code, ok := chooseTag(root, name, "push")
	if !ok {
		return code
	}
	remote, ok := tagRemote(root, remoteFlag)
	if !ok {
		return 1
	}
	if remote == "" {
		ui.ErrBlock("Error: this repository has no remotes, so there is nowhere to push to.")
		fmt.Println("To connect it to a server, run:")
		ui.Say("Magenta", "ezgit remote add origin <URL>")
		return 1
	}
	ui.Say("DarkGray", fmt.Sprintf("Checking what '%s' has (this contacts the server): git ls-remote --tags %s refs/tags/%s", remote, remote, t.Name))
	theirs, onRemote, asked := remoteTagID(root, remote, t.Name)
	if !asked {
		ui.ErrBlock(fmt.Sprintf("Error: could not reach '%s'. Check your connection and access. Aborting.", remote))
		return 1
	}
	if onRemote {
		ours, _ := git.Git(root, "rev-parse", "refs/tags/"+t.Name)
		if strings.TrimSpace(ours) == theirs {
			ui.Say("Green", fmt.Sprintf("'%s' already has the tag '%s', pointing at the same place. Nothing to do.", remote, t.Name))
			return 0
		}
		ui.ErrBlock(fmt.Sprintf("Error: '%s' already has a tag called '%s' that points at a different commit. Tags are meant never to move, so ezgit won't overwrite it. Aborting.", remote, t.Name))
		fmt.Println("Pick a new name for yours (ezgit tag rename), or delete the one on the server first.")
		return 1
	}

	fmt.Println()
	fmt.Printf("This uploads the tag '%s' (commit %s) to '%s'. Other tags are not sent.\n", t.Name, git.ShortHash(t.Target), remote)
	if !confirmYes(fmt.Sprintf("Push the tag '%s' to '%s'?", t.Name, remote)) {
		fmt.Println("Quit. Nothing was uploaded.")
		return 0
	}
	args := []string{"push", remote, "refs/tags/" + t.Name}
	ui.Say("DarkGray", "Pushing the tag: "+ui.DisplayCommand(args))
	if !git.RunGit(root, args...) {
		ui.ErrBlock(fmt.Sprintf("Error: Git could not push the tag to '%s'. Aborting.", remote))
		return 1
	}
	ui.Say("Green", fmt.Sprintf("Pushed the tag '%s' to '%s'.", t.Name, remote))
	fmt.Println("If '" + remote + "' builds or releases when a tag arrives, that will start now.")
	return 0
}

// RunTag is `ezgit tag [name [commit]] [-m message]`. Returns the exit code.
func RunTag(args []string) int {
	fs, o := flagsFor("tag", "[name [commit]] | delete|rename|push [name]")
	message := fs.String("m", "", "the tag's message (makes an annotated tag)")
	remoteFlag := fs.String("remote", "", "delete, rename and push: the remote to use (default: your usual one)")
	pos, code, ok := logParseArgs(fs, args, 3)
	if !ok {
		return code
	}
	// fs.Visit only visits flags that were actually typed, so `-m ""` still counts as given
	messageGiven := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "m" {
			messageGiven = true
		}
	})
	action := ""
	if len(pos) > 0 {
		if limit, isAction := tagActionArgs[pos[0]]; isAction {
			action = pos[0]
			if len(pos)-1 > limit {
				return usageError(*o, fmt.Sprintf("'ezgit tag %s' takes at most %d argument(s)", action, limit))
			}
			if messageGiven {
				return usageError(*o, "-m only applies when creating a tag")
			}
		} else if len(pos) > 2 {
			return usageError(*o, "too many arguments; use ezgit tag [name [commit]]")
		}
	}
	if action == "" && *remoteFlag != "" {
		return usageError(*o, "--remote only applies to 'ezgit tag delete', 'rename' and 'push'")
	}
	if len(pos) == 0 && messageGiven {
		return usageError(*o, "-m needs a tag name, e.g. ezgit tag v1.0 -m \"First release\"")
	}

	root := preflight()
	showTip(*o, "A tag is a permanent name for one commit, such as v1.0. Unlike a branch it never moves,\n"+
		"so it's the usual way to mark a release. Tags are only shared when you push them.")

	arg := func(i int) string {
		if len(pos) > i {
			return strings.TrimSpace(pos[i])
		}
		return ""
	}
	switch action {
	case "delete":
		return deleteTag(root, arg(1), *remoteFlag)
	case "rename":
		return renameTag(root, arg(1), arg(2), *remoteFlag)
	case "push":
		return pushTag(root, arg(1), *remoteFlag)
	}

	if len(pos) > 0 {
		req := tagRequest{name: strings.TrimSpace(pos[0]), message: strings.TrimSpace(*message)}
		if len(pos) > 1 {
			req.commit = strings.TrimSpace(pos[1])
		}
		return createTag(root, req, messageGiven)
	}

	return tagMenu(root)
}
