package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// chdirTempDir moves into a fresh empty folder (not a repository) for the test, and back afterwards.
func chdirTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })
	return dir
}

func TestRunInitCreatesRepoOnMainAndRemindsAboutIdentity(t *testing.T) {
	isolateGlobalConfig(t) // no name, email or init.defaultBranch
	dir := chdirTempDir(t)

	code, out := runQuiet(t, "", runInitCommand, "my project")
	if code != 0 || checkedOutBranch(filepath.Join(dir, "my project")) != "main" {
		t.Fatalf("init = %d\n%s", code, out)
	}
	if !strings.Contains(out, "ezgit config user.name") || !strings.Contains(out, "cd 'my project'") {
		t.Fatalf("expected the identity reminder and a quoted cd:\n%s", out)
	}
	// running it again finds the repository already there
	if code, out = runQuiet(t, "", runInitCommand, "-b", "trunk", "my project"); code != 0 || !strings.Contains(out, "already a Git repository") {
		t.Fatalf("second init = %d\n%s", code, out)
	}
}

func TestRunInitInsideAnotherRepoAsksFirst(t *testing.T) {
	dir := initTempRepo(t)
	isolateGlobalConfig(t)

	if code, out := runQuiet(t, "q\n", runInitCommand, "inner"); code != 0 || !strings.Contains(out, "inside another Git repository") {
		t.Fatalf("nested init = %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "inner", ".git")); err == nil {
		t.Fatal("answering q should not have created the inner repository")
	}
	if code, out := runQuiet(t, "y\n", runInitCommand, "-b", "trunk", "inner"); code != 0 || checkedOutBranch(filepath.Join(dir, "inner")) != "trunk" {
		t.Fatalf("nested init after y = %d\n%s", code, out)
	}
}

func TestRunCloneCopiesARepoAndRefusesAFullFolder(t *testing.T) {
	src := initTempRepo(t)
	testGit(t, src, "branch", "feature")
	isolateGlobalConfig(t)
	dir := chdirTempDir(t)

	code, out := runQuiet(t, "", runCloneCommand, src, "copy")
	if code != 0 || readFile(t, filepath.Join(dir, "copy"), "README.md") == "" {
		t.Fatalf("clone = %d\n%s", code, out)
	}
	if !strings.Contains(out, "You're on the branch 'main'") || !strings.Contains(out, "origin/feature") {
		t.Fatalf("expected the branch summary:\n%s", out)
	}
	if code, out = runQuiet(t, "", runCloneCommand, src, "copy"); code != 1 || !strings.Contains(out, "isn't empty") {
		t.Fatalf("clone into a full folder = %d\n%s", code, out)
	}
}

func TestCloneFolderName(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/you/proj.git": "proj",
		"https://github.com/you/proj/":    "proj",
		"git@github.com:you/proj.git":     "proj",
		`C:\code\proj`:                    "proj",
		"../proj/.git":                    "proj",
	} {
		if got := cloneFolderName(url); got != want {
			t.Errorf("cloneFolderName(%q) = %q, want %q", url, got, want)
		}
	}
}
