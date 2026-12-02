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

	root := preflight()

	previewArg, cleanArg := cleanArgs(*ignored)
	say("DarkGray", "Previewing untracked paths: "+cleanCommand(root, previewArg))
	preview, ok := cleanPreview(root, *ignored)
	if !ok {
		errBlock("Error: git clean preview failed. Aborting.")
		return 1
	}
	if len(preview) == 0 {
		say("Green", "No untracked paths are available to clean.")
		return 0
	}
	say("Yellow", "Git proposes to permanently remove:")
	for _, line := range preview {
		say("Gray", "  "+line)
	}

	if *ignored {
		say("Yellow", "Warning: untracked files are included.")
	}

	say("DarkGray", "Cleaning untracked paths: "+cleanCommand(root, cleanArg))

	if !runGit(root, "clean", cleanArg) {
		errBlock("Error: git clean failed. Aborting.")
		fmt.Println("Review Git's messages above; some paths may already have been removed.")
		return 1
	}
	say("Green", "Untracked paths cleaned successfully.")
	return 0
}
