// rm.go - `ezgit rm`: delete tracked files (or just stop tracking them) and stage that, ready for
// your next commit.
//
//	ezgit rm old.txt            delete old.txt and stage the deletion
//	ezgit rm docs/drafts        delete a folder and every tracked file in it
//	ezgit rm --cached .env      stop tracking .env but keep it on your computer (offers .gitignore)
//	ezgit rm --force notes.txt  delete it even though it has changes that were never committed
//
// Deleting a file in Explorer and then staging that is exactly the same as `git rm`; this does both
// in one go, shows what will be removed first, and explains what it means for everyone else.
package main

func runRm(args []string) int {
	root := preflight()
	fs, o := flagsFor("rm")
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	showTip(*o, "Deleting a file in Explorer and then staging that is exactly the same as `git rm`.\n"+
		"This command does both in one step and stages the change for your next commit.")

	if len(*o) != 1 {
		return usageError("exactly one path is required: the file or folder to delete")
	}
	path := (*o)[0]

	if !runGit(root, "rm", "--", path) {
		errBlock("Error: Git failed while removing '" + path + "'. Aborting.")
		return 1
	}

	
	say("Green", "Removed '"+path+"' and staged that change for your next commit.")
	return 0
}
