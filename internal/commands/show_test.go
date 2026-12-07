package commands

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRepoRelativePaths(t *testing.T) {
	// relative paths are read from the current folder, so use it as the repository root
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(filepath.Dir(root), "x.go")
	sibling := filepath.Join(filepath.Dir(root), filepath.Base(root)+"2", "x.go")
	tests := []struct {
		name string
		path string
		want string
	}{
		{"relative path", filepath.FromSlash("dir/a.go"), "dir/a.go"},
		{"dots are tidied", filepath.FromSlash("./dir/../b.go"), "b.go"},
		{"absolute path inside", filepath.Join(root, "dir", "a.go"), "dir/a.go"},
		{"the root itself", root, "."},
		{"name starting with dots", "..hidden", "..hidden"},
		{"relative path outside", filepath.FromSlash("../x.go"), filepath.FromSlash("../x.go")},
		{"the parent folder", "..", ".."},
		{"absolute path outside", outside, outside},
		{"folder whose name starts like the root's", sibling, sibling},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := repoRelativePaths(root, []string{tc.path})
			if !slices.Equal(got, []string{tc.want}) {
				t.Errorf("repoRelativePaths(%q, %q) = %q, want [%q]", root, tc.path, got, tc.want)
			}
		})
	}
}
