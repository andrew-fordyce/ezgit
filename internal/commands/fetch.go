// fetch.go - `ezgit fetch`: downloads new commits, branches and tags from a remote without changing
// any of your own branches, then shows what arrived and how your branch now compares.
//
// It also holds the fetch primitives every other command uses (fetchRequest, runFetch), so that
// "fetch before doing X" is built and displayed the same way everywhere.
package commands

import (
	"ezgit/internal/git"
	"ezgit/internal/ui"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// ---------- building and running a fetch ----------

// fetchRequest describes one `git fetch`. The zero value is a plain `git fetch`, which fetches the
// current branch's upstream remote (or origin).
type fetchRequest struct {
	remote   string   // which remote to fetch; ignored when all is true
	refspecs []string // optional branches to fetch from remote, e.g. "main"
	all      bool     // --all: fetch every remote
	prune    bool     // --prune: delete remote-tracking branches that no longer exist on the remote
	tags     bool     // --tags: fetch every tag, not only tags pointing into fetched history
	quiet    bool     // --quiet: hide Git's progress output
}

// args turns the request into git arguments. Options come before the remote name, which Git
// requires (anything after the remote is treated as a refspec).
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
	// --all and a remote name can't be combined, so --all wins.
	if !f.all && f.remote != "" {
		args = append(args, f.remote)
		args = append(args, f.refspecs...)
	}
	return args
}

// runFetch prints what is about to run (prefixed with why), then runs it with Git's own messages
// visible. It returns whether the fetch succeeded; each caller decides whether a failure is fatal.
func runFetch(root, purpose string, f fetchRequest) bool {
	args := f.args()
	ui.Say("DarkGray", purpose+": "+ui.DisplayCommand(args))
	return git.RunGit(root, args...)
}

// chooseFetchRemote picks the remote for a fetch with no remote named: the remote your branch
// tracks, otherwise the default remote (origin, or the only remote). It returns "" when neither
// exists, meaning the caller should fetch every remote.
func chooseFetchRemote(remotes []git.RemoteInfo, upstreamRemote string) string {
	names := git.RemoteNames(remotes)
	if upstreamRemote != "" && slices.Contains(names, upstreamRemote) {
		return upstreamRemote
	}
	// pickDefaultRemote guesses "origin" even when it doesn't exist, so double-check it.
	if guess := git.PickDefaultRemote(remotes); slices.Contains(names, guess) {
		return guess
	}
	return ""
}

// ---------- what changed ----------

// refChangeKind says what a fetch did to one remote branch or tag.
type refChangeKind string

const (
	refAdded   refChangeKind = "New"
	refUpdated refChangeKind = "Updated"
	refForced  refChangeKind = "Rewritten" // force-pushed: some old commits are no longer on it
	refDeleted refChangeKind = "Deleted"
)

// refChange is one ref that differs between two snapshots.
type refChange struct {
	kind    refChangeKind
	ref     git.GitRef // the ref after the fetch (before it, for deletions)
	oldHash string // empty for new refs
	added   int    // commits now on the ref that weren't before
	removed int    // commits that were on the ref but no longer are (forced updates only)
}

// snapshotRefs records the remote-tracking branches and tags, keyed by full name. Symbolic refs
// such as origin/HEAD are skipped because they only mirror another branch.
func snapshotRefs(root string) (map[string]git.GitRef, bool) {
	refs, ok := git.ListRefs(root, "refs/remotes", "refs/tags")
	if !ok {
		return nil, false
	}
	snap := map[string]git.GitRef{}
	for _, r := range refs {
		if r.Symref == "" {
			snap[r.FullName] = r
		}
	}
	return snap, true
}

// diffRefSnapshots lists refs that were added, moved, or deleted between two snapshots, sorted by
// name. Moved refs are reported as refUpdated; countRefChange later decides whether they were forced.
func diffRefSnapshots(before, after map[string]git.GitRef) []refChange {
	var changes []refChange
	for name, now := range after {
		old, existed := before[name]
		switch {
		case !existed:
			changes = append(changes, refChange{kind: refAdded, ref: now})
		case old.Hash != now.Hash:
			changes = append(changes, refChange{kind: refUpdated, ref: now, oldHash: old.Hash})
		}
	}
	for name, old := range before {
		if _, still := after[name]; !still {
			changes = append(changes, refChange{kind: refDeleted, ref: old, oldHash: old.Hash})
		}
	}
	// Map iteration order is random in Go, so sort for a stable, readable table.
	sort.Slice(changes, func(i, j int) bool {
		a, b := changes[i].ref, changes[j].ref
		if a.Kind != b.Kind {
			return a.Kind == git.RefRemote // branches before tags
		}
		return a.Name < b.Name
	})
	return changes
}

// countRefChange fills in how many commits an updated branch gained and lost. Losing commits means
// the branch was force-pushed (rewritten), which is worth warning about. Tags are left alone:
// commit counts mean little for them.
func countRefChange(root string, c *refChange) {
	if c.kind != refUpdated || c.ref.Kind != git.RefRemote {
		return
	}
	// old...new with --left-right counts commits only on the old tip (removed) and only on the
	// new tip (added). The old commits are still stored locally, so this works after the fetch.
	out, ok := git.Git(root, "rev-list", "--left-right", "--count", c.oldHash+"..."+c.ref.Target)
	if !ok {
		return
	}
	if removed, added, ok := git.ParseLeftRightCounts(out); ok {
		c.removed, c.added = removed, added
		if removed > 0 {
			c.kind = refForced
		}
	}
}

// refChangeRows turns changes into table rows: change, name, commits, latest subject.
func refChangeRows(changes []refChange) [][]ui.Cell {
	rows := make([][]ui.Cell, 0, len(changes))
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
		if c.ref.Kind == git.RefTag {
			label += " tag"
		} else {
			label += " branch"
		}
		subject := c.ref.Subject
		if c.kind == refDeleted {
			subject = ""
		}
		rows = append(rows, []ui.Cell{
			{Text: label, Color: color},
			{Text: c.ref.Name},
			{Text: commits},
			{Text: ui.Truncate(subject, 60), Color: "DarkGray"},
		})
	}
	return rows
}

// ---------- after the fetch ----------

// currentBranchTracking reads the checked-out branch's upstream comparison from for-each-ref,
// which (unlike readTracking) can also say the upstream branch was deleted ("gone").
func currentBranchTracking(root string) (branch string, t git.TrackingInfo) {
	branch = git.CheckedOutBranch(root)
	if branch == "" {
		return "", git.TrackingInfo{}
	}
	refs, _ := git.ListRefs(root, "refs/heads/"+branch)
	for _, r := range refs {
		// the pattern also matches branches *under* this name (main/x), so check exactly
		if r.FullName == "refs/heads/"+branch {
			return branch, r.Tracking
		}
	}
	return branch, git.TrackingInfo{}
}

// reportTrackingAfterFetch explains how the current branch compares with its freshly fetched
// upstream and suggests the next ezgit command.
func reportTrackingAfterFetch(root string) {
	branch, t := currentBranchTracking(root)
	fmt.Println()
	switch {
	case branch == "":
		ui.Say("DarkGray", "You are not on a branch (detached HEAD), so there is no upstream to compare with.")
	case !t.HasUpstream():
		ui.Say("Yellow", fmt.Sprintf("Branch '%s' is not tracking a remote branch, so there is nothing to compare.", branch))
		fmt.Println("When you're ready to share it, publish it (this also sets its upstream) with:")
		ui.Say("Magenta", "ezgit push")
	case t.Gone:
		ui.Say("Yellow", fmt.Sprintf("Branch '%s' tracks '%s', which no longer exists on the remote.", branch, t.Upstream))
		fmt.Println("It was probably merged and deleted. To tidy up merged branches, run:")
		ui.Say("Magenta", "ezgit prune")
	case t.Ahead == 0 && t.Behind == 0:
		ui.Say("Green", fmt.Sprintf("Branch '%s' is up to date with %s.", branch, t.Upstream))
	case t.Behind == 0:
		fmt.Printf("Branch '%s' is %d commit(s) ahead of %s. When you're ready to share them, run:\n", branch, t.Ahead, t.Upstream)
		ui.Say("Magenta", "ezgit push")
	case t.Ahead == 0:
		ui.Say("Yellow", fmt.Sprintf("Branch '%s' is %d commit(s) behind %s. To bring them into your branch, run:", branch, t.Behind, t.Upstream))
		ui.Say("Magenta", "ezgit pull")
	default:
		ui.Say("Yellow", fmt.Sprintf("Branch '%s' has diverged from %s (%d ahead, %d behind).", branch, t.Upstream, t.Ahead, t.Behind))
		fmt.Println("Both sides have new commits. To combine them, run:")
		ui.Say("Magenta", "ezgit pull")
	}
}

// ---------- the command ----------

// runFetchCommand fetches one remote (or all of them), then reports what changed and how the
// current branch compares with its upstream. It never changes local branches or files.
func RunFetchCommand(args []string) int {
	fs, o := flagsFor("fetch", "[remote] [branch...]")
	all := fs.Bool("all", false, "fetch from every remote")
	prune := fs.Bool("prune", false, "also delete remote-tracking branches that were deleted on the remote")
	tags := fs.Bool("tags", false, "fetch every tag from the remote")
	// -1 allows any number of positional arguments (a remote, then branches).
	pos, code, ok := parseFlagsPos(fs, args, -1)
	if !ok {
		return code
	}
	if *all && len(pos) > 0 {
		return usageError(*o, "--all fetches every remote, so it can't be combined with a remote name")
	}

	root := preflight()
	showTip(*o, "Fetching downloads new commits, branches and tags from a remote, but never changes your own branches or files.\n"+
		"This command fetches, lists what arrived, and tells you whether your branch is now behind.")

	remotes, ok := git.ListRemotes(root)
	if !ok {
		ui.ErrBlock("Error: could not list the configured remotes. Aborting.")
		return 1
	}
	if len(remotes) == 0 {
		ui.ErrBlock("Error: this repository has no remotes, so there is nowhere to fetch from.")
		fmt.Println("To connect it to a repository on a server, run:")
		ui.Say("Magenta", "git remote add origin <repository-url>")
		fmt.Println()
		return 1
	}

	req := fetchRequest{all: *all, prune: *prune, tags: *tags}
	if len(pos) > 0 {
		req.remote, req.refspecs = pos[0], pos[1:]
		if !slices.Contains(git.RemoteNames(remotes), req.remote) {
			ui.ErrBlock(fmt.Sprintf("Error: there is no remote called '%s'. Configured remotes: %s.",
				req.remote, strings.Join(git.RemoteNames(remotes), ", ")))
			return 1
		}
	} else if len(args) == 0 {
		_, tracking := currentBranchTracking(root)
		suggested := chooseFetchRemote(remotes, tracking.Remote())
		var selectedAll bool
		var quit bool
		req.remote, selectedAll, quit, ok = chooseRemoteInteractively(remotes, suggested, "fetch from", true)
		if !ok {
			if quit {
				fmt.Println("Quit.")
				return 0
			}
			return 1
		}
		req.all = selectedAll
		option, got := ui.Prompt("Input 'p' to prune deleted remote branches, 't' to fetch all tags, 'b' for both, blank for neither, or 'q' to quit, and press enter")
		if !got || strings.EqualFold(strings.TrimSpace(option), "q") {
			fmt.Println("Quit.")
			return 0
		}
		switch strings.ToLower(strings.TrimSpace(option)) {
		case "":
		case "p":
			req.prune = true
		case "t":
			req.tags = true
		case "b":
			req.prune, req.tags = true, true
		default:
			ui.ErrBlock(fmt.Sprintf("Error: Invalid fetch option '%s'. Aborting.", option))
			return 1
		}
	} else if !req.all {
		_, tracking := currentBranchTracking(root)
		req.remote = chooseFetchRemote(remotes, tracking.Remote())
		req.all = req.remote == ""
	}

	before, ok := snapshotRefs(root)
	if !ok {
		ui.ErrBlock("Error: could not read the current remote branches. Aborting.")
		return 1
	}
	target := "every remote"
	if !req.all {
		target = req.remote
	}
	fmt.Println()
	if !runFetch(root, "Fetching from "+target, req) {
		ui.ErrBlock("Error: the fetch failed. Check your network connection and access to the remote, then try again.")
		return 1
	}
	after, ok := snapshotRefs(root)
	if !ok {
		ui.ErrBlock("Error: the fetch worked, but the updated remote branches could not be read.")
		return 1
	}

	changes := diffRefSnapshots(before, after)
	if len(changes) == 0 {
		fmt.Println()
		ui.Say("Green", "Nothing new: your copy of "+target+" was already up to date.")
	} else {
		for i := range changes {
			countRefChange(root, &changes[i])
		}
		ui.Table(fmt.Sprintf("What changed on %s (%d)", target, len(changes)),
			[]string{"Change", "Name", "Commits", "Latest commit"}, refChangeRows(changes), false)
		for _, c := range changes {
			if c.kind == refForced {
				fmt.Println()
				ui.Say("Yellow", "Some branches were rewritten (force-pushed). If you have work based on them, check before merging.")
				break
			}
		}
		if !req.prune {
			ui.Say("DarkGray", "Tip: add --prune to also remove branches that were deleted on the remote.")
		}
	}

	reportTrackingAfterFetch(root)
	fmt.Println()
	return 0
}
