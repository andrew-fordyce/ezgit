// gitinfo.go - questions about the repository that several commands ask: which remote to suggest,
// what the trunk branch is, whether a commit is already pushed, and the "recent commits" table.
package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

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
		if ref, ok := git(root, "symbolic-ref", "--quiet", "refs/remotes/"+remote+"/HEAD"); ok {
			if m := remoteHeadRef.FindStringSubmatch(strings.TrimSpace(ref)); m != nil {
				if branch := strings.TrimSpace(m[1]); branch != "" {
					return trunkInfo{ok: true, name: branch, remoteName: remote + "/" + branch}
				}
			}
		}
	}
	for _, remote := range remotes {
		for _, c := range candidates {
			if _, ok := git(root, "show-ref", "--verify", "--quiet", "refs/remotes/"+remote+"/"+c); ok {
				return trunkInfo{ok: true, name: c, remoteName: remote + "/" + c}
			}
		}
	}
	// A local-only repository has no remote ref to prefer.
	for _, c := range candidates {
		if _, ok := git(root, "show-ref", "--verify", "--quiet", "refs/heads/"+c); ok {
			return trunkInfo{ok: true, name: c, remoteName: c}
		}
	}
	return trunkInfo{err: "No trunk branch was found. Checked remote HEADs and main, master, develop, and trunk."}
}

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

// ---------- commit log format ----------

// Every commit list (recent commits, log mode, graphs, file history) asks Git
// for this one layout so that parseLogLines can read all of them. The fields
// are hash::date::author::decoration::subject; the subject comes last so it
// may itself contain "::".
const (
	commitLogFormat   = "%h::%ad::%an::%d::%s"
	commitLogDateArg  = "--date=format:%Y-%m-%d %H:%M:%S"
	commitLogDateEcho = "--date=format:'%Y-%m-%d %H:%M:%S'" // commitLogDateArg as shown to the user
)

// commitLogArgs returns the `git log` options that produce commitLogFormat
// output. Callers add their own limits, ranges, and paths around them.
func commitLogArgs() []string {
	return []string{"--format=" + commitLogFormat, commitLogDateArg, "--decorate=short"}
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

// ---------- recent commits ----------

var (
	logLine       = regexp.MustCompile(`^(.*?)([a-f0-9]{4,40})::(.*)$`)
	decorationCap = regexp.MustCompile(`^\s*\(|\)$`)
)

// logDateLayout is how ezgit asks git to write dates (--date=format:%Y-%m-%d %H:%M:%S and
// %(committerdate:format:...)), in Go's layout notation.
const logDateLayout = "2006-01-02 15:04:05"

// noDate stands in for a missing or unreadable date; it sorts after every real date in a newest-first
// list.
var noDate = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)

// parseLogDate reads a date written in logDateLayout, or returns noDate when it can't, so a row with a
// malformed date is still shown instead of being dropped.
func parseLogDate(s string) time.Time {
	t, err := time.Parse(logDateLayout, strings.TrimSpace(s))
	if err != nil {
		return noDate
	}
	return t
}

// dedupeDecoration drops 'origin/x' from a ref list when a local 'x' is on the same commit, so the
// table doesn't show the same branch name twice.
func dedupeDecoration(raw string, remotes []string) string {
	if raw == "" || len(remotes) == 0 {
		return raw
	}
	var refs []string
	for _, r := range regexp.MustCompile(`,\s*`).Split(raw, -1) {
		if r != "" {
			refs = append(refs, r)
		}
	}
	isRemote := func(name string) (string, bool) {
		for _, rn := range remotes {
			if hasPrefixFold(name, rn+"/") {
				return rn, true
			}
		}
		return "", false
	}

	local := map[string]bool{}
	// Record local branch names first; remote copies can then be removed in one pass.
	for _, r := range refs {
		if hasPrefixFold(r, "tag: ") {
			continue
		}
		name := r
		if hasPrefixFold(name, "HEAD -> ") {
			name = name[len("HEAD -> "):]
		}
		if _, remote := isRemote(name); !remote {
			local[strings.ToLower(name)] = true
		}
	}

	var kept []string
	for _, r := range refs {
		drop := false
		if !hasPrefixFold(r, "tag: ") {
			if rn, remote := isRemote(r); remote && local[strings.ToLower(r[len(rn)+1:])] {
				drop = true
			}
		}
		if !drop {
			kept = append(kept, r)
		}
	}
	return strings.Join(kept, ", ")
}

// parseLogLines reads lines in the shared log format "hash::date::author::decoration::subject".
func parseLogLines(lines []string, remotes []string) []commitInfo {
	var commits []commitInfo
	for _, line := range lines {
		m := logLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		parts := strings.SplitN(m[3], "::", 4)
		// Keep malformed dates displayable instead of discarding an otherwise useful commit.
		c := commitInfo{hash: m[2], date: parseLogDate(parts[0])}
		if len(parts) > 1 {
			c.author = strings.TrimSpace(parts[1])
		}
		if len(parts) > 2 {
			c.rawDecoration = decorationCap.ReplaceAllString(strings.TrimSpace(parts[2]), "")
		}
		c.decoration = dedupeDecoration(c.rawDecoration, remotes)
		if len(parts) > 3 {
			c.message = strings.TrimSpace(parts[3])
		}
		commits = append(commits, c)
	}
	return commits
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

// recentCommits lists recent commits, optionally limited to a revision range or to commits that
// touched given paths, and prints them as a table when a title is given. An empty repository is
// not an error: it returns no commits. ok is false only if git failed (an error is printed).
func recentCommits(root string, count int, title, revRange string, paths []string) (commits []commitInfo, ok bool) {
	if !hasCommits(root) {
		return nil, true
	}
	remoteList, _ := listRemotes(root)
	remotes := remoteNames(remoteList)

	args := append([]string{"log", "-n", strconv.Itoa(count)}, commitLogArgs()...)
	if revRange != "" {
		// split on spaces so a caller can pass several revisions, e.g. "HEAD --not --remotes=origin";
		// Git never allows spaces in branch or tag names, so this can't split a name in two
		args = append(args, strings.Fields(revRange)...)
	}
	if len(paths) > 0 {
		args = append(args, "--")
		args = append(args, paths...)
	}

	echo := fmt.Sprintf("git log -n %d --format=%s %s --decorate=short", count, commitLogFormat, commitLogDateEcho)
	if revRange != "" {
		echo += " " + revRange
	}
	if len(paths) > 0 {
		var shown []string
		for _, p := range paths[:min(3, len(paths))] {
			shown = append(shown, `"`+p+`"`)
		}
		more := ""
		if len(paths) > 3 {
			more = fmt.Sprintf(" ... (+%d more)", len(paths)-3)
		}
		echo += " -- " + strings.Join(shown, " ") + more
	}
	say("DarkGray", "Retrieving recent commits: "+echo)

	out, gitOK := git(root, args...)
	if !gitOK {
		fmt.Println()
		say("Red", "Error: could not retrieve recent commits. Aborting.")
		fmt.Println()
		return nil, false
	}
	commits = parseLogLines(nonEmptyLines(out), remotes)

	if title != "" && len(commits) > 0 {
		// Decorations are coloured by where the commit is referenced; the displayed
		// decoration has already been simplified by parseLogLines.
		say("Gray", title)
		rows := make([][]cell, len(commits))
		for i, c := range commits {
			raw := strings.ToLower(c.rawDecoration)
			color := "Gray"
			switch {
			case strings.Contains(raw, "head ->") && strings.Contains(raw, "origin/"):
				color = "Green"
			case strings.Contains(raw, "head ->"):
				color = "Cyan"
			case strings.Contains(raw, "origin/"):
				color = "Blue"
			}
			rows[i] = []cell{
				{c.hash, ""},
				{c.date.Format(logDateLayout), "DarkGray"},
				{truncate(c.message, 50), ""},
				{c.decoration, color},
			}
		}
		table("", []string{"Hash", "Date", "Message", "Status"}, rows, true)
	}
	return commits, true
}
