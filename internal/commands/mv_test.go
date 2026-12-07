package commands

import (
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSameFileOnDisk(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.txt")
	b := filepath.Join(dir, "b.txt")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, []byte("same text\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Windows and macOS ignore case in file names; Linux doesn't
	caseInsensitive := runtime.GOOS == "windows" || runtime.GOOS == "darwin"
	tests := []struct {
		name string
		a, b string
		want bool
	}{
		{"same path", a, a, true},
		{"same contents, different files", a, b, false},
		{"missing file", a, filepath.Join(dir, "missing.txt"), false},
		{"names differing only in case", a, filepath.Join(dir, "A.txt"), caseInsensitive},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameFileOnDisk(tc.a, tc.b); got != tc.want {
				t.Errorf("sameFileOnDisk(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestRepoPathFromHere(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	tests := []struct {
		name   string
		prefix string
		typed  string
		want   string
		wantOK bool
	}{
		{"file at the root", "", "a.txt", "a.txt", true},
		{"file in the current folder", "docs/", "a.txt", "docs/a.txt", true},
		{"OS separators", "", filepath.FromSlash("docs/a.txt"), "docs/a.txt", true},
		{"surrounding spaces", "docs/", "  a.txt  ", "docs/a.txt", true},
		{"up from the current folder", "docs/", "../a.txt", "a.txt", true},
		{"the root from a folder", "docs/", "..", ".", true},
		{"name starting with dots", "", "..hidden", "..hidden", true},
		{"above the root", "", "../a.txt", "", false},
		{"above the root from a folder", "docs/", "../../a.txt", "", false},
		{"absolute path inside", "docs/", filepath.Join(root, "src", "b.go"), "src/b.go", true},
		{"absolute path outside", "", filepath.Join(base, "other.txt"), "", false},
		{"folder whose name starts like the root's", "", filepath.Join(base, "repo2", "c.go"), "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := repoPathFromHere(root, tc.prefix, tc.typed)
			if got != tc.want || ok != tc.wantOK {
				t.Errorf("repoPathFromHere(%q, %q) = %q, %v, want %q, %v",
					tc.prefix, tc.typed, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

// On Windows, a path like `\docs\a.txt` is rooted on the current drive but, unlike `C:\docs\a.txt`,
// has no drive letter, so filepath.IsAbs calls it relative. Other platforms have no such path shape.
func TestRepoPathFromHereRootedNoVolume(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("rooted-but-no-volume paths only arise on Windows")
	}
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	// strip the drive letter, e.g. "C:\Users\...\repo\src\b.go" -> "\Users\...\repo\src\b.go": still
	// rooted, but with no drive letter, same as if it had been typed that way.
	noVolume := func(full string) string { return strings.TrimPrefix(full, filepath.VolumeName(full)) }
	tests := []struct {
		name   string
		prefix string
		typed  string
		want   string
		wantOK bool
	}{
		{"backslash-rooted, no drive letter", "docs/", noVolume(filepath.Join(root, "src", "b.go")), "src/b.go", true},
		{"forward-slash-rooted, no drive letter", "docs/", filepath.ToSlash(noVolume(filepath.Join(root, "src", "b.go"))), "src/b.go", true},
		{"rooted path above the root", "", noVolume(filepath.Join(base, "other.txt")), "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := repoPathFromHere(root, tc.prefix, tc.typed)
			if got != tc.want || ok != tc.wantOK {
				t.Errorf("repoPathFromHere(%q, %q) = %q, %v, want %q, %v",
					tc.prefix, tc.typed, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestHereRelative(t *testing.T) {
	tests := []struct {
		name     string
		prefix   string
		repoPath string
		want     string
	}{
		{"at the root", "", "docs/a.txt", "docs/a.txt"},
		{"in the same folder", "docs/", "docs/a.txt", "a.txt"},
		{"in another folder", "docs/", "src/b.go", "../src/b.go"},
		{"two levels down", "docs/api/", "README.md", "../../README.md"},
		{"the current folder itself", "docs/", "docs", "."},
		{"the root from a folder", "docs/", ".", ".."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// filepath.Rel only cleans its result from Go 1.26, so before that (CI uses 1.22)
			// the root from a folder comes back as "../.", which names the same folder
			if got := hereRelative(tc.prefix, tc.repoPath); path.Clean(got) != tc.want {
				t.Errorf("hereRelative(%q, %q) = %q, want %q", tc.prefix, tc.repoPath, got, tc.want)
			}
		})
	}
}
