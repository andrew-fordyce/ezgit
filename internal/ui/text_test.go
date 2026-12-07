package ui

import "testing"

func TestTruncate(t *testing.T) {
	tests := []struct {
		name  string
		s     string
		limit int
		want  string
	}{
		{"shorter than the limit", "hello", 10, "hello"},
		{"exactly the limit", "hello", 5, "hello"},
		{"longer than the limit", "hello world", 8, "hello..."},
		{"smallest limit that fits an ellipsis", "hello", 4, "h..."},
		{"limit too small for an ellipsis", "hello", 3, "hel"},
		{"zero limit", "hello", 0, ""},
		{"negative limit", "hello", -1, ""},
		{"accented text that fits is unchanged", "héllo", 5, "héllo"},
		{"accented text is cut by character, not byte", "héllo wörld", 8, "héllo..."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Truncate(tc.s, tc.limit); got != tc.want {
				t.Errorf("Truncate(%q, %d) = %q, want %q", tc.s, tc.limit, got, tc.want)
			}
		})
	}
}

func TestNameStatus(t *testing.T) {
	tests := []struct {
		name      string
		code      string
		wantLabel string
		wantColor string
	}{
		{"added", "A", "Added", "Green"},
		{"modified", "M", "Modified", "Yellow"},
		{"deleted", "D", "Deleted", "Red"},
		{"renamed with similarity score", "R100", "Renamed", "Green"},
		{"copied with similarity score", "C075", "Copied", "Green"},
		{"type changed", "T", "TypeChange", "Yellow"},
		{"unrecognised code", "X", "Changed", "Gray"},
		{"empty code", "", "Changed", "Gray"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			label, color := NameStatus(tc.code)
			if label != tc.wantLabel || color != tc.wantColor {
				t.Errorf("NameStatus(%q) = %q, %q; want %q, %q", tc.code, label, color, tc.wantLabel, tc.wantColor)
			}
		})
	}
}
