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

func runTag(args []string) int {
	fs, o := flagsFor("tag", "[name] [commit]")
	message := fs.String("m", "", "a message to attach to the tag (otherwise the tag is lightweight)")
	pos, code, ok := logParseArgs(fs, args, 2)
	if !ok {
		return code
	}
	requireGit()
	showTip(*o, "Tags are permanent names for commits. Unlike a branch, a tag never moves: v1.0 keeps pointing at the same commit forever.\n"+
		"Tags are often used to mark releases.")
	if len(pos) == 0 {
		say("DarkGray", "Listing tags:")
		out, ok := git("", "tag", "--sort=-creatordate")
		if !ok {
			errBlock("Error: git tag failed. Aborting.")
			return 1
		}
		lines := nonEmptyLines(out)
		if len(lines) == 0 {
			say("Yellow", "No tags exist yet.")
			return 0
		}
		for _, line := range lines {
			fmt.Println(line)
		}
		return 0
	}

	name := strings.TrimSpace(pos[0])
	commit := "HEAD"
	if len(pos) > 1 {
		commit = strings.TrimSpace(pos[1])
	}
	say("DarkGray", fmt.Sprintf("Tagging commit %s as '%s': git tag -a %s %s -m <message>", commit, name, name, commit))
	if *message == "" {
		fmt.Println("Enter a message for the tag (or leave blank for a lightweight tag):")
		fmt.Print("> ")
		var input string
		if _, err := fmt.Scanln(&input); err != nil && err.Error() != "unexpected newline" {
			errBlock(fmt.Sprintf("Error: could not read your input. Aborting: %v", err))
			return 1
		}
		*message = strings.TrimSpace(input)
	}
	args = []string{"tag"}
	if *message != "" {
		args = append(args, "-a", name, commit, "-m", *message)
	} else {
		args = append(args, name, commit)
	}
	out, ok := git("", args...)
	if !ok {
		errBlock(fmt.Sprintf("Error: git tag failed. Aborting.\n%s", out))
		return 1
	}
	say("Green", fmt.Sprintf("Tagged commit %s as '%s'.", commit, name))
	return 0
}