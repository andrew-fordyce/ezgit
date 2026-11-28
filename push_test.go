package main

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPushRequestArgs(t *testing.T) {
	tests := []struct {
		req  pushRequest
		want []string
	}{
		{pushRequest{}, []string{"push"}},
		{pushRequest{remote: "origin", refspecs: []string{"HEAD"}}, []string{"push", "origin", "HEAD"}},
		{pushRequest{remote: "origin", refspecs: []string{"HEAD"}, setUpstream: true, forceWithLease: true, tags: true, quiet: true},
			[]string{"push", "-u", "--force-with-lease", "--tags", "--quiet", "origin", "HEAD"}},
	}
	for _, tt := range tests {
		if got := tt.req.args(); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%+v.args() = %q, want %q", tt.req, got, tt.want)
		}
	}
}

// initRemotePair makes the temp repo push main (with upstream) to a bare "origin" repository, and
// clones a second copy standing in for a teammate. It returns both working directories.
func initRemotePair(t *testing.T) (dir, other string) {
	t.Helper()
	dir = initTempRepo(t)
	remoteDir := filepath.Join(t.TempDir(), "origin.git")
	mergeGit(t, "", "init", "--bare", remoteDir)
	mergeGit(t, dir, "remote", "add", "origin", remoteDir)
	mergeGit(t, dir, "push", "-u", "origin", "main")
	// pin pull's defaults so a developer's global pull.rebase / pull.ff settings can't change the tests
	mergeGit(t, dir, "config", "pull.rebase", "false")
	mergeGit(t, dir, "config", "pull.ff", "true")
	other = filepath.Join(t.TempDir(), "other")
	mergeGit(t, "", "clone", "-b", "main", remoteDir, other)
	mergeGit(t, other, "config", "user.name", "Teammate")
	mergeGit(t, other, "config", "user.email", "mate@example.com")
	return dir, other
}

// teammatePushes commits one file in the teammate's copy and pushes it to origin/main.
func teammatePushes(t *testing.T, other, name string) {
	t.Helper()
	commitMergeFile(t, other, name, "from the team\n", "team: "+name)
	mergeGit(t, other, "push", "origin", "main")
}

func TestRunPushPublishesNewBranch(t *testing.T) {
	dir, _ := initRemotePair(t)
	mergeGit(t, dir, "switch", "-c", "feature")
	commitMergeFile(t, dir, "feature.txt", "feature\n", "feature work")

	setMockStdin(t, "y\n")
	var code int
	out := captureOutput(t, func() { code = runPushCommand([]string{"--no-tip"}) })
	if code != 0 {
		t.Fatalf("runPushCommand() = %d, want 0\n%s", code, out)
	}
	for _, want := range []string{"Commits not on origin yet (1):", "feature work", "git push -u origin HEAD", "now tracks 'origin/feature'"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
	if got := upstreamOf(dir, ""); got != "origin/feature" {
		t.Errorf("upstream after publishing = %q, want origin/feature", got)
	}

	// pushing again has nothing to send
	out = captureOutput(t, func() { code = runPushCommand([]string{"--no-tip"}) })
	if code != 0 || !strings.Contains(out, "Nothing to push") {
		t.Errorf("second push: code %d, output:\n%s", code, out)
	}
}

func TestRunPushRefusesWhenBehindUnlessForced(t *testing.T) {
	dir, other := initRemotePair(t)
	teammatePushes(t, other, "team.txt")
	commitMergeFile(t, dir, "mine.txt", "mine\n", "my work")

	var code int
	out := captureOutput(t, func() { code = runPushCommand([]string{"--no-tip"}) })
	if code != 1 || !strings.Contains(out, "Push blocked") || !strings.Contains(out, "ezgit pull") {
		t.Fatalf("push while behind: code %d, want 1 with a pull hint:\n%s", code, out)
	}

	setMockStdin(t, "y\n")
	out = captureOutput(t, func() { code = runPushCommand([]string{"--no-tip", "--force"}) })
	if code != 0 {
		t.Fatalf("runPushCommand(--force) = %d, want 0\n%s", code, out)
	}
	for _, want := range []string{"will DISCARD (1)", "team: team.txt", "--force-with-lease"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in force-push output:\n%s", want, out)
		}
	}
	if mergeGit(t, dir, "rev-parse", "HEAD") != mergeGit(t, dir, "rev-parse", "origin/main") {
		t.Error("origin/main should match HEAD after the force push")
	}
}

func TestRunPushErrors(t *testing.T) {
	dir := initTempRepo(t)
	if code := runPushCommand([]string{"--no-tip"}); code != 1 {
		t.Errorf("push with no remotes = %d, want 1", code)
	}
	mergeGit(t, dir, "remote", "add", "origin", filepath.Join(t.TempDir(), "missing.git"))
	if code := runPushCommand([]string{"--no-tip", "nope"}); code != 1 {
		t.Errorf("push to an unknown remote = %d, want 1", code)
	}
	if code := runPushCommand([]string{"--no-tip", "a", "b"}); code != 2 {
		t.Errorf("push with two positional arguments = %d, want 2", code)
	}
	mergeGit(t, dir, "switch", "--detach", "HEAD")
	if code := runPushCommand([]string{"--no-tip"}); code != 1 {
		t.Errorf("push from a detached HEAD = %d, want 1", code)
	}
}
