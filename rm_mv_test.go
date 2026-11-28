package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunRmDeletesAndStages(t *testing.T) {
	dir := initTempRepo(t)
	writeRepoFile(t, dir, "old.txt", "old\n")
	writeRepoFile(t, dir, "docs/a.txt", "a\n")
	writeRepoFile(t, dir, "docs/b.txt", "b\n")
	testGit(t, dir, "add", "-A")
	testGit(t, dir, "commit", "-m", "add files")

	code, out := runQuiet(t, "y\n", runRm, "old.txt", "docs")
	if code != 0 || !strings.Contains(out, "Removed 3 file(s)") {
		t.Fatalf("rm = %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "old.txt")); !os.IsNotExist(err) {
		t.Error("old.txt should be deleted from disk")
	}
	if status := testGit(t, dir, "status", "--porcelain=v1"); !strings.Contains(status, "D  old.txt") || !strings.Contains(status, "D  docs/a.txt") {
		t.Errorf("deletions should be staged:\n%s", status)
	}
}

func TestRunRmRefusesUncommittedChangesUnlessForced(t *testing.T) {
	dir := initTempRepo(t)
	writeRepoFile(t, dir, "README.md", "edited\n")

	code, out := runQuiet(t, "y\n", runRm, "README.md")
	if code != 1 || !strings.Contains(out, "ezgit rm --cached README.md") || !strings.Contains(out, "ezgit rm --force README.md") {
		t.Fatalf("rm of an edited file = %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "README.md")); err != nil {
		t.Fatal("a refused rm must leave the file alone")
	}
	// --force needs the word typed out, not just y
	if code, _ := runQuiet(t, "y\n", runRm, "--force", "README.md"); code != 0 || !fileExists(dir, "README.md") {
		t.Fatalf("--force answered y = %d, file should still exist", code)
	}
	if code, out := runQuiet(t, "remove\n", runRm, "README.md", "--force"); code != 0 || fileExists(dir, "README.md") {
		t.Fatalf("--force confirmed = %d\n%s", code, out)
	}
}

func TestRunRmCachedKeepsFileAndOffersGitignore(t *testing.T) {
	dir := initTempRepo(t)
	writeRepoFile(t, dir, "secret.env", "KEY=1\n")
	testGit(t, dir, "add", "secret.env")
	testGit(t, dir, "commit", "-m", "oops")

	code, out := runQuiet(t, "y\ny\n", runRm, "--cached", "secret.env")
	if code != 0 || !strings.Contains(out, "deletes these files from their computers") {
		t.Fatalf("rm --cached = %d\n%s", code, out)
	}
	if !fileExists(dir, "secret.env") {
		t.Fatal("--cached must keep the file on disk")
	}
	if tracked := testGit(t, dir, "ls-files"); strings.Contains(tracked, "secret.env") {
		t.Errorf("secret.env should no longer be tracked:\n%s", tracked)
	}
	ignore, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if !strings.Contains(string(ignore), "/secret.env\n") {
		t.Errorf(".gitignore = %q", ignore)
	}
	if status := testGit(t, dir, "status", "--porcelain=v1"); !strings.Contains(status, "A  .gitignore") || strings.Contains(status, "?? secret.env") {
		t.Errorf("status after rm --cached:\n%s", status)
	}
}

func TestRunRmUntrackedAndLiteralNames(t *testing.T) {
	dir := initTempRepo(t)
	writeRepoFile(t, dir, "notes.txt", "mine\n")
	if code, out := runQuiet(t, "y\n", runRm, "notes.txt"); code != 1 || !strings.Contains(out, "never tracked") {
		t.Fatalf("rm of an untracked file = %d\n%s", code, out)
	}

	// "a[1].txt" as a pattern would also match "a1.txt"; only the named file may go
	writeRepoFile(t, dir, "a[1].txt", "x\n")
	writeRepoFile(t, dir, "a1.txt", "y\n")
	testGit(t, dir, "add", "-A")
	testGit(t, dir, "commit", "-m", "brackets")
	if code, out := runQuiet(t, "y\n", runRm, "a[1].txt"); code != 0 || !fileExists(dir, "a1.txt") || fileExists(dir, "a[1].txt") {
		t.Fatalf("rm of a bracketed name = %d\n%s", code, out)
	}
}

func TestRunMvRenamesAndMoves(t *testing.T) {
	dir := initTempRepo(t)
	writeRepoFile(t, dir, "notes.txt", "notes\n")
	writeRepoFile(t, dir, "docs/keep.txt", "keep\n")
	testGit(t, dir, "add", "-A")
	testGit(t, dir, "commit", "-m", "add files")

	// into an existing folder keeps the name
	if code, out := runQuiet(t, "y\n", runMv, "notes.txt", "docs"); code != 0 || !fileExists(dir, "docs/notes.txt") {
		t.Fatalf("mv into a folder = %d\n%s", code, out)
	}
	// a folder that doesn't exist yet is created
	if code, out := runQuiet(t, "y\n", runMv, "docs/notes.txt", "archive/2024/notes.md"); code != 0 || !fileExists(dir, "archive/2024/notes.md") {
		t.Fatalf("mv into a new folder = %d\n%s", code, out)
	}
	if status := testGit(t, dir, "status", "--porcelain=v1"); !strings.Contains(status, "R  notes.txt -> archive/2024/notes.md") {
		t.Errorf("the rename should be staged:\n%s", status)
	}
	// Git won't overwrite, and ezgit says so before trying
	if code, out := runQuiet(t, "y\n", runMv, "archive/2024/notes.md", "docs/keep.txt"); code != 1 || !strings.Contains(out, "already exists") {
		t.Fatalf("mv onto an existing file = %d\n%s", code, out)
	}
	// answering anything but y changes nothing
	if code, _ := runQuiet(t, "n\n", runMv, "README.md", "READ.md"); code != 0 || !fileExists(dir, "README.md") {
		t.Fatalf("declined mv = %d", code)
	}
}

func TestRunMvUntrackedAndCaseOnly(t *testing.T) {
	dir := initTempRepo(t)
	writeRepoFile(t, dir, "draft.txt", "draft\n")
	if code, out := runQuiet(t, "", runMv, "draft.txt", "final.txt"); code != 1 || !strings.Contains(out, "Just rename it normally") {
		t.Fatalf("mv of an untracked file = %d\n%s", code, out)
	}

	code, out := runQuiet(t, "y\n", runMv, "README.md", "readme.md")
	if code != 0 {
		t.Fatalf("case-only mv = %d\n%s", code, out)
	}
	if tracked := testGit(t, dir, "ls-files"); !strings.Contains(tracked, "readme.md") || strings.Contains(tracked, "README.md") {
		t.Errorf("the index should hold the new capitals:\n%s", tracked)
	}
}

func TestRepoPathFromHere(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	for _, c := range []struct {
		prefix, typed, want string
		ok                  bool
	}{
		{"", "a.txt", "a.txt", true},
		{"docs/", "a.txt", "docs/a.txt", true},
		{"docs/", "../a.txt", "a.txt", true},
		{"docs/", ".", "docs", true},
		{"", "../outside.txt", "", false},
		{"", filepath.Join(root, "sub", "x.txt"), "sub/x.txt", true},
	} {
		got, ok := repoPathFromHere(root, c.prefix, c.typed)
		if got != c.want || ok != c.ok {
			t.Errorf("repoPathFromHere(%q, %q) = %q, %v; want %q, %v", c.prefix, c.typed, got, ok, c.want, c.ok)
		}
	}
	for _, c := range [][3]string{{"", "a.txt", "a.txt"}, {"docs/", "docs/a.txt", "a.txt"}, {"docs/", "src/b.go", "../src/b.go"}} {
		if got := hereRelative(c[0], c[1]); got != c[2] {
			t.Errorf("hereRelative(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func fileExists(root, rel string) bool {
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
	return err == nil
}
