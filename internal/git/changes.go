package git

import (
	"strconv"
	"strings"
	"time"
)

// gitPath is the path information shared by file-oriented Git workflows.
// Git reports the current path in path and, for renames/copies, the previous
// path in orig. Both values use Git's slash-separated path format.
type GitPath struct {
	Path, Orig string
}

// fileStats contains line-count information returned by Git's numstat output.
// Binary files do not have meaningful line counts, so binary is set instead.
type fileStats struct {
	Insertions, Deletions int
	Binary                bool
}

// fileChange is the common working-tree representation used by staging,
// unstaging, and stash workflows. Commands can embed it and add their own
// display or action-specific fields without duplicating this core data.
type FileChange struct {
	GitPath
	Code, State string
	Untracked   bool
	Modified    time.Time
	Stats       fileStats
}

// FileDelta is the normalized representation of one file changed by a Git
// comparison. It is intentionally independent of a particular table or
// picker, so both diff and log can parse into the same shape.
//
// orig is populated for renames and copies. The display fields remain here for
// now for compatibility with the existing diff workflow; they can move into
// presentation rows in a later, smaller change.
type FileDelta struct {
	Code, Path, Orig string
	Ins, Del         int
	Binary           bool
	Date             time.Time

	Status, StatusColor string
	FileName, Dir       string
}

// stats returns just the line counts, for callers that keep fileStats.
func (d FileDelta) stats() fileStats {
	return fileStats{Insertions: d.Ins, Deletions: d.Del, Binary: d.Binary}
}

// parseGitNameStatusZ parses NUL-delimited diff/log name-status output into
// normalized file deltas. Rename and copy records preserve both paths.
func ParseGitNameStatusZ(raw string) []FileDelta {
	fields := strings.Split(raw, "\x00")
	var out []FileDelta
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
		out = append(out, FileDelta{Code: code, Path: path, Orig: orig})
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
func parseGitNumstatLine(line string) (FileDelta, bool) {
	parts := strings.SplitN(strings.TrimLeft(strings.TrimSuffix(line, "\r"), "\r\n"), "\t", 3)
	if len(parts) != 3 {
		return FileDelta{}, false
	}
	delta := FileDelta{Path: parts[2]}
	if parts[0] == "-" || parts[1] == "-" {
		delta.Binary = true
	} else {
		delta.Ins, _ = strconv.Atoi(parts[0])
		delta.Del, _ = strconv.Atoi(parts[1])
	}
	return delta, true
}

// parseGitNumstatZ parses both normal and NUL-delimited numstat output.
func ParseGitNumstatZ(raw string) []FileDelta {
	if !strings.Contains(raw, "\x00") {
		var out []FileDelta
		for _, line := range strings.Split(raw, "\n") {
			if delta, ok := parseGitNumstatLine(line); ok {
				delta.Path = resolveGitNumstatPath(delta.Path)
				out = append(out, delta)
			}
		}
		return out
	}
	fields := strings.Split(raw, "\x00")
	var out []FileDelta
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
		if delta.Path == "" && i+1 < len(fields) {
			delta.Orig = fields[i]
			delta.Path = fields[i+1]
			i += 2
		}
		out = append(out, delta)
	}
	return out
}

// parseGitNumstat returns numstat keyed by normalized path for commands that
// only need a lookup rather than the complete file-delta records.
func ParseGitNumstat(raw string) map[string]fileStats {
	stats := map[string]fileStats{}
	for _, delta := range ParseGitNumstatZ(raw) {
		stats[delta.Path] = delta.stats()
	}
	return stats
}

// untrackedNumstat measures a new file against an empty one, because untracked files aren't part of
// a normal `git diff`. --no-index exits 1 when the files differ (always, here), so the exit code is
// ignored and only the output matters.
func UntrackedNumstat(root, path string) (FileDelta, bool) {
	out, _ := GitCode(root, "diff", "--no-index", "--numstat", "--", "/dev/null", path)
	return parseGitNumstatLine(strings.SplitN(out, "\n", 2)[0])
}
