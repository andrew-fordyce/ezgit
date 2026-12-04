package main

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// branchItem is the shared Git branch/ref model used by branch and switch.
// ref is the name passed back to Git; name is the user-facing local name.
// For a remote branch, ref may be "origin/feature/x" while name is
// "feature/x".
type branchItem struct {
	ref, name, kind string
	date           time.Time
	current        bool
}

// latestBranchDate returns the newest commit date in a branch list.
func latestBranchDate(branches []branchItem) time.Time {
	var latest time.Time
	for _, branch := range branches {
		if branch.date.After(latest) {
			latest = branch.date
		}
	}
	return latest
}

// sortBranchItems orders branches newest-first while keeping equal dates
// stable, matching the ordering used by both branch and switch.
func sortBranchItems(branches []branchItem) {
	sort.SliceStable(branches, func(i, j int) bool {
		return branches[i].date.After(branches[j].date)
	})
}

// entry is one record from Git's porcelain status output.
// code contains Git's two status columns; path is the current path.
type entry struct {
	code string
	path string
}

// gitPath is the path information shared by file-oriented Git workflows.
// Git reports the current path in path and, for renames/copies, the previous
// path in orig. Both values use Git's slash-separated path format.
type gitPath struct {
	path, orig string
}

// fileStats contains line-count information returned by Git's numstat output.
// Binary files do not have meaningful line counts, so binary is set instead.
type fileStats struct {
	insertions, deletions int
	binary                bool
}

// fileChange is the common working-tree representation used by staging,
// unstaging, and stash workflows. Commands can embed it and add their own
// display or action-specific fields without duplicating this core data.
type fileChange struct {
	gitPath
	code, state string
	untracked   bool
	modified    time.Time
	stats       fileStats
}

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

// parseGitNumstat returns numstat keyed by normalized path for commands that
// only need a lookup rather than the complete file-delta records.
func parseGitNumstat(raw string) map[string]fileStats {
	stats := map[string]fileStats{}
	for _, delta := range parseGitNumstatZ(raw) {
		stats[delta.path] = delta.stats()
	}
	return stats
}

// untrackedNumstat measures a new file against an empty one, because untracked files aren't part of
// a normal `git diff`. --no-index exits 1 when the files differ (always, here), so the exit code is
// ignored and only the output matters.
func untrackedNumstat(root, path string) (fileDelta, bool) {
	out, _ := gitCode(root, "diff", "--no-index", "--numstat", "--", "/dev/null", path)
	return parseGitNumstatLine(strings.SplitN(out, "\n", 2)[0])
}

// commitInfo contains the Git data needed by commit pickers and tables.
// decoration is the cleaned display form; rawDecoration preserves all refs
// for colouring and other presentation decisions.
type commitInfo struct {
	hash          string
	date          time.Time
	author        string
	decoration    string
	rawDecoration string
	message       string
}

// shortHash shortens a full commit hash to the 7 characters people usually see. Git itself may use
// more when 7 would be ambiguous, so use this for display, not for naming a commit to git.
func shortHash(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}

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

// ---------- git status parsing ----------

// parseStatus reads `git status --porcelain=v1 -z` output: NUL-separated "XY path" records. A
// rename or copy is followed by an extra field holding the original path, which we skip.
func parseStatus(raw string) []entry {
	var fields []string
	for _, f := range strings.Split(raw, "\x00") {
		if f != "" {
			fields = append(fields, f)
		}
	}
	var out []entry
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) < 4 {
			continue
		}
		code, p := f[:2], f[3:]
		if strings.ContainsAny(code, "RC") && i+1 < len(fields) {
			i++
		}
		out = append(out, entry{code, p})
	}
	return out
}

// readStatus runs `git status --porcelain=v1 -z` and parses it: every file with uncommitted
// changes (staged, unstaged or untracked). ok is false when git could not read the status.
func readStatus(root string) (entries []entry, ok bool) {
	raw, ok := git(root, "status", "--porcelain=v1", "-z")
	if !ok {
		return nil, false
	}
	return parseStatus(raw), true
}
