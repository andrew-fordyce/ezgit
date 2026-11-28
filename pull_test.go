package main

import (
	"strings"
	"testing"
)

func TestRunPullFastForwards(t *testing.T) {
	dir, other := initRemotePair(t)
	teammatePushes(t, other, "team.txt")

	setMockStdin(t, "y\n")
	var code int
	out := captureOutput(t, func() { code = runPullCommand([]string{"--no-tip"}) })
	if code != 0 {
		t.Fatalf("runPullCommand() = %d, want 0\n%s", code, out)
	}
	for _, want := range []string{"team: team.txt", "Fast-forward", "git merge --ff-only origin/main", "up to date with origin/main"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
	if mergeGit(t, dir, "rev-parse", "HEAD") != mergeGit(t, dir, "rev-parse", "origin/main") {
		t.Error("HEAD should match origin/main after a fast-forward pull")
	}

	out = captureOutput(t, func() { code = runPullCommand([]string{"--no-tip"}) })
	if code != 0 || !strings.Contains(out, "Already up to date") {
		t.Errorf("second pull: code %d, output:\n%s", code, out)
	}
}

func TestRunPullMergesDivergedHistory(t *testing.T) {
	dir, other := initRemotePair(t)
	teammatePushes(t, other, "team.txt")
	commitMergeFile(t, dir, "mine.txt", "mine\n", "my work")

	setMockStdin(t, "y\n")
	var code int
	out := captureOutput(t, func() { code = runPullCommand([]string{"--no-tip"}) })
	if code != 0 {
		t.Fatalf("runPullCommand() = %d, want 0\n%s", code, out)
	}
	if parents, ok := commitParents(dir, "HEAD"); !ok || len(parents) != 2 {
		t.Errorf("HEAD parents = %v, want a two-parent merge commit", parents)
	}
	// the merge commit and "my work" are now waiting to be pushed
	if !strings.Contains(out, "2 commit(s) ahead of origin/main") || !strings.Contains(out, "ezgit push") {
		t.Errorf("missing the push suggestion in output:\n%s", out)
	}
}

func TestRunPullRebaseAndFFOnly(t *testing.T) {
	dir, other := initRemotePair(t)
	teammatePushes(t, other, "team.txt")
	commitMergeFile(t, dir, "mine.txt", "mine\n", "my work")

	var code int
	out := captureOutput(t, func() { code = runPullCommand([]string{"--no-tip", "--ff-only"}) })
	if code != 1 || !strings.Contains(out, "can't fast-forward") {
		t.Fatalf("--ff-only on diverged history: code %d, want 1:\n%s", code, out)
	}

	setMockStdin(t, "y\n")
	out = captureOutput(t, func() { code = runPullCommand([]string{"--no-tip", "--rebase"}) })
	if code != 0 {
		t.Fatalf("runPullCommand(--rebase) = %d, want 0\n%s", code, out)
	}
	if !strings.Contains(out, "git rebase origin/main") {
		t.Errorf("missing the rebase command in output:\n%s", out)
	}
	if parents, ok := commitParents(dir, "HEAD"); !ok || len(parents) != 1 {
		t.Errorf("HEAD parents = %v, want a single parent (straight-line history)", parents)
	}
	if got := mergeGit(t, dir, "rev-list", "--count", "origin/main..HEAD"); got != "1" {
		t.Errorf("commits ahead of origin/main after rebase = %s, want 1", got)
	}
	if _, ok := git(dir, "merge-base", "--is-ancestor", "origin/main", "HEAD"); !ok {
		t.Error("origin/main should be an ancestor of HEAD after the rebase")
	}
}

func TestRunPullBlockedByClashingChanges(t *testing.T) {
	dir, other := initRemotePair(t)
	teammatePushes(t, other, "shared.txt")
	writeRepoFile(t, dir, "shared.txt", "my uncommitted version\n")

	var code int
	out := captureOutput(t, func() { code = runPullCommand([]string{"--no-tip"}) })
	if code != 1 || !strings.Contains(out, "Pull blocked") {
		t.Errorf("pull over a clashing uncommitted file: code %d, want 1:\n%s", code, out)
	}
}

func TestRunPullErrors(t *testing.T) {
	initTempRepo(t)
	var code int
	out := captureOutput(t, func() { code = runPullCommand([]string{"--no-tip"}) })
	if code != 1 || !strings.Contains(out, "ezgit push") {
		t.Errorf("pull with no upstream: code %d, want 1 with a push hint:\n%s", code, out)
	}
	if code := runPullCommand([]string{"--no-tip", "--rebase", "--merge"}); code != 2 {
		t.Errorf("--rebase with --merge = %d, want 2", code)
	}
	if code := runPullCommand([]string{"--no-tip", "--ff-only", "--rebase"}); code != 2 {
		t.Errorf("--ff-only with --rebase = %d, want 2", code)
	}
}
