package main

// terminal viewer for diffs
//
// with no target branch, it selects the current working tree and defaults to uncommitted changes vs head, a clean
// tree defaults to the auto selected trunk branch. The chosen comparison is announced before discovery, in the
// first draft we just compare to HEAD to get it working
//
// discovery: finds all changed files
// selection: displays a numbered list of all changed files
// review and execution: performs a git diff on the selected file(s)

func runDiff(args []string) int {

	root := preflight()
	// need to actually use the root var to make it compile, doing the preflight is worthwhile even if we dont use the var
	say("DarkGray", root)

	// first draft we just compare HEAD to the trunk, say variable so that it compiles
	target := "HEAD"
	say("DarkGray", target)

	gitCode(root, "diff HEAD")

	return 0

}
