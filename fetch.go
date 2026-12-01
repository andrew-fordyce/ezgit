// fetch.go - `ezgit fetch`: download new commits, branches and tags without touching your branches.
package main

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// fetchRequest describes one `git fetch`. The zero value is a plain `git fetch`, which fetches
// the current branch's upstream remote (or origin).
type fetchRequest struct {
	remote   string   // which remote to fetch; ignored when all is true
	refspecs []string // optional branches to fetch from remote, e.g. "main"
	all      bool     // --all: fetch every remote
	prune    bool     // --prune: delete remote-tracking branches that no longer exist on the remote
	tags     bool     // --tags: fetch every tag, not only those pointing into fetched history
	quiet    bool     // --quiet: hide Git's progress output
}

// refChangeKind says what a fetch did to one remote branch or tag.
type refChangeKind string

const (
	refAdded   refChangeKind = "New"
	refUpdated refChangeKind = "Updated"
	refForced  refChangeKind = "Rewritten"
	refDeleted refChangeKind = "Deleted"
)

// refChange is one ref that differs between two snapshots.
type refChange struct {
	kind    refChangeKind
	ref     gitRef // the ref after the fetch (before it, for deletions)
	oldHash string // empty for new refs
	added   int
	removed int
}

// args turns the request into git arguments. Options come before the remote name, because
// anything after the remote is treated as a refspec.
func (f fetchRequest) args() []string {
	args := []string{"fetch"}
	if f.all {
		args = append(args, "--all")
	}
	if f.prune {
		args = append(args, "--prune")
	}
	if f.tags {
		args = append(args, "--tags")
	}
	if f.quiet {
		args = append(args, "--quiet")
	}
	// --all and a remote name can't be combined, so --all wins
	if !f.all && f.remote != "" {
		args = append(args, f.remote)
		args = append(args, f.refspecs...)
	}
	return args
}

// snapshotRefs records the remote-tracking branches and tags, keyed by full name. Symbolic refs
// such as origin/HEAD are skipped because they only mirror another branch.
func snapshotRefs(root string) (map[string]gitRef, bool) {
	refs, ok := listRefs(root, "refs/remotes", "refs/tags")
	if !ok {
		return nil, false
	}
	snap := map[string]gitRef{}
	for _, r := range refs {
		if r.symref == "" {
			snap[r.fullName] = r
		}
	}
	return snap, true
}

// diffRefSnapshots lists refs that were added, moved or deleted between two snapshots, sorted.
func diffRefSnapshots(before, after map[string]gitRef) []refChange {
	var changes []refChange
	for name, now := range after {
		old, existed := before[name]
		switch {
		case !existed:
			changes = append(changes, refChange{kind: refAdded, ref: now})
		case old.hash != now.hash:
			changes = append(changes, refChange{kind: refUpdated, ref: now, oldHash: old.hash})
		}
	}
	for name, old := range before {
		if _, still := after[name]; !still {
			changes = append(changes, refChange{kind: refDeleted, ref: old, oldHash: old.hash})
		}
	}
	// map iteration order is random in Go, so sort for a stable table
	sort.Slice(changes, func(i, j int) bool {
		a, b := changes[i].ref, changes[j].ref
		if a.kind != b.kind {
			return a.kind == refRemote // branches before tags
		}
		return a.name < b.name
	})
	return changes
}

// countRefChange fills in how many commits an updated branch gained and lost. Losing commits means
// the branch was force-pushed (rewritten), which is worth warning about. Tags are left alone:
// commit counts mean little for them.
func countRefChange(root string, c *refChange) {
	if c.kind != refUpdated || c.ref.kind != refRemote {
		return
	}
	// old...new with --left-right counts commits only on the old tip (removed) and only on the
	// new tip (added). The old commits are still stored locally, so this works after the fetch.
	out, ok := git(root, "rev-list", "--left-right", "--count", c.oldHash+"..."+c.ref.target)
	if !ok {
		return
	}
	if removed, added, ok := parseLeftRightCounts(out); ok {
		c.removed, c.added = removed, added
		if removed > 0 {
			c.kind = refForced
		}
	}
}

// refChangeRows turns changes into table rows: change, name, commits, latest subject.
func refChangeRows(changes []refChange) [][]cell {
	rows := make([][]cell, 0, len(changes))
	for _, c := range changes {
		label, color := string(c.kind), "Gray"
		commits := ""
		switch c.kind {
		case refAdded:
			color = "Green"
		case refUpdated:
			color = "Yellow"
			if c.added > 0 {
				commits = fmt.Sprintf("+%d", c.added)
			}
		case refForced:
			color = "Magenta"
			commits = fmt.Sprintf("+%d / -%d", c.added, c.removed)
		case refDeleted:
			color = "Red"
		}
		if c.ref.kind == refTag {
			label += " tag"
		} else {
			label += " branch"
		}
		subject := c.ref.subject
		if c.kind == refDeleted {
			subject = ""
		}
		rows = append(rows, []cell{
			{text: label, color: color},
			{text: c.ref.name},
			{text: commits},
			{text: truncate(subject, 60), color: "DarkGray"},
		})
	}
	return rows
}

// runFetch prints what is about to run (prefixed with why), then runs it with git's own output
// visible. It returns whether the fetch succeeded; each caller decides if a failure is fatal.
func runFetch(root, purpose string, f fetchRequest) bool {
	args := f.args()
	say("DarkGray", purpose+": "+displayCommand(args))
	return runGit(root, args...)
}

func runFetchCommand(args []string) int {
	fs, o := flagsFor("fetch", "[remote] [branch...]")
	all := fs.Bool("all", false, "fetch from every remote")
	prune := fs.Bool("prune", false, "also delete remote-tracking branches that were deleted on the remote")
	tags := fs.Bool("tags", false, "fetch every tag from the remote")
	// -1 allows any number of positional arguments (a remote, then branches)
	pos, code, ok := parseFlagsPos(fs, args, -1)
	if !ok {
		return code
	}
	if *all && len(pos) > 0 {
		return usageError("--all fetches every remote, so it can't be combined with a remote name")
	}

	root := preflight()
	showTip(*o, "Fetching downloads new commits, branches and tags from a remote, but never changes your own branches or files.\n"+
		"This command fetches, lists what arrived, and tells you whether your branch is now behind.")

	remotes, ok := listRemotes(root)
	if !ok {
		errBlock("Error: could not list the configured remotes. Aborting.")
		return 1
	}
	if len(remotes) == 0 {
		errBlock("Error: this repository has no remotes, so there is nowhere to fetch from.")
		fmt.Println("To connect it to a repository on a server, run:")
		say("Magenta", "git remote add origin <repository-url>")
		fmt.Println()
		return 1
	}

	req := fetchRequest{all: *all, prune: *prune, tags: *tags}
	if len(pos) > 0 {
		req.remote, req.refspecs = pos[0], pos[1:]
		if !slices.Contains(remoteNames(remotes), req.remote) {
			errBlock(fmt.Sprintf("Error: there is no remote called '%s'. Configured remotes: %s.",
				req.remote, strings.Join(remoteNames(remotes), ", ")))
			return 1
		}
	} else if !req.all {
		// fall back to the default for now
		req.remote = chooseFetchRemote(remotes, "")
		req.all = req.remote == ""
	}

	before, ok := snapshotRefs(root)
	if !ok {
		errBlock("Error: could not read the current remote branches. Aborting.")
		return 1
	}
	target := "every remote"
	if !req.all {
		target = req.remote
	}
	fmt.Println()
	if !runFetch(root, "Fetching from "+target, req) {
		errBlock("Error: the fetch failed. Check your network connection and access to the remote, then try again.")
		return 1
	}
	after, ok := snapshotRefs(root)
	if !ok {
		errBlock("Error: the fetch worked, but the updated remote branches could not be read.")
		return 1
	}

	changes := diffRefSnapshots(before, after)
	if len(changes) == 0 {
		fmt.Println()
		say("Green", "Nothing new: your copy of "+target+" was already up to date.")
	} else {
		for i := range changes {
			countRefChange(root, &changes[i])
		}
		table(fmt.Sprintf("What changed on %s (%d)", target, len(changes)),
			[]string{"Change", "Name", "Commits", "Latest commit"}, refChangeRows(changes), false)
		for _, c := range changes {
			if c.kind == refForced {
				fmt.Println()
				say("Yellow", "Some branches were rewritten (force-pushed). If you have work based on them, check before merging.")
				break
			}
		}
		if !req.prune {
			say("DarkGray", "Tip: add --prune to also remove branches that were deleted on the remote.")
		}
	}
	fmt.Println()
	return 0
}

// chooseFetchRemote picks the remote for a fetch with no remote named: the remote your branch
// tracks, otherwise the default remote (origin, or the only remote). It returns "" when neither
// exists, meaning the caller should fetch every remote.
func chooseFetchRemote(remotes []remoteInfo, upstreamRemote string) string {
	names := remoteNames(remotes)
	if upstreamRemote != "" && slices.Contains(names, upstreamRemote) {
		return upstreamRemote
	}
	// pickDefaultRemote guesses "origin" even when it doesn't exist, so double-check it
	if guess := pickDefaultRemote(remotes); slices.Contains(names, guess) {
		return guess
	}
	return ""
}
