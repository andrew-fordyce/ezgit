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

// showRemotes prints a table of the configured remotes. The push URL column only appears when some
// remote pushes somewhere different from where it fetches, which is unusual.
func showRemotes(remotes []remoteInfo) {
	splitPush := false
	for _, r := range remotes {
		if r.pushURL != "" && r.pushURL != r.fetchURL {
			splitPush = true
		}
	}
	headers := []string{"Name", "URL"}
	if splitPush {
		headers = []string{"Name", "Fetch URL", "Push URL"}
	}
	rows := make([][]cell, len(remotes))
	for i, r := range remotes {
		rows[i] = []cell{{r.name, "Cyan"}, {r.fetchURL, ""}}
		if splitPush {
			rows[i] = append(rows[i], cell{r.pushURL, ""})
		}
	}
	table("Remotes:", headers, rows, false)
}

// remoteAddRequest is one `git remote add <name> <url>`.
type remoteAddRequest struct {
	name, url string
}

// args turns the request into git arguments. "--" stops a URL or name that starts with "-" being
// read as an option.
func (r remoteAddRequest) args() []string {
	return []string{"remote", "add", "--", r.name, r.url}
}

// checkRemoteName explains what's wrong with a remote name, or returns "" when it's fine. Git
// stores remotes under refs/remotes/<name>/, so the name must be usable in a ref.
func checkRemoteName(root, name string, existing []remoteInfo) string {
	for _, r := range existing {
		if r.name == name {
			return fmt.Sprintf("there is already a remote called '%s' (%s)", name, r.fetchURL)
		}
	}
	if strings.HasPrefix(name, "-") || strings.ContainsAny(name, " \t/") {
		return fmt.Sprintf("'%s' isn't a usable remote name: use letters, numbers, '-' or '_', e.g. origin or upstream", name)
	}
	if _, code := gitCode(root, "check-ref-format", "refs/remotes/"+name+"/x"); code != 0 {
		return fmt.Sprintf("'%s' isn't a usable remote name: use letters, numbers, '-' or '_', e.g. origin or upstream", name)
	}
	return ""
}

// addRemote asks for anything missing, adds the remote, and offers to fetch from it.
func addRemote(root, name, url string, remotes []remoteInfo) int {
	if name == "" {
		// the first remote is almost always called origin, so make that the default
		suggestion := "origin"
		if len(remotes) > 0 {
			suggestion = "upstream"
		}
		answer, got := prompt(fmt.Sprintf("Input a name for the remote, [blank] = %s, or 'q' to quit, and press enter", suggestion))
		fmt.Println()
		answer = strings.TrimSpace(answer)
		if !got || strings.EqualFold(answer, "q") {
			fmt.Println("Quit.")
			return 0
		}
		name = answer
		if name == "" {
			name = suggestion
		}
	}
	if problem := checkRemoteName(root, name, remotes); problem != "" {
		errBlock("Error: " + problem + ". Aborting.")
		return 1
	}
	if url == "" {
		fmt.Println("The URL is the address you'd clone from, e.g. https://github.com/you/project.git or git@github.com:you/project.git")
		answer, got := prompt(fmt.Sprintf("Input the URL for '%s', or 'q' (or blank) to quit, and press enter", name))
		fmt.Println()
		url = strings.TrimSpace(answer)
		if !got || url == "" || strings.EqualFold(url, "q") {
			fmt.Println("Quit.")
			return 0
		}
	}

	req := remoteAddRequest{name: name, url: url}
	say("DarkGray", "Adding the remote: "+displayCommand(req.args()))
	if !runGit(root, req.args()...) {
		errBlock(fmt.Sprintf("Error: Git could not add the remote '%s'. Aborting.", name))
		return 1
	}
	say("Green", fmt.Sprintf("Added the remote '%s' -> %s", name, url))

	// fetching straight away checks the URL works and shows which branches the remote has
	if confirmYes(fmt.Sprintf("Fetch from '%s' now, to check it works and see its branches?", name)) {
		if !runFetch(root, "Fetching", fetchRequest{remote: name}) {
			errBlock(fmt.Sprintf("Error: the fetch from '%s' failed. Check the URL and that you have access.", name))
			fmt.Println("To fix a wrong URL, run:")
			say("Magenta", fmt.Sprintf("git remote set-url %s <the right URL>", name))
			return 1
		}
		say("Green", fmt.Sprintf("Fetched from '%s'.", name))
	}
	fmt.Println("To upload your current branch there, run:")
	say("Magenta", "ezgit push "+name)
	return 0
}

// runRemoteCommand is `ezgit remote [add [name] [url]]`. Returns the exit code.
func runRemoteCommand(args []string) int {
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
