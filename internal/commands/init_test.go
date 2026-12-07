package commands

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNearestExistingDir(t *testing.T) {
	base := t.TempDir()
	sub := filepath.Join(base, "sub")
	file := filepath.Join(base, "notes.txt")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		path string
		want string
	}{
		{"existing folder", sub, sub},
		{"folder to be created", filepath.Join(sub, "new"), sub},
		{"several levels to be created", filepath.Join(base, "a", "b", "c"), base},
		{"a file isn't a folder", file, base},
		{"below a file", filepath.Join(file, "x"), base},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := nearestExistingDir(tc.path); got != tc.want {
				t.Errorf("nearestExistingDir(%q) = %q, want %q", tc.path, got, tc.want)
			}
		})
	}
}

func TestSamePath(t *testing.T) {
	tests := []struct {
		name string
		a, b string
		want bool
	}{
		{"slashes don't matter", filepath.FromSlash("work/repo"), "work/repo", true},
		{"tidied before comparing", "work/repo/", "work/./tmp/../repo", true},
		{"different folders", "work/repo", "work/repo2", false},
		// Windows ignores the case of folder names
		{"different case", "work/Repo", "work/repo", runtime.GOOS == "windows"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := samePath(tc.a, tc.b); got != tc.want {
				t.Errorf("samePath(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}
