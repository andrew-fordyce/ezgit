// mv.go - `ezgit mv`: rename or move a tracked file or folder, and stage that, ready for your next
// commit.
//
//	ezgit mv old.txt new.txt      rename a file
//	ezgit mv notes.txt docs       move it into the docs folder (making docs/notes.txt)
//	ezgit mv Readme.md README.md  change only the capital letters (on Windows, git mv is the reliable way)
//
// Git doesn't actually record renames: each commit is a snapshot, and Git spots a rename afterwards
// when one file disappeared and a very similar one appeared. So renaming in Explorer and then
// staging both sides gives the same result; `git mv` just does it in one step.
package main

func runMv(args []string) int {
	root := preflight()
	fs, o := flagsFor("mv")
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	showTip(*o, "Renaming or moving a file or folder is the same as deleting it and adding it again. "+
		"This command does both in one step and stages the change for your next commit.")

	if len(*o) != 2 {
		return usageError("exactly two paths are required: the old path and the new path")
	}
	oldPath := (*o)[0]
	newPath := (*o)[1]

	if !runGit(root, "mv", "--", oldPath, newPath) {
		errBlock("Error: Git failed while renaming '" + oldPath + "' to '" + newPath + "'. Aborting.")
		return 1
	}
	say("Green", "Renamed '"+oldPath+"' to '"+newPath+"', and staged that change for your next commit.")
	return 0
}
