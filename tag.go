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
	"fmt"
	"strings"
)

// runTag is `ezgit tag [name [commit]] [-m message]`. Returns the exit code.
func runTag(args []string) int {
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
