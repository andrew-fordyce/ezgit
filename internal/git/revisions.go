package git

import "strings"

// ---------- is a commit pushed? ----------

// commitPushed checks whether a commit is already on the current branch's upstream. Having no
// upstream is normal and counts as "not pushed". It relies on your last fetch, so a stale remote
// ref can give a false "not pushed". ok is false only if git itself failed.
func commitPushed(root, revision string) (ok, pushed bool, upstream string) {
	upstream = upstreamOf(root, "")
	if upstream == "" {
		return true, false, ""
	}
	// merge-base --is-ancestor communicates its answer through exit status:
	// zero means the revision is reachable from the upstream branch.
	switch _, code := gitCode(root, "merge-base", "--is-ancestor", revision, upstream); code {
	case 0:
		return true, true, upstream
	case 1:
		return true, false, upstream
	}
	return false, false, upstream
}

// commitParents returns a commit's full parent hashes: none for the first
// commit in a repository, one normally, and two or more for a merge.
func commitParents(root, revision string) (parents []string, ok bool) {
	out, ok := git(root, "show", "-s", "--format=%P", revision)
	if !ok {
		return nil, false
	}
	return strings.Fields(out), true
}

// isCommit reports whether rev (a hash, branch, tag, HEAD~2, ...) names a commit. --end-of-options
// stops a rev that starts with "-" from being read as an option.
func isCommit(root, rev string) bool {
	_, ok := git(root, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	return ok
}

// refExists reports whether a ref such as "HEAD", "MERGE_HEAD" or "refs/heads/main" exists.
func refExists(root, ref string) bool {
	_, ok := git(root, "rev-parse", "--verify", "--quiet", ref)
	return ok
}

// hasCommits is false in a brand-new repository (or on an unborn branch), where HEAD names no commit yet.
func hasCommits(root string) bool {
	return refExists(root, "HEAD")
}

