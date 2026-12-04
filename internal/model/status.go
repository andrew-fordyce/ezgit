package model

import (
	"fmt"
	"strings"
	"time"
	"path/filepath"
	"runtime"
)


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

// describe maps a two-character status code to a human label and a display colour.
func describe(code string) (label, color string) {
	switch code {
	case "M ":
		return "Staged", "Green"
	case "A ":
		return "Added", "Green"
	case "R ":
		return "Renamed", "Green"
	case "C ":
		return "Copied", "Green"
	case "T ":
		return "TypeChange", "Green"
	case "??":
		return "Untracked", "Green"
	case " M":
		return "Modified", "Yellow"
	case " T":
		return "TypeChange", "Yellow"
	case "MM":
		return "Modified*", "Yellow"
	case "AM":
		return "Added*", "Yellow"
	case "RM":
		return "Renamed*", "Yellow"
	case "CM":
		return "Copied*", "Yellow"
	case "TM":
		return "TypeChange*", "Yellow"
	case "D ", " D", "MD", "AD", "RD", "CD", "TD":
		return "Deleted", "Red"
	case "UU", "AA", "DD", "UA", "AU", "UD", "DU":
		return "CONFLICT", "Magenta"
	case "!!":
		return "Ignored", "Gray"
	}
	return "Changed", "Gray"
}

func elapsed(t time.Time) string {
	d := time.Since(t)
	switch {
	case d.Minutes() < 1:
		return "just now"
	case d.Hours() < 1:
		return fmt.Sprintf("%d minute(s) ago", int(d.Minutes()))
	case d.Hours() < 24:
		return fmt.Sprintf("%d hour(s) ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d day(s) ago", int(d.Hours()/24))
}

// norm makes two paths comparable: git prints forward slashes even on Windows, and Windows
// paths are case-insensitive.
func norm(p string) string {
	p = strings.TrimRight(filepath.ToSlash(p), "/")
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}
