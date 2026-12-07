package commands

import (
	"ezgit/internal/git"
	"ezgit/internal/ui"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestStashTruncate(t *testing.T) {
	tests := []struct {
		name  string
		value string
		width int
		want  string
	}{
		{"shorter is unchanged", "abc", 5, "abc"},
		{"exact width is unchanged", "abcde", 5, "abcde"},
		{"longer ends in an ellipsis", "abcdefgh", 6, "abc..."},
		{"width 4 keeps one character", "abcdef", 4, "a..."},
		{"under 4 is cut without an ellipsis", "abcdef", 3, "abc"},
		{"zero width", "abc", 0, ""},
		{"counts characters, not bytes", "héllo", 5, "héllo"},
		{"cuts between characters", "日本語のテキスト", 6, "日本語..."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := stashTruncate(tt.value, tt.width); got != tt.want {
				t.Errorf("stashTruncate(%q, %d) = %q, want %q", tt.value, tt.width, got, tt.want)
			}
		})
	}
}

func TestStashPushArgs(t *testing.T) {
	tests := []struct {
		name    string
		include bool
		keep    bool
		message string
		paths   []string
		want    []string
	}{
		{"nothing extra", false, false, "", nil, []string{"stash", "push"}},
		{"blank message is left out", false, false, "  ", nil, []string{"stash", "push"}},
		{"options before the message", true, true, "wip: login", nil, []string{"stash", "push", "-u", "--keep-index", "-m", "wip: login"}},
		// known bug (README, To do > Bugs): no --literal-pathspecs yet, so this changes when it's fixed
		{"paths after --", false, false, "wip", []string{"a.txt", "b.txt"}, []string{"stash", "push", "-m", "wip", "--", "a.txt", "b.txt"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stashPushArgs(tt.include, tt.keep, tt.message, tt.paths)
			if !slices.Equal(got, tt.want) {
				t.Errorf("stashPushArgs(%v, %v, %q, %q) = %q, want %q", tt.include, tt.keep, tt.message, tt.paths, got, tt.want)
			}
		})
	}
}

func TestBuildStashPushArgs(t *testing.T) {
	// the interactive flow always passes a message (includeEmpty) and puts -m first
	// known bug (README, To do > Bugs): no --literal-pathspecs yet, so these change when it's fixed
	tests := []struct {
		name         string
		message      string
		includeEmpty bool
		messageFirst bool
		want         []string
	}{
		{"message first", "wip", false, true, []string{"stash", "push", "-m", "wip", "-u", "--", "a.txt"}},
		{"empty message kept when asked", "", true, true, []string{"stash", "push", "-m", "", "-u", "--", "a.txt"}},
		{"empty message dropped otherwise", "", false, true, []string{"stash", "push", "-u", "--", "a.txt"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildStashPushArgs(true, false, tt.message, []string{"a.txt"}, tt.includeEmpty, tt.messageFirst)
			if !slices.Equal(got, tt.want) {
				t.Errorf("buildStashPushArgs(true, false, %q, [a.txt], %v, %v) = %q, want %q",
					tt.message, tt.includeEmpty, tt.messageFirst, got, tt.want)
			}
		})
	}
}

func TestStashChangeRows(t *testing.T) {
	newest := time.Date(2024, 5, 1, 14, 30, 45, 0, time.UTC)
	sameMinute := newest.Add(-20 * time.Second)
	hourBefore := newest.Add(-time.Hour)
	tests := []struct {
		name    string
		changes []workChange
		want    [][]ui.Cell
	}{
		{
			name: "newest minute is highlighted",
			changes: []workChange{
				{GitPath: git.GitPath{Path: "src/app/main.go"}, State: " M", Modified: newest},
				{GitPath: git.GitPath{Path: "README.md"}, State: "M ", Modified: sameMinute},
				{GitPath: git.GitPath{Path: "notes.txt"}, State: "??", Modified: hourBefore},
			},
			want: [][]ui.Cell{
				{{"2024-05-01 14:30", "Cyan"}, {"Modified", "Yellow"}, {"main.go", ""}, {filepath.FromSlash("src/app"), ""}},
				{{"2024-05-01 14:30", "Cyan"}, {"Staged", "Green"}, {"README.md", ""}, {".", ""}},
				{{"2024-05-01 13:30", "DarkGray"}, {"Untracked", "Green"}, {"notes.txt", ""}, {".", ""}},
			},
		},
		{
			name: "deleted file has no time",
			changes: []workChange{
				{GitPath: git.GitPath{Path: "old.txt"}, State: " D"},
			},
			want: [][]ui.Cell{
				{{"", "DarkGray"}, {"Deleted", "Red"}, {"old.txt", ""}, {".", ""}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := stashChangeRows(tt.changes); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("stashChangeRows() = %v, want %v", got, tt.want)
			}
		})
	}
}
