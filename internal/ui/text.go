package ui

// ---------- small text helpers ----------

// // nonEmptyLines splits text into lines and drops blank ones.
// func nonEmptyLines(s string) []string {
// 	var out []string
// 	for _, l := range strings.Split(s, "\n") {
// 		if l = strings.TrimRight(l, "\r"); strings.TrimSpace(l) != "" {
// 			out = append(out, l)
// 		}
// 	}
// 	return out
// }

// Truncate shortens text to at most `limit` characters, ending in "..." (like a table MaxWidth).
// Limits below 4 leave no room for "...", so the text is just cut; 0 or less gives "".
func Truncate(s string, limit int) string {
	r := []rune(s)
	switch {
	case len(r) <= limit:
		return s
	case limit <= 0:
		return ""
	case limit < 4:
		return string(r[:limit])
	}
	return string(r[:limit-3]) + "..."
}

// nameStatus maps a `git diff --name-status` code (A, M, D, R100, ...) to a label and colour.
// Unlike the two-letter status code, this describes a diff, so colour shows the kind of change.
func NameStatus(code string) (label, color string) {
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
