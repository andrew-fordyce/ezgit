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

import "strings"

// runMv is `ezgit mv [from] [to]`. Returns the exit code.
func runMv(args []string) int {
	fs, o := flagsFor("mv", "[from] [to]")
	pos, code, ok := logParseArgs(fs, args, 2)
	if !ok {
		return code
	}
	root := preflight()
	showTip(*o, "Renaming or moving a file this way stages the change straight away. Git doesn't store renames:\n"+
		"it notices them when a file vanished and a very similar one appeared, so the file's history\n"+
		"carries on under the new name (ezgit log follows it across the rename).")

	from, to := "", ""
	if len(pos) > 0 {
		from = strings.TrimSpace(pos[0])
	}
	if len(pos) > 1 {
		to = strings.TrimSpace(pos[1])
	}
	if from == "" {
		if from, ok = askPath("Input the file or folder to rename or move (from the folder you're in)"); !ok {
			return 0
		}
	}
	say("Green", "Renamed '"+oldPath+"' to '"+newPath+"', and staged that change for your next commit.")
	return 0
}
