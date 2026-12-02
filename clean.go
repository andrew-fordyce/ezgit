package main

import (
	"fmt"
	"strings"
)

func cleanArgs(ignored bool) (preview, clean string) {
	// Preview and deletion use matching scopes; -n makes the first command harmless.
	if ignored {
		return "-ndx", "-fdx"
	}
	return "-nd", "-fd"
}
func cleanPreview(root string, ignored bool) ([]string, bool) {
	preview, _ := cleanArgs(ignored)
	out, ok := git(root, "clean", preview)
	return nonEmptyLines(out), ok
}

func cleanCommand(root, arg string) string {
	// replace single quotes so that the displayed command can be copypastad
	return fmt.Sprintf("git -C '%s' clean %s", strings.ReplaceAll(root, "'", "''"), arg)
}

func runClean(args []string) int {
	fs, _ := flagsFor("clean")
	ignored := fs.Bool("include-ignored", false, "also remove untracked files")
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}

	// root := preflight()

	if *ignored {
		say("Yellow", "Warning: untracked files are included.")
	}

	return 0
}
