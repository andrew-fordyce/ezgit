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
	"os"
	"strings"
)

// runRemote is `ezgit remote [add] [name] [url]`. Returns the exit code.
func runRemote(args []string) int {
	if len(args) == 0 {
		return runRemoteList()
	}
	if args[0] == "add" {
		return runRemoteAdd(args[1:])
	}
	errBlock("Error: unknown subcommand. Run `ezgit remote --help` for usage.")
	return 1
}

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