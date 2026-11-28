package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseRevListParents(t *testing.T) {
	got := parseRevListParents("aaa p1\nbbb p1 p2\n\nccc\n")
	want := []pickTarget{{hash: "aaa", parents: 1}, {hash: "bbb", parents: 2}, {hash: "ccc"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseRevListParents() = %#v, want %#v", got, want)
	}
	if want[0].isMerge() || !want[1].isMerge() {
		t.Error("isMerge() gave the wrong answer")
	}
}

func TestRunCherryPickUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"--continue", "--abort"},
		{"--skip", "abc"},
		{"abc", "def", "--from", "feature"}, // several commits are fine; --from as well is not
		{"-n", "0"},
		{"--mainline", "-1", "abc"},
	} {
		if code := runCherryPickCommand(args); code != 2 {
			t.Errorf("runCherryPickCommand(%q) = %d, want 2", args, code)
		}
	}
}

// initCherryPickRepo makes a repo on main where feature has two commits: c1 changes clash.txt,
// which main changed too (so copying it conflicts), and c2 adds three.txt.
func initCherryPickRepo(t *testing.T) (dir, c1, c2 string) {
	t.Helper()
	dir = initTempRepo(t)
	mergeGit(t, dir, "switch", "-c", "feature")
	commitMergeFile(t, dir, "clash.txt", "feature\n", "c1 clash")
	c1 = mergeGit(t, dir, "rev-parse", "HEAD")
	commitMergeFile(t, dir, "three.txt", "three\n", "c2")
	c2 = mergeGit(t, dir, "rev-parse", "HEAD")
	mergeGit(t, dir, "switch", "main")
	commitMergeFile(t, dir, "clash.txt", "main\n", "main clash")
	return dir, c1, c2
}

// runCherryPickTest runs `ezgit cherry-pick --no-tip args...` with stdinText as the typed answers.
func runCherryPickTest(t *testing.T, stdinText string, args ...string) (int, string) {
	t.Helper()
	return runQuiet(t, stdinText, runCherryPickCommand, args...)
}

func TestRunCherryPickCopiesCommitChosenFromBranch(t *testing.T) {
	dir, _, _ := initCherryPickRepo(t)

	code, out := runCherryPickTest(t, "2\ny\n", "--from", "feature")
	if code != 0 || !strings.Contains(out, "c1 clash") || !strings.Contains(out, "Copied 1 commit(s) onto main.") {
		t.Fatalf("cherry-pick --from feature = %d\n%s", code, out)
	}
	if got := mergeGit(t, dir, "log", "-2", "--format=%s"); got != "c2\nmain clash" {
		t.Errorf("main's newest commits = %q, want c2 copied on top of main clash", got)
	}
}

func TestRunCherryPickConflictThenContinue(t *testing.T) {
	dir, _, _ := initCherryPickRepo(t)
	t.Cleanup(func() { git(dir, "cherry-pick", "--abort") })

	// 1. the range is copied oldest first, so c1 stops on the conflict with c2 still to come
	code, out := runCherryPickTest(t, "y\n", "main..feature")
	if code != 1 || !strings.Contains(out, "clash.txt") || !strings.Contains(out, "ezgit cherry-pick --continue") {
		t.Fatalf("conflicting cherry-pick = %d, want 1 with --continue advice\n%s", code, out)
	}

	// 2. --continue refuses while the conflict is unresolved
	if code, out := runCherryPickTest(t, "", "--continue"); code != 1 || !strings.Contains(out, "still have unresolved conflicts") {
		t.Fatalf("--continue with conflicts = %d, want 1\n%s", code, out)
	}

	// 3. once resolved and staged, --continue commits c1 and copies c2 too
	writeRepoFile(t, dir, "clash.txt", "both\n")
	mergeGit(t, dir, "add", "clash.txt")
	if code, out := runCherryPickTest(t, "", "--continue"); code != 0 || !strings.Contains(out, "Cherry-pick complete.") {
		t.Fatalf("--continue after resolving = %d, want 0\n%s", code, out)
	}
	if got := mergeGit(t, dir, "log", "-3", "--format=%s"); got != "c2\nc1 clash\nmain clash" {
		t.Errorf("main's newest commits = %q", got)
	}
}

func TestRunCherryPickSkipAndAbort(t *testing.T) {
	dir, c1, c2 := initCherryPickRepo(t)
	t.Cleanup(func() { git(dir, "cherry-pick", "--abort") })

	// --skip leaves out c1 (the conflict) and carries on with c2
	if code, out := runCherryPickTest(t, "y\n", c1, c2); code != 1 {
		t.Fatalf("conflicting cherry-pick = %d, want 1\n%s", code, out)
	}
	if code, out := runCherryPickTest(t, "", "--skip"); code != 0 || !strings.Contains(out, "Cherry-pick complete.") {
		t.Fatalf("--skip = %d, want 0\n%s", code, out)
	}
	if got := mergeGit(t, dir, "log", "-2", "--format=%s"); got != "c2\nmain clash" {
		t.Errorf("after --skip, main's newest commits = %q", got)
	}

	// --abort puts everything back, and afterwards there's nothing left to carry on
	before := mergeGit(t, dir, "rev-parse", "HEAD")
	if code, out := runCherryPickTest(t, "y\n", c1); code != 1 {
		t.Fatalf("conflicting cherry-pick = %d, want 1\n%s", code, out)
	}
	if code, out := runCherryPickTest(t, "", "--abort"); code != 0 || !strings.Contains(out, "Cherry-pick cancelled.") {
		t.Fatalf("--abort = %d, want 0\n%s", code, out)
	}
	if after := mergeGit(t, dir, "rev-parse", "HEAD"); after != before || mergeGit(t, dir, "status", "--porcelain") != "" {
		t.Errorf("--abort left HEAD at %s (was %s) or a dirty tree", after, before)
	}
	if code, out := runCherryPickTest(t, "", "--continue"); code != 1 || !strings.Contains(out, "There is no cherry-pick in progress") {
		t.Errorf("--continue with nothing in progress = %d\n%s", code, out)
	}
}
