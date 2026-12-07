package commands

import (
	"slices"
	"testing"
)

func TestUnstageFileArgs(t *testing.T) {
	// known bug (README, To do > Bugs): no --literal-pathspecs yet, so these change when it's fixed
	tests := []struct {
		name  string
		head  bool
		paths []string
		want  []string
	}{
		{"restores the index from HEAD", true, []string{"a.txt"}, []string{"restore", "--staged", "--", "a.txt"}},
		{"rename unstages both paths", true, []string{"new.txt", "old.txt"}, []string{"restore", "--staged", "--", "new.txt", "old.txt"}},
		{"no commits yet", false, []string{"a.txt"}, []string{"rm", "--cached", "--quiet", "--", "a.txt"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := unstageFileArgs(tt.head, tt.paths); !slices.Equal(got, tt.want) {
				t.Errorf("unstageFileArgs(%v, %q) = %q, want %q", tt.head, tt.paths, got, tt.want)
			}
		})
	}
}
