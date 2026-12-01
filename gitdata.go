package main

import (
	"strconv"
	"strings"
	"time"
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
