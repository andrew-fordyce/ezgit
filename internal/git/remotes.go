package git

import (
	"strings"
	"fmt"
	"strconv"

// remoteInfo is one configured Git remote, such as "origin". A remote can
// have different fetch and push URLs; a URL is empty if none is configured.
type remoteInfo struct {
	name, fetchURL, pushURL string
}

// parseGitRemotes reads `git remote -v` output. Git prints each remote twice,
// once per direction, e.g. "origin<TAB>https://host/repo.git (fetch)".
// Remotes keep the order Git lists them in.
func parseGitRemotes(raw string) []remoteInfo {
	var out []remoteInfo
	index := map[string]int{}
	for _, line := range strings.Split(raw, "\n") {
		name, rest, _ := strings.Cut(strings.TrimRight(line, "\r"), "\t")
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		i, seen := index[name]
		if !seen {
			i = len(out)
			index[name] = i
			out = append(out, remoteInfo{name: name})
		}
		// Cut (rather than TrimSuffix) also handles partial clones, where Git
		// appends a filter after the direction, e.g. "(fetch) [blob:none]".
		if url, _, ok := strings.Cut(rest, " (fetch)"); ok {
			out[i].fetchURL = url
		} else if url, _, ok := strings.Cut(rest, " (push)"); ok {
			out[i].pushURL = url
		}
	}
	return out
}

// remoteNames returns just the names, for code that only needs to recognise
// remote-tracking refs such as "origin/main".
func remoteNames(remotes []remoteInfo) []string {
	names := make([]string, len(remotes))
	for i, r := range remotes {
		names[i] = r.name
	}
	return names
}

// ---------- remotes ----------

// listRemotes reads the configured remotes and their URLs. An empty list is
// normal for a repository that has never been pushed; ok is false only when
// Git could not list the remotes at all.
func listRemotes(root string) (remotes []remoteInfo, ok bool) {
	out, ok := git(root, "remote", "-v")
	if !ok {
		return nil, false
	}
	return parseGitRemotes(out), true
}

// pickDefaultRemote is the best-guess remote to suggest for a push: 'origin'
// if it exists, else the only remote if there's exactly one, else 'origin' as
// a last-resort guess.
func pickDefaultRemote(remotes []remoteInfo) string {
	for _, r := range remotes {
		if strings.EqualFold(r.name, "origin") {
			return r.name
		}
	}
	if len(remotes) == 1 {
		return remotes[0].name
	}
	// With several remotes there is no reliable preference, so use Git's
	// conventional name as the most useful suggestion.
	return "origin"
}

// defaultRemote lists the remotes and picks the default one. ok is false when
// git couldn't list the remotes at all.
func defaultRemote(root string) (name string, ok bool) {
	remotes, ok := listRemotes(root)
	if !ok {
		return "", false
	}
	return pickDefaultRemote(remotes), true
}

// chooseRemoteInteractively shows the configured remotes and returns the selected one. When
// allowAll is true, 'a' and a blank answer with no suggested remote select every remote.
// quit distinguishes a deliberate quit or end-of-input from invalid input.
// to do: move this workflow to commands/ui after their exported apis are in place
func chooseRemoteInteractively(remotes []remoteInfo, suggested, action string, allowAll bool) (name string, all, quit, ok bool) {
	rows := make([][]cell, len(remotes))
	defaultID := 0
	for i, remote := range remotes {
		fetchURL, pushURL := remote.fetchURL, remote.pushURL
		if fetchURL == "" {
			fetchURL = "-"
		}
		if pushURL == "" {
			pushURL = "-"
		}
		rows[i] = []cell{{remote.name, ""}, {fetchURL, "DarkGray"}, {pushURL, "DarkGray"}}
		if strings.EqualFold(remote.name, suggested) {
			defaultID = i + 1
		}
	}
	table("Configured remotes:", []string{"Remote", "Fetch URL", "Push URL"}, rows, true)
	if allowAll {
		say("DarkGray", "Switches: input 'a' to fetch from all remotes")
	}

	promptText := "Input the ID of the remote to " + action
	if defaultID > 0 {
		promptText += fmt.Sprintf(", [blank] = default: %d", defaultID)
	} else if allowAll {
		promptText += ", [blank] = all remotes"
	}
	promptText += ", or 'q' to quit, and press enter"
	answer, got := prompt(promptText)
	if !got || strings.EqualFold(strings.TrimSpace(answer), "q") {
		return "", false, true, false
	}
	answer = strings.TrimSpace(answer)
	if answer == "" {
		if defaultID > 0 {
			return remotes[defaultID-1].name, false, false, true
		}
		if allowAll {
			return "", true, false, true
		}
		return "", false, true, false
	}
	if allowAll && strings.EqualFold(answer, "a") {
		return "", true, false, true
	}
	id, err := strconv.Atoi(answer)
	if err != nil || id < 1 || id > len(remotes) {
		errBlock(fmt.Sprintf("Error: Invalid remote ID '%s'. Aborting.", answer))
		return "", false, false, false
	}
	return remotes[id-1].name, false, false, true
}
