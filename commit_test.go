package main

import (
	"strings"
	"testing"
)

func TestRunCommit_AmendAndFixupConflict(t *testing.T) {
	var code int
	captureOutput(t, func() {
		code = runCommit([]string{"--amend", "--fixup", "--no-tip"})
	})
	if code != 2 {
		t.Fatalf("runCommit() = %d, want usage exit 2", code)
	}
}

func TestRunCommit_CreatesCommitFromStagedFile(t *testing.T) {
	dir := initTempRepo(t)
	writeRepoFile(t, dir, "new.txt", "hello\n")
	if _, ok := git(dir, "add", "new.txt"); !ok {
		t.Fatal("git add failed")
	}

	setMockStdin(t, "Test commit\n")
	var code int
	out := captureOutput(t, func() {
		code = runCommit([]string{"--no-tip"})
	})

	if code != 0 {
		t.Fatalf("runCommit() = %d, want 0\n%s", code, out)
	}
	subject, ok := git(dir, "log", "-1", "--format=%s")
	if !ok || strings.TrimSpace(subject) != "Test commit" {
		t.Fatalf("latest commit subject = %q, want %q", strings.TrimSpace(subject), "Test commit")
	}
	if !strings.Contains(out, "Commit made locally") {
		t.Errorf("missing commit success message in output:\n%s", out)
	}
}

func TestRunCommit_AddFirstCommitsOnlyThePickedFile(t *testing.T) {
	dir := initTempRepo(t)
	writeRepoFile(t, dir, "a.txt", "picked\n")
	writeRepoFile(t, dir, "b.txt", "left alone\n")

	// -am is split into -a and -m; the add table lists a.txt as ID 1
	setMockStdin(t, "1\n")
	var code int
	out := captureOutput(t, func() {
		code = runCommit([]string{"--no-tip", "-am", "Add a"})
	})
	if code != 0 {
		t.Fatalf("runCommit(-am) = %d, want 0\n%s", code, out)
	}
	files, _ := git(dir, "show", "--name-only", "--format=%s", "HEAD")
	if got := strings.Fields(files); len(got) != 3 || got[0] != "Add" || got[2] != "a.txt" {
		t.Fatalf("last commit = %q, want only a.txt with subject 'Add a'", files)
	}
	if status, _ := git(dir, "status", "--porcelain", "--", "b.txt"); !strings.HasPrefix(status, "??") {
		t.Errorf("b.txt should still be untracked, status = %q", status)
	}
}

func TestRunCommit_AddFirstQuitMakesNoCommit(t *testing.T) {
	dir := initTempRepo(t)
	writeRepoFile(t, dir, "a.txt", "new\n")
	setMockStdin(t, "q\n")
	var code int
	captureOutput(t, func() { code = runCommit([]string{"--no-tip", "-a", "-m", "never"}) })
	if count, _ := git(dir, "rev-list", "--count", "HEAD"); code != 0 || strings.TrimSpace(count) != "1" {
		t.Fatalf("quitting add should stop the commit: code %d, commits %q", code, count)
	}
	if code := runCommit([]string{"-m", "  "}); code != 2 {
		t.Errorf("blank -m = %d, want a usage error", code)
	}
}

func TestRunCommit_NoStagedChangesOffersRecentCommits(t *testing.T) {
	initTempRepo(t)
	setMockStdin(t, "q\n")

	var code int
	out := captureOutput(t, func() {
		code = runCommit([]string{"--no-tip"})
	})

	if code != 0 {
		t.Fatalf("runCommit() = %d, want 0", code)
	}
	if !strings.Contains(out, "Nothing is staged") {
		t.Errorf("missing clean staged-state message in output:\n%s", out)
	}
	if !strings.Contains(out, "Quit.") {
		t.Errorf("missing quit message in output:\n%s", out)
	}
}
