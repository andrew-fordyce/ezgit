package commands

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCloneFolderName(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want string
	}{
		{"https URL", "https://github.com/you/proj.git", "proj"},
		{"without .git", "https://github.com/you/proj", "proj"},
		{"trailing slash", "https://github.com/you/proj.git/", "proj"},
		{"surrounding spaces", "  https://github.com/you/proj  ", "proj"},
		{"ssh style", "git@github.com:you/proj.git", "proj"},
		{"ssh style without a folder", "git@example.com:proj.git", "proj"},
		{"Windows path", `C:\code\proj`, "proj"},
		{"Windows path with a trailing backslash", `C:\code\proj.git\`, "proj"},
		{"path to a .git folder", "/home/ann/proj/.git", "proj"},
		{"empty", "", ""},
		{"only .git", ".git", ""},
		{"only a slash", "/", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := cloneFolderName(tc.url); got != tc.want {
				t.Errorf("cloneFolderName(%q) = %q, want %q", tc.url, got, tc.want)
			}
		})
	}
}

func TestCloneArgs(t *testing.T) {
	url := "https://github.com/you/proj.git"
	tests := []struct {
		name   string
		folder string
		branch string
		want   []string
	}{
		{"default branch", "proj", "", []string{"clone", "--", url, "proj"}},
		{"chosen branch", "my folder", "develop", []string{"clone", "-b", "develop", "--", url, "my folder"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := cloneArgs(url, tc.folder, tc.branch); !slices.Equal(got, tc.want) {
				t.Errorf("cloneArgs(%q, %q, %q) = %q, want %q", url, tc.folder, tc.branch, got, tc.want)
			}
		})
	}
}

func TestFolderInTheWay(t *testing.T) {
	base := t.TempDir()
	empty := filepath.Join(base, "empty")
	full := filepath.Join(base, "full")
	file := filepath.Join(base, "file.txt")
	for _, dir := range []string{empty, full} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(full, ".gitkeep"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		abs  string
		want string
	}{
		{"doesn't exist yet", filepath.Join(base, "missing"), ""},
		{"empty folder", empty, ""},
		{"folder with files in it", full, "the folder " + full + " already exists and isn't empty"},
		{"a file", file, file + " is a file"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := folderInTheWay(tc.abs); got != tc.want {
				t.Errorf("folderInTheWay(%q) = %q, want %q", tc.abs, got, tc.want)
			}
		})
	}
}
