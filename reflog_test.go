package main

import (
	"strings"
	"testing"
)

func TestParseReflogAndDescribe(t *testing.T) {
	raw := "h1\x00HEAD@{1700000000}\x00reset: moving to HEAD~1\x00one\n" +
		"h2\x00HEAD@{1690000000}\x00commit (amend): two\x00two\n" +
		"not a reflog line\n"
	got := parseReflog(raw, "HEAD")
	if len(got) != 2 {
		t.Fatalf("parseReflog() = %#v, want 2 entries", got)
	}
	if e := got[0]; e.hash != "h1" || e.selector != "HEAD@{0}" || e.when.Unix() != 1700000000 ||
		e.action != "reset" || e.detail != "moving to HEAD~1" || e.subject != "one" {
		t.Errorf("first entry = %#v", e)
	}
	if got[1].selector != "HEAD@{1}" {
		t.Errorf("second selector = %q, want HEAD@{1}", got[1].selector)
	}

	cases := []struct {
		e    reflogEntry
		want string
	}{
		{got[0], "Reset to HEAD~1"},
		{got[1], "Amended (replaced) the last commit"},
		{reflogEntry{action: "checkout", detail: "moving from main to feature"}, "Switched from main to feature"},
		{reflogEntry{action: "merge feature", detail: "Fast-forward"}, "Merged feature"},
		{reflogEntry{action: "rebase (finish)", detail: "returning to refs/heads/topic"}, "Finished a rebase"},
		{reflogEntry{action: "rebase (pick)", detail: "Fix typo"}, "Rebase replayed a commit"},
		{reflogEntry{action: "something new", detail: "details"}, "something new: details"},
	}
	for _, c := range cases {
		if d := c.e.describe(); d != c.want {
			t.Errorf("describe(%q, %q) = %q, want %q", c.e.action, c.e.detail, d, c.want)
		}
	}
}

// initResetRepo commits lost.txt, then resets it away so only the reflog still knows the commit.
func initResetRepo(t *testing.T) (dir, lost string) {
	t.Helper()
	dir = initTempRepo(t)
	commitMergeFile(t, dir, "lost.txt", "lost\n", "lost work")
	lost = mergeGit(t, dir, "rev-parse", "HEAD")
	mergeGit(t, dir, "reset", "--hard", "HEAD~1")
	return dir, lost
}

func runReflogTest(t *testing.T, stdinText string, args ...string) (int, string) {
	t.Helper()
	return runQuiet(t, stdinText, runReflogCommand, args...)
}

func TestRunReflogRecoversCommitOnNewBranch(t *testing.T) {
	dir, lost := initResetRepo(t)

	// newest first: 1 = the reset (where you are now), 2 = the lost commit, 3 = the first commit
	code, out := runReflogTest(t, "2\nb\n\n")
	if code != 0 {
		t.Fatalf("reflog = %d, want 0\n%s", code, out)
	}
	for _, want := range []string{"Reset to HEAD~1", "where you are now", "not on any branch", "lost work"} {
		if !strings.Contains(out, want) {
			t.Errorf("reflog output is missing %q:\n%s", want, out)
		}
	}
	if got := mergeGit(t, dir, "rev-parse", "recovered-"+shortHash(lost)); got != lost {
		t.Errorf("recovered branch points at %s, want %s", got, lost)
	}
	if branch := mergeGit(t, dir, "branch", "--show-current"); branch != "main" {
		t.Errorf("current branch = %q, want main unchanged", branch)
	}
}

func TestRunReflogMovesBranchBack(t *testing.T) {
	dir, lost := initResetRepo(t)
	before := mergeGit(t, dir, "rev-parse", "HEAD")

	code, out := runReflogTest(t, "2\nr\ny\n")
	if code != 0 {
		t.Fatalf("reflog move = %d, want 0\n%s", code, out)
	}
	if got := mergeGit(t, dir, "rev-parse", "HEAD"); got != lost {
		t.Errorf("HEAD = %s, want the lost commit %s", got, lost)
	}
	backups := mergeGit(t, dir, "for-each-ref", "--format=%(objectname)", "refs/heads/undo-backup/")
	if backups != before {
		t.Errorf("backup branch points at %q, want where main was (%s)", backups, before)
	}

	if code, out := runReflogTest(t, "", "no-such-branch"); code != 1 || !strings.Contains(out, "no branch called 'no-such-branch'") {
		t.Errorf("reflog of a missing branch = %d\n%s", code, out)
	}
}
