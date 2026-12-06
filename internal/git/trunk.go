// gitinfo.go - questions about the repository that several commands ask: which remote to suggest,
// what the trunk branch is, whether a commit is already pushed, and the "recent commits" table.
package git

import (
	"regexp"
	"strings"
)

// ---------- trunk branch ----------

type trunkInfo struct {
	ok         bool
	name       string // bare branch name, e.g. "main"
	remoteName string // "origin/main", or just "main" when there is no remote
	err        string // why no trunk was found
}

var remoteHeadRef = regexp.MustCompile(`^refs/remotes/[^/]+/(.+)$`)

// resolveTrunk finds the repository's conventional trunk branch. It trusts a remote's advertised
// HEAD first, then looks for main, master, develop or trunk (remote copies before local ones). It
// reports failure rather than inventing a target.
func resolveTrunk(root string) trunkInfo {
	candidates := []string{"main", "master", "develop", "trunk"}

	listed, ok := listRemotes(root)
	if !ok {
		return trunkInfo{err: "Could not list configured Git remotes."}
	}
	var remotes []string // 'origin' first, then the rest in order
	for _, r := range remoteNames(listed) {
		if strings.EqualFold(r, "origin") {
			remotes = append([]string{r}, remotes...)
		} else {
			remotes = append(remotes, r)
		}
	}

	// a remote's symbolic HEAD is the authoritative default branch, including unusual names
	for _, remote := range remotes {
		if ref, ok := Git(root, "symbolic-ref", "--quiet", "refs/remotes/"+remote+"/HEAD"); ok {
			if m := remoteHeadRef.FindStringSubmatch(strings.TrimSpace(ref)); m != nil {
				if branch := strings.TrimSpace(m[1]); branch != "" {
					return trunkInfo{ok: true, name: branch, remoteName: remote + "/" + branch}
				}
			}
		}
	}
	for _, remote := range remotes {
		for _, c := range candidates {
			if _, ok := Git(root, "show-ref", "--verify", "--quiet", "refs/remotes/"+remote+"/"+c); ok {
				return trunkInfo{ok: true, name: c, remoteName: remote + "/" + c}
			}
		}
	}
	// A local-only repository has no remote ref to prefer.
	for _, c := range candidates {
		if _, ok := Git(root, "show-ref", "--verify", "--quiet", "refs/heads/"+c); ok {
			return trunkInfo{ok: true, name: c, remoteName: c}
		}
	}
	return trunkInfo{err: "No trunk branch was found. Checked remote HEADs and main, master, develop, and trunk."}
}
