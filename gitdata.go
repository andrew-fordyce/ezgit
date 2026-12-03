package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"os"
)

// fileDelta is the normalized representation of one file changed by a Git
// comparison. It is intentionally independent of a particular table or
// picker, so both diff and log can parse into the same shape.
//
// orig is populated for renames and copies. The display fields remain here for
// now for compatibility with the existing diff workflow; they can move into
// presentation rows in a later, smaller change.
type fileDelta struct {
	code, path, orig string
	ins, del         int
	binary           bool
	date             time.Time

	status, statusColor string
	fileName, dir       string
}

// stats returns just the line counts, for callers that keep fileStats.
func (d fileDelta) stats() fileStats {
	return fileStats{insertions: d.ins, deletions: d.del, binary: d.binary}
}

// parseGitNameStatusZ parses NUL-delimited diff/log name-status output into
// normalized file deltas. Rename and copy records preserve both paths.
func parseGitNameStatusZ(raw string) []fileDelta {
	fields := strings.Split(raw, "\x00")
	var out []fileDelta
	for i := 0; i < len(fields); {
		if fields[i] == "" {
			i++
			continue
		}
		code := fields[i]
		i++
		if i >= len(fields) {
			break
		}
		orig, path := "", fields[i]
		i++
		if strings.HasPrefix(code, "R") || strings.HasPrefix(code, "C") {
			if i >= len(fields) {
				break
			}
			orig, path = path, fields[i]
			i++
		}
		out = append(out, fileDelta{code: code, path: path, orig: orig})
	}
	return out
}

// parseGitNumstatLine parses one tab-delimited numstat record. The path is
// returned exactly as Git wrote it; callers reading newline output resolve
// rename text with resolveGitNumstatPath, while -z paths must stay untouched.
func parseGitNumstatLine(line string) (fileDelta, bool) {
	parts := strings.SplitN(strings.TrimLeft(strings.TrimSuffix(line, "\r"), "\r\n"), "\t", 3)
	if len(parts) != 3 {
		return fileDelta{}, false
	}
	delta := fileDelta{path: parts[2]}
	if parts[0] == "-" || parts[1] == "-" {
		delta.binary = true
	} else {
		delta.ins, _ = strconv.Atoi(parts[0])
		delta.del, _ = strconv.Atoi(parts[1])
	}
	return delta, true
}

// untrackedNumstat measures a new file against an empty one, because untracked files aren't part of
// a normal `git diff`. --no-index exits 1 when the files differ (always, here), so the exit code is
// ignored and only the output matters.
func untrackedNumstat(root, path string) (fileDelta, bool) {
	out, _ := gitCode(root, "diff", "--no-index", "--numstat", "--", "/dev/null", path)
	return parseGitNumstatLine(strings.SplitN(out, "\n", 2)[0])
}

// resolveGitNumstatPath converts Git's human-readable rename forms to the
// final path. Git may use either "old => new" or "dir/{old => new}/file".
func resolveGitNumstatPath(path string) string {
	if i := strings.Index(path, "{"); i >= 0 {
		if j := strings.Index(path[i:], " => "); j >= 0 {
			j += i
			if k := strings.Index(path[j:], "}"); k >= 0 {
				k += j
				return strings.ReplaceAll(path[:i]+path[j+4:k]+path[k+1:], "//", "/")
			}
		}
	}
	if i := strings.Index(path, " => "); i >= 0 {
		return path[i+4:]
	}
	return path
}

// parseGitNumstatZ parses both normal and NUL-delimited numstat output.
func parseGitNumstatZ(raw string) []fileDelta {
	if !strings.Contains(raw, "\x00") {
		var out []fileDelta
		for _, line := range strings.Split(raw, "\n") {
			if delta, ok := parseGitNumstatLine(line); ok {
				delta.path = resolveGitNumstatPath(delta.path)
				out = append(out, delta)
			}
		}
		return out
	}
	fields := strings.Split(raw, "\x00")
	var out []fileDelta
	for i := 0; i < len(fields); {
		if fields[i] == "" {
			i++
			continue
		}
		delta, ok := parseGitNumstatLine(fields[i])
		i++
		if !ok {
			continue
		}
		if delta.path == "" && i+1 < len(fields) {
			delta.orig = fields[i]
			delta.path = fields[i+1]
			i += 2
		}
		out = append(out, delta)
	}
	return out
}

// remoteInifo is one configured Git remote such as origin, a remote can
// have differetn fetch and push URLs, a URL is empty if none is configured
type remoteInfo struct {
	name, fetchURL, pushURL string
}

// parseGitRemotes reads git remote -v output, Git prints each remote twice,
// once per direction, remotes keep the order in which Git lists them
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
		// cut rather than TrimSuffix handles partial clones where git
		// appends a filter after the direction like (fetch) [blob:none]
		if url, _, ok := strings.Cut(rest, " (push)"); ok {
			out[i].fetchURL = url
		} else if url, _, ok := strings.Cut(rest, " (push)"); ok {
			out[i].pushURL = url
		}
	}
	return out
}

// remoteNames returns just the names for when we only need to recognise
// remote tracking refs like origin/main
func remoteNames(remotes []remoteInfo) []string {
	names := make([]string, len(remotes))
	for i, r := range remotes {
		names[i] = r.name
	}
	return names
}

// gitPath is the path information shared by file-oriented Git workflows.
// Git reports the current path in path and, for renames/copies, the previous
// path in orig. Both values use Git's slash-separated path format.
type gitPath struct {
	path, orig string
}

// commitDetailFormat puts NUL between fields and the body last, so a message can contain
// anything (including the "::" that the list format uses).
const commitDetailFormat = "%H%x00%h%x00%P%x00%an%x00%ae%x00%aI%x00%cn%x00%ce%x00%cI%x00%D%x00%s%x00%b"

// person is someone recorded by Git: a commit's author or committer, or a tag's tagger.
type person struct {
	name, email string
	when        time.Time
}

// parseGitTime reads Git's strict ISO 8601 dates (%aI, %cI, :iso-strict). A missing or
// unreadable date gives the zero time.
func parseGitTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}
	}
	return t
}

// commitDetail is everything about one commit, as `show` needs it. commitInfo stays the lighter
// model for lists; summary converts between them.
type commitDetail struct {
	hash, shortHash   string
	parents           []string // full hashes: none for a root commit, two or more for a merge
	author, committer person
	decoration        string // refs pointing here, e.g. "HEAD -> main, origin/main"
	subject, body     string
	files             []fileDelta // compared with the first parent
}

// readCommitDetail loads a commit and the files it changed. revision can be anything Git
// accepts, such as a hash, branch, tag, or "HEAD~2".
func readCommitDetail(root, revision string) (commitDetail, bool) {
	// `log -1` rather than `show`, which would also print a tag's own header for a tag name.
	out, ok := git(root, "log", "-1", "--no-color", "--format="+commitDetailFormat, revision)
	if !ok {
		return commitDetail{}, false
	}
	detail, ok := parseCommitDetail(out)
	if !ok {
		return commitDetail{}, false
	}
	detail.files, ok = commitFiles(root, detail.hash, detail.parents)
	return detail, ok
}

const commitDetailFieldCount = 12

// parseCommitDetail reads one commit written with commitDetailFormat.
func parseCommitDetail(raw string) (commitDetail, bool) {
	p := strings.SplitN(raw, "\x00", commitDetailFieldCount)
	if len(p) < commitDetailFieldCount || strings.TrimSpace(p[0]) == "" {
		return commitDetail{}, false
	}
	return commitDetail{
		hash:       strings.TrimSpace(p[0]),
		shortHash:  p[1],
		parents:    strings.Fields(p[2]),
		author:     person{name: p[3], email: p[4], when: parseGitTime(p[5])},
		committer:  person{name: p[6], email: p[7], when: parseGitTime(p[8])},
		decoration: p[9],
		subject:    p[10],
		body:       strings.TrimRight(p[11], "\r\n"),
	}, true
}

// commitFiles lists the files a commit changed, with line counts. A merge is compared with its
// first parent, which is what was merged into; a root commit is compared with an empty tree.
func commitFiles(root, hash string, parents []string) ([]fileDelta, bool) {
	diffTreeArgs := func(format string) []string {
		args := []string{"diff-tree", "-r", "-M", "--no-commit-id", format, "-z"}
		if len(parents) == 0 {
			return append(args, "--root", hash)
		}
		return append(args, parents[0], hash)
	}
	names, ok := git(root, diffTreeArgs("--name-status")...)
	if !ok {
		return nil, false
	}
	counts, ok := git(root, diffTreeArgs("--numstat")...)
	if !ok {
		return nil, false
	}
	files := parseGitNameStatusZ(names)
	stats := parseGitNumstat(counts)
	for i := range files {
		if s, found := stats[files[i].path]; found {
			files[i].ins, files[i].del, files[i].binary = s.insertions, s.deletions, s.binary
		}
	}
	return files, true
}

// isMerge reports whether the commit has more than one parent.
func (c commitDetail) isMerge() bool { return len(c.parents) > 1 }

// summary converts to the commitInfo used by commit tables and pickers.
func (c commitDetail) summary() commitInfo {
	return commitInfo{
		hash:          c.shortHash,
		date:          c.author.when,
		author:        c.author.name,
		decoration:    c.decoration,
		rawDecoration: c.decoration,
		message:       c.subject,
	}
}

// fileStats contains line-count information returned by Git's numstat output.
// Binary files do not have meaningful line counts, so binary is set instead.
type fileStats struct {
	insertions, deletions int
	binary                bool
}

type fileChange struct {
	gitPath
	code, state string
	untracked   bool
	modified    time.Time
	stats       fileStats
}

// parseGitNumstat returns numstat keyed by normalized path for commands that
// only need a lookup rather than the complete file-delta records.
func parseGitNumstat(raw string) map[string]fileStats {
	stats := map[string]fileStats{}
	for _, delta := range parseGitNumstatZ(raw) {
		stats[delta.path] = delta.stats()
	}
	return stats
}

// branchItem is the shared Git branch/ref model used by branch and switch.
// ref is the name passed back to Git; name is the user-facing local name.
// For a remote branch, ref may be "origin/feature/x" while name is
// "feature/x".
type branchItem struct {
	ref, name, kind string
	date            time.Time
	current         bool
}

// refKind says what sort of name a ref is. The Local and Remote values match branchItem.kind.
type refKind string

const (
	refLocal  refKind = "Local"  // refs/heads/...
	refRemote refKind = "Remote" // refs/remotes/...
	refTag    refKind = "Tag"    // refs/tags/...
	refOther  refKind = "Other"  // anything else, e.g. refs/stash
)

// gitRef is one named pointer into history: a local branch, a remote-tracking branch, or a tag.
type gitRef struct {
	fullName string // e.g. "refs/remotes/origin/main"
	name     string // short form, e.g. "origin/main"
	kind     refKind
	remote   string // remote branches only, e.g. "origin"

	hash    string    // the object the ref points at (a tag object for annotated tags)
	target  string    // the commit it ultimately points at
	date    time.Time // commit date, or the tag date for annotated tags
	subject string    // commit subject, or the tag message's first line

	current  bool         // HEAD is this branch
	symref   string       // set when the ref is an alias, e.g. origin/HEAD -> refs/remotes/origin/main
	tracking trackingInfo // local branches only

	annotated bool   // annotated tags carry their own author and message
	tagger    person // annotated tags only
}

// gitRefFields is the for-each-ref layout read by parseGitRefs, one ref per line with NUL
// between fields. The subject comes last; Git keeps it on one line.
var gitRefFields = []string{
	"%(refname)", "%(refname:short)", "%(objectname)", "%(objecttype)", "%(*objectname)",
	"%(creatordate:iso-strict)", "%(HEAD)", "%(symref)", "%(upstream:short)", "%(upstream:track)",
	"%(taggername)", "%(taggeremail)", "%(taggerdate:iso-strict)", "%(contents:subject)",
}

// gitRefFormat is the --format value for gitRefFields.
var gitRefFormat = strings.Join(gitRefFields, "%00")

// parseGitRefs reads for-each-ref output produced with gitRefFormat.
func parseGitRefs(raw string) []gitRef {
	var refs []gitRef
	for _, line := range strings.Split(raw, "\n") {
		p := strings.SplitN(strings.TrimRight(line, "\r"), "\x00", len(gitRefFields))
		if len(p) < len(gitRefFields) || p[0] == "" {
			continue
		}
		r := gitRef{
			fullName:  p[0],
			name:      p[1],
			hash:      p[2],
			target:    p[2],
			date:      parseGitTime(p[5]),
			current:   p[6] == "*",
			symref:    p[7],
			annotated: p[3] == "tag",
			subject:   p[13],
		}
		// %(*objectname) is the commit an annotated tag points at; empty for everything else.
		if p[4] != "" {
			r.target = p[4]
		}
		switch {
		case strings.HasPrefix(r.fullName, "refs/heads/"):
			r.kind = refLocal
			r.tracking.upstream = p[8]
			r.tracking.ahead, r.tracking.behind, r.tracking.gone = parseUpstreamTrack(p[9])
		case strings.HasPrefix(r.fullName, "refs/remotes/"):
			r.kind = refRemote
			r.remote, _, _ = strings.Cut(strings.TrimPrefix(r.fullName, "refs/remotes/"), "/")
		case strings.HasPrefix(r.fullName, "refs/tags/"):
			r.kind = refTag
		default:
			r.kind = refOther
		}
		if r.annotated {
			r.tagger = person{name: p[10], email: strings.Trim(p[11], "<>"), when: parseGitTime(p[12])}
		}
		refs = append(refs, r)
	}
	return refs
}

// listRefs lists refs matching the given patterns (e.g. "refs/heads", "refs/tags"; none means
// all refs), newest first.
func listRefs(root string, patterns ...string) ([]gitRef, bool) {
	args := append([]string{"for-each-ref", "--sort=-creatordate", "--format=" + gitRefFormat}, patterns...)
	out, ok := git(root, args...)
	if !ok {
		return nil, false
	}
	return parseGitRefs(out), true
}

// listTags lists tags, newest first.
func listTags(root string) ([]gitRef, bool) {
	return listRefs(root, "refs/tags")
}

// branchName is the name without the remote, e.g. "feature/x" for "origin/feature/x".
func (r gitRef) branchName() string {
	if r.kind == refRemote && r.remote != "" {
		return strings.TrimPrefix(r.name, r.remote+"/")
	}
	return r.name
}

// toBranchItem converts a branch ref into the model the branch and switch pickers use.
func (r gitRef) toBranchItem() branchItem {
	return branchItem{ref: r.name, name: r.branchName(), kind: string(r.kind), date: r.date, current: r.current}
}

// parseUpstreamTrack reads for-each-ref's %(upstream:track) text, which looks like
// "[ahead 2, behind 1]", "[behind 3]", "[gone]", or "" when up to date or untracked.
func parseUpstreamTrack(track string) (ahead, behind int, gone bool) {
	track = strings.Trim(strings.TrimSpace(track), "[]")
	for _, part := range strings.Split(track, ",") {
		word, number, _ := strings.Cut(strings.TrimSpace(part), " ")
		n, _ := strconv.Atoi(number)
		switch word {
		case "ahead":
			ahead = n
		case "behind":
			behind = n
		case "gone":
			gone = true
		}
	}
	return ahead, behind, gone
}

// statusRecord is one record from Git's porcelain status output, including
// the original path Git supplies for renames and copies.
type statusRecord struct {
	code, path, orig string
}

// parseGitStatusZ parses NUL-delimited `git status --porcelain=v1 -z` output.
// Keeping this parser separate from table rows lets add, unstage, stash, and
// status all agree on rename and copy handling.
func parseGitStatusZ(raw string) []statusRecord {
	fields := strings.Split(raw, "\x00")
	var out []statusRecord
	for i := 0; i < len(fields); i++ {
		field := fields[i]
		if len(field) < 4 {
			continue
		}
		code, path := field[:2], field[3:]
		orig := ""
		if strings.ContainsAny(code, "RC") && i+1 < len(fields) {
			orig = path
			i++
			path = fields[i]
		}
		if path != "" {
			out = append(out, statusRecord{code: code, path: path, orig: orig})
		}
	}
	return out
}

// shortHash shortens a full commit hash to the 7 characters people usually see. Git itself may use
// more when 7 would be ambiguous, so use this for display, not for naming a commit to git.
func shortHash(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}

// ---------- operations that can stop part-way ----------

// gitOperation names a multi-step Git operation that can stop part-way (usually on a conflict)
// and wait for you to finish it, skip a commit, or cancel it. It is a named string type, so the
// constants below print nicely ("a rebase is in progress") but can't be mixed up with other text.
type gitOperation string

const (
	opNone       gitOperation = ""
	opRebase     gitOperation = "rebase"
	opMerge      gitOperation = "merge"
	opCherryPick gitOperation = "cherry-pick"
	opRevert     gitOperation = "revert"
	opBisect     gitOperation = "bisect"
)

// operationSteps is how to move an operation on once it has stopped. A nil args slice means the
// operation has no such step (a merge can't skip a commit; a bisect has nothing to continue).
type operationSteps struct {
	continueArgs []string // finish (or move on to the next commit) once conflicts are resolved and staged
	abortArgs    []string // cancel everything and go back to how things were before it started
	skipArgs     []string // leave out the commit that stopped and carry on with the rest
	// ezgit's own command for each step, when it has one; otherwise the git command is suggested.
	ezgitContinue, ezgitAbort, ezgitSkip string
}

// operationStepTable lists the steps for every operation. When an ezgit command takes over an
// operation (e.g. `ezgit rebase --continue`), fill in its ezgit commands here and every message
// that gives advice about it updates automatically.
var operationStepTable = map[gitOperation]operationSteps{
	opMerge: {
		// `git merge --continue` opens an editor for the message; committing with --no-edit
		// finishes the merge with the message Git has already prepared.
		continueArgs:  []string{"commit", "--no-edit"},
		abortArgs:     []string{"merge", "--abort"},
		ezgitContinue: "ezgit merge --continue",
		ezgitAbort:    "ezgit merge --abort",
	},
	opRebase: {
		continueArgs:  []string{"rebase", "--continue"},
		abortArgs:     []string{"rebase", "--abort"},
		skipArgs:      []string{"rebase", "--skip"},
		ezgitContinue: "ezgit rebase --continue",
		ezgitAbort:    "ezgit rebase --abort",
		ezgitSkip:     "ezgit rebase --skip",
	},
	opCherryPick: {
		// --no-edit keeps the copied commit's message; otherwise Git opens an editor after a conflict.
		continueArgs:  []string{"cherry-pick", "--no-edit", "--continue"},
		abortArgs:     []string{"cherry-pick", "--abort"},
		skipArgs:      []string{"cherry-pick", "--skip"},
		ezgitContinue: "ezgit cherry-pick --continue",
		ezgitAbort:    "ezgit cherry-pick --abort",
		ezgitSkip:     "ezgit cherry-pick --skip",
	},
	opRevert: {
		// --no-edit keeps the "Revert ..." message Git prepared; otherwise Git opens an editor after a conflict.
		continueArgs: []string{"revert", "--no-edit", "--continue"},
		abortArgs:    []string{"revert", "--abort"},
		skipArgs:     []string{"revert", "--skip"},
	},
	opBisect: {
		abortArgs: []string{"bisect", "reset"},
	},
}

// steps returns how to continue, cancel or skip this operation (all empty for opNone).
func (op gitOperation) steps() operationSteps { return operationStepTable[op] }

// continueHint is the command to suggest for finishing the operation, or "" if there isn't one.
func (s operationSteps) continueHint() string { return stepHint(s.ezgitContinue, s.continueArgs) }

// abortHint is the command to suggest for cancelling the operation, or "" if there isn't one.
func (s operationSteps) abortHint() string { return stepHint(s.ezgitAbort, s.abortArgs) }

// skipHint is the command to suggest for skipping the commit that stopped, or "" if there isn't one.
func (s operationSteps) skipHint() string { return stepHint(s.ezgitSkip, s.skipArgs) }

// stepHint prefers ezgit's own command, falling back to the git command it would run.
func stepHint(ezgitCommand string, args []string) string {
	switch {
	case ezgitCommand != "":
		return ezgitCommand
	case args != nil:
		return displayCommand(args)
	}
	return ""
}

// ---------- rebase todo list ----------

// rebaseTodoItem is one line of an interactive rebase todo list, e.g. "pick abc1234 Fix typo".
// Cherry-picks and reverts of several commits keep a list in the same format (.git/sequencer/todo).
//   - Commit actions (pick, reword, edit, squash, fixup, drop, revert) use hash and subject.
//   - fixup may carry an option: "-C" or "-c" to keep that commit's message.
//   - Other actions (exec, break, label, reset, merge, update-ref) keep their text in arg.
type rebaseTodoItem struct {
	action, option string
	hash, subject  string
	arg            string
}

// rebaseActionNames expands Git's one-letter todo abbreviations.
var rebaseActionNames = map[string]string{
	"p": "pick", "r": "reword", "e": "edit", "s": "squash", "f": "fixup", "d": "drop",
	"x": "exec", "b": "break", "l": "label", "t": "reset", "m": "merge", "u": "update-ref",
}

// rebaseActionTakesCommit reports whether an action is followed by a commit hash.
func rebaseActionTakesCommit(action string) bool {
	switch action {
	case "pick", "reword", "edit", "squash", "fixup", "drop", "revert":
		return true
	}
	return false
}

// parseRebaseTodo reads a todo list, skipping blank lines and # comments.
func parseRebaseTodo(raw string) []rebaseTodoItem {
	var items []rebaseTodoItem
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		action, rest, _ := strings.Cut(line, " ")
		action = strings.ToLower(action)
		if full, ok := rebaseActionNames[action]; ok {
			action = full
		}
		rest = strings.TrimSpace(rest)
		item := rebaseTodoItem{action: action}
		if !rebaseActionTakesCommit(action) {
			item.arg = rest
			items = append(items, item)
			continue
		}
		if action == "fixup" && (strings.HasPrefix(rest, "-C ") || strings.HasPrefix(rest, "-c ")) {
			item.option, rest = rest[:2], strings.TrimSpace(rest[3:])
		}
		item.hash, item.subject, _ = strings.Cut(rest, " ")
		// Git writes "pick <hash> # <subject>" in the lists it saves; the "# " is only decoration.
		item.subject = strings.TrimPrefix(strings.TrimSpace(item.subject), "# ")
		items = append(items, item)
	}
	return items
}

// formatRebaseTodo writes items back in the format Git reads.
func formatRebaseTodo(items []rebaseTodoItem) string {
	var b strings.Builder
	for _, item := range items {
		parts := []string{item.action}
		if rebaseActionTakesCommit(item.action) {
			parts = append(parts, item.option, item.hash, item.subject)
		} else {
			parts = append(parts, item.arg)
		}
		var kept []string
		for _, p := range parts {
			if p != "" {
				kept = append(kept, p)
			}
		}
		b.WriteString(strings.Join(kept, " ") + "\n")
	}
	return b.String()
}

// readyToContinue checks that every conflict has been resolved and staged before an operation is
// allowed to carry on. If not, it lists the files still needing work and returns false.
func readyToContinue(root string, op gitOperation) bool {
	unresolved, ok := unmergedPaths(root)
	if !ok {
		errBlock("Error: could not list the files with conflicts. Aborting.")
		return false
	}
	if len(unresolved) > 0 {
		fmt.Println()
		say("Yellow", "These file(s) still have unresolved conflicts:")
		for _, f := range unresolved {
			fmt.Println(" - " + filepath.FromSlash(f))
		}
		fmt.Println()
		fmt.Println("Fix the conflict markers, stage each file (for example with ezgit add), then run this again.")
		fmt.Println()
		return false
	}

	// staging a file marks it resolved even if markers were left behind, so double-check
	staged, _ := git(root, "diff", "--cached", "--name-only", "-z")
	if leftovers := filesWithConflictMarkers(root, logSplitZ(staged)); len(leftovers) > 0 {
		fmt.Println()
		say("Yellow", "These staged file(s) still contain conflict markers (<<<<<<<, |||||||, =======, >>>>>>>):")
		for _, f := range leftovers {
			fmt.Println(" - " + filepath.FromSlash(f))
		}
		fmt.Println()
		fmt.Println("Remove the markers and stage the files again, then run this again.")
		fmt.Printf("If those lines really are meant to be there, finish the %s yourself with:\n", op)
		say("Magenta", displayCommand(op.steps().continueArgs))
		fmt.Println()
		return false
	}
	return true
}

// filesWithConflictMarkers returns the paths (relative to root) whose contents still contain
// conflict markers such as "<<<<<<<". Files that can't be read are skipped.
func filesWithConflictMarkers(root string, paths []string) []string {
	var found []string
	for _, rel := range paths {
		full := filepath.Join(root, filepath.FromSlash(rel))
		say("DarkGray", "Scanning for conflict markers: "+full)
		if data, err := os.ReadFile(full); err == nil && conflictMarker.Match(data) {
			found = append(found, rel)
		}
	}
	return found
}
