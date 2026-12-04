package ui

import (
	"strings"
)

// ---------- small text helpers ----------

// nonEmptyLines splits text into lines and drops blank ones.
func nonEmptyLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimRight(l, "\r"); strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}

// truncate shortens text to at most `limit` characters, ending in "..." (like a table MaxWidth).
func truncate(s string, limit int) string {
	r := []rune(s)
	switch {
	case len(r) <= limit:
		return s
	case limit == 0:
		return ""
	case limit < 4:
		return string(r[:limit])
	}
	return string(r[:limit-3]) + "..."
}

// hasPrefixFold reports whether s starts with prefix, ignoring case (like PowerShell's -like).
func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// nameStatus maps a `git diff --name-status` code (A, M, D, R100, ...) to a label and colour.
// Unlike the two-letter status code, this describes a diff, so colour shows the kind of change.
func nameStatus(code string) (label, color string) {
	if code == "" {
		return "Changed", "Gray"
	}
	switch code[0] {
	case 'A':
		return "Added", "Green"
	case 'M':
		return "Modified", "Yellow"
	case 'D':
		return "Deleted", "Red"
	case 'R':
		return "Renamed", "Green"
	case 'C':
		return "Copied", "Green"
	case 'T':
		return "TypeChange", "Yellow"
	}
	return "Changed", "Gray"
}
