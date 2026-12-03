// remote.go - `ezgit remote`: see which remotes (copies of this repository on a server, such as
// GitHub) are set up, and add a new one.
//
//	ezgit remote                          list the remotes and their URLs
//	ezgit remote add                      add a remote, asking for its name and URL
//	ezgit remote add origin https://...   add the remote 'origin' with that URL
//
// A remote is just a saved name for a URL, so you can type `origin` instead of the whole address.
package main

import (
	"fmt"
	"strings"
)

// runRemoteList is `ezgit remote`. Returns the exit code.
func runRemoteList() int {
	requireGit()
	out, err := git("", "remote", "-v")
	if err != nil {
		errBlock("Error: could not list remotes. Aborting.")
		return 1
	}
	if strings.TrimSpace(out) == "" {
		say("Yellow", "No remotes are set up for this repository.")
		fmt.Println("To add one, run:")
		say("Magenta", "ezgit remote add <name> <url>")
		return 0
	}
	fmt.Println(out)
	return 0
}

func runRemoteAdd(args []string) int {
	requireGit()
	name := ""
	url := ""
	if len(args) > 0 {
		name = args[0]
	}
	if len(args) > 1 {
		url = args[1]
	}
	if name == "" {
		name = prompt("Enter the name for the new remote (e.g. origin): ")
	}
	if url == "" {
		url = prompt("Enter the URL for the new remote (e.g. https://github.com/you/proj.git): ")
	}
	_, err := git("", "remote", "add", name, url)
	if err != nil {
		errBlock("Error: could not add remote. Aborting.")
		return 1
	}
	say("Green", "Remote added successfully.")
	return 0
}

// runRemoteCommand is `ezgit remote [add [name] [url]]`. Returns the exit code.
func runRemote(args []string) int {
	fs, o := flagsFor("remote", "[add [name] [url]]")
	pos, code, ok := logParseArgs(fs, args, 3)
	if !ok {
		return code
	}
	adding := len(pos) > 0 && pos[0] == "add"
	if len(pos) > 0 && !adding {
		return usageError(fmt.Sprintf("unknown remote action '%s'; use 'ezgit remote' to list, or 'ezgit remote add'", pos[0]))
	}
	if !adding && len(pos) > 1 {
		return usageError("only 'ezgit remote add' takes a name and URL")
	}

	root := preflight()
	showTip(*o, "A remote is a copy of this repository somewhere else, usually a server like GitHub. Its name (normally 'origin')\n"+
		"is a shortcut for its URL: fetch, pull and push use it to know where to download from and upload to.")
	say("DarkGray", "Listing remotes: git remote -v")
	remotes, ok := listRemotes(root)
	if !ok {
		errBlock("Error: could not list the remotes. Aborting.")
		return 1
	}

	if adding {
		name, url := "", ""
		if len(pos) > 1 {
			name = strings.TrimSpace(pos[1])
		}
		if len(pos) > 2 {
			url = strings.TrimSpace(pos[2])
		}
		return addRemote(root, name, url, remotes)
	}

	if len(remotes) == 0 {
		fmt.Println("This repository has no remotes yet, so it only exists on your computer.")
		fmt.Println("To connect it to a server (e.g. an empty GitHub repository), run:")
		say("Magenta", "ezgit remote add origin <URL>")
		return 0
	}
	showRemotes(remotes)
	return 0
}
