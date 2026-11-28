// tag.go - `ezgit tag`: list tags, or put a tag (a permanent name such as v1.0) on a commit.
//
//	ezgit tag                          list the tags, newest first
//	ezgit tag v1.0                     tag your current commit as v1.0 (asks for an optional message)
//	ezgit tag v1.0 1a2b3c4 -m "First release"   tag that commit, with a message
//
// Unlike a branch, a tag never moves: v1.0 keeps pointing at the same commit forever, which is why
// tags are used to mark releases.
package main

import (
	"flag"
	"fmt"
	"strings"
)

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
func showTags(tags []gitRef) {
	rows := make([][]cell, len(tags))
	for i, t := range tags {
		kind := "Lightweight"
		if t.annotated {
			kind = "Annotated"
		}
		rows[i] = []cell{{t.name, "Cyan"}, {t.date.Format("2006-01-02"), "Gray"}, {shortHash(t.target), "Yellow"},
			{kind, "DarkGray"}, {truncate(t.subject, 60), ""}}
	}
	table("Tags (newest first):", []string{"Tag", "Date", "Commit", "Type", "Message"}, rows, false)
}

// createTag checks the name and commit, shows what will be tagged, asks for an optional message
// (unless -m was given) and creates the tag.
func createTag(root string, req tagRequest, messageGiven bool) int {
	if _, code := gitCode(root, "check-ref-format", "refs/tags/"+req.name); code != 0 || strings.HasPrefix(req.name, "-") {
		errBlock(fmt.Sprintf("Error: '%s' isn't a valid tag name (no spaces, '~', '^', ':', '?', '*' or '..'). Aborting.", req.name))
		fmt.Println("Tags usually look like v1.0 or v2.3.1.")
		return 1
	}
	if refExists(root, "refs/tags/"+req.name) {
		errBlock(fmt.Sprintf("Error: the tag '%s' already exists. Tags are meant to never move, so pick a new name. Aborting.", req.name))
		fmt.Println("Run 'ezgit tag' to see the existing tags.")
		return 1
	}
	commit := req.commit
	if commit == "" {
		if readHead(root).unborn {
			errBlock("Error: there are no commits yet, so there is nothing to tag. Make a commit first (ezgit commit). Aborting.")
			return 1
		}
		commit = "HEAD"
	}
	summary, found := git(root, "log", "-1", "--date=short", "--format=%h  %ad  %s", "--end-of-options", commit+"^{commit}")
	if !found {
		errBlock(fmt.Sprintf("Error: could not find a commit called '%s'. Aborting.", commit))
		return 1
	}
	fmt.Println()
	fmt.Printf("The tag '%s' will point at this commit:\n", req.name)
	say("Cyan", "  "+strings.TrimSpace(summary))

	if !messageGiven {
		fmt.Println("A message makes an annotated tag, which also records who tagged it and when (best for releases).")
		answer, got := prompt("Input a message for the tag, [blank] = no message (a lightweight tag), or 'q' to quit, and press enter")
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

	say("DarkGray", "Creating the tag: "+displayCommand(req.args()))
	if !runGit(root, req.args()...) {
		errBlock(fmt.Sprintf("Error: Git could not create the tag '%s'. Aborting.", req.name))
		return 1
	}
	say("Green", fmt.Sprintf("Created the tag '%s'.", req.name))
	// tags aren't uploaded by a normal push, which surprises people
	fmt.Println("Tags stay on your computer until you push them. To upload your tags, run:")
	say("Magenta", "ezgit push --tags")
	return 0
}

// runTagCommand is `ezgit tag [name [commit]] [-m message]`. Returns the exit code.
func runTagCommand(args []string) int {
	fs, o := flagsFor("tag", "[name [commit]]")
	message := fs.String("m", "", "the tag's message (makes an annotated tag)")
	pos, code, ok := logParseArgs(fs, args, 2)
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
	if len(pos) == 0 && messageGiven {
		return usageError("-m needs a tag name, e.g. ezgit tag v1.0 -m \"First release\"")
	}

	root := preflight()
	showTip(*o, "A tag is a permanent name for one commit, such as v1.0. Unlike a branch it never moves,\n"+
		"so it's the usual way to mark a release. Tags are only shared when you push them.")

	if len(pos) > 0 {
		req := tagRequest{name: strings.TrimSpace(pos[0]), message: strings.TrimSpace(*message)}
		if len(pos) > 1 {
			req.commit = strings.TrimSpace(pos[1])
		}
		return createTag(root, req, messageGiven)
	}

	say("DarkGray", "Listing tags: git for-each-ref refs/tags")
	tags, ok := listTags(root)
	if !ok {
		errBlock("Error: could not list the tags. Aborting.")
		return 1
	}
	if len(tags) == 0 {
		fmt.Println("There are no tags yet. To tag your current commit, run:")
		say("Magenta", "ezgit tag v1.0")
		return 0
	}
	showTags(tags)
	return 0
}
