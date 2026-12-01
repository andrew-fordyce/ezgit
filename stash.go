package main

import "strings"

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

	if !*push {
		return usageError("Error") //fix later
	}
	if !pushStash(root, *inc, *keep, *msg, nil) {
		errBlock("Error: Failed to create stash. Aborting.")
		return 1
	}

	return 0
}
