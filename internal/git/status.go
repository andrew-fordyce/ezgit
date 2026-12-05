package git

import (
	"strings"
)

// entry is one record from Git's porcelain status output.
// code contains Git's two status columns; path is the current path.
type entry struct {
	code string
	path string
}

// statusRecord is one record from Git's porcelain status output, including
// the original path Git supplies for renames and copies.
type statusRecord struct {
	code, path, orig string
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
