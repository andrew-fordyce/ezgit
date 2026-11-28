package main

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestFetchRequestArgs(t *testing.T) {
	cases := []struct {
		req  fetchRequest
		want []string
	}{
		{fetchRequest{}, []string{"fetch"}},
		{fetchRequest{remote: "origin", refspecs: []string{"main"}, quiet: true}, []string{"fetch", "--quiet", "origin", "main"}},
		// --all can't take a remote name, so the remote is dropped
		{fetchRequest{all: true, prune: true, tags: true, remote: "origin"}, []string{"fetch", "--all", "--prune", "--tags"}},
	}
	for _, c := range cases {
		if got := c.req.args(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%+v.args() = %q, want %q", c.req, got, c.want)
		}
	}
}

func TestChooseFetchRemote(t *testing.T) {
	two := []remoteInfo{{name: "upstream"}, {name: "fork"}}
	cases := []struct {
		remotes  []remoteInfo
		upstream string
		want     string
	}{
		{[]remoteInfo{{name: "origin"}, {name: "fork"}}, "fork", "fork"}, // the tracked remote wins
		{[]remoteInfo{{name: "origin"}, {name: "fork"}}, "", "origin"},
		{[]remoteInfo{{name: "only"}}, "", "only"},
		{two, "gone-remote", ""}, // no usable choice: fetch everything
	}
	for _, c := range cases {
		if got := chooseFetchRemote(c.remotes, c.upstream); got != c.want {
			t.Errorf("chooseFetchRemote(%v, %q) = %q, want %q", remoteNames(c.remotes), c.upstream, got, c.want)
		}
	}
}

func TestDiffRefSnapshots(t *testing.T) {
	ref := func(full, hash string, kind refKind) gitRef {
		name := strings.TrimPrefix(strings.TrimPrefix(full, "refs/remotes/"), "refs/tags/")
		return gitRef{fullName: full, name: name, hash: hash, kind: kind}
	}
	before := map[string]gitRef{
		"refs/remotes/origin/main": ref("refs/remotes/origin/main", "a1", refRemote),
		"refs/remotes/origin/old":  ref("refs/remotes/origin/old", "b1", refRemote),
		"refs/remotes/origin/same": ref("refs/remotes/origin/same", "c1", refRemote),
	}
	after := map[string]gitRef{
		"refs/remotes/origin/main": ref("refs/remotes/origin/main", "a2", refRemote),
		"refs/remotes/origin/same": ref("refs/remotes/origin/same", "c1", refRemote),
		"refs/remotes/origin/new":  ref("refs/remotes/origin/new", "d1", refRemote),
		"refs/tags/v1":             ref("refs/tags/v1", "e1", refTag),
	}
	var got []string
	for _, c := range diffRefSnapshots(before, after) {
		got = append(got, string(c.kind)+" "+c.ref.name+" "+c.oldHash)
	}
	want := []string{
		"Updated origin/main a1",
		"New origin/new ",
		"Deleted origin/old b1",
		"New v1 ",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("diffRefSnapshots() =\n%q\nwant\n%q", got, want)
	}
}

func TestRunFetchCommandReportsIncomingChanges(t *testing.T) {
	dir := initTempRepo(t)
	mustGit := func(root string, args ...string) {
		t.Helper()
		if out, ok := git(root, args...); !ok {
			t.Fatalf("git %v failed:\n%s", args, out)
		}
	}

	// a bare "server" repository, plus a second clone standing in for a teammate
	remoteDir := filepath.Join(t.TempDir(), "origin.git")
	mustGit("", "init", "--bare", remoteDir)
	mustGit(dir, "remote", "add", "origin", remoteDir)
	mustGit(dir, "push", "-u", "origin", "main")
	other := filepath.Join(t.TempDir(), "other")
	mustGit("", "clone", "-b", "main", remoteDir, other)
	mustGit(other, "config", "user.name", "Teammate")
	mustGit(other, "config", "user.email", "mate@example.com")

	// the teammate pushes a commit and tag to main, and a new branch
	writeRepoFile(t, other, "team.txt", "from the team\n")
	mustGit(other, "add", "team.txt")
	mustGit(other, "commit", "-m", "team change")
	mustGit(other, "tag", "v1")
	mustGit(other, "push", "origin", "main", "v1")
	mustGit(other, "push", "origin", "main:feature")

	var code int
	out := captureOutput(t, func() { code = runFetchCommand([]string{"--no-tip"}) })
	if code != 0 {
		t.Fatalf("runFetchCommand() = %d, want 0\n%s", code, out)
	}
	for _, want := range []string{
		"Fetching from origin: git fetch origin",
		"Updated branch", "origin/main", "+1",
		"New branch", "origin/feature",
		"New tag", "v1",
		"1 commit(s) behind origin/main", "ezgit pull",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}

	// the teammate rewrites main and force-pushes it
	mustGit(other, "commit", "--amend", "-m", "team change, reworded")
	mustGit(other, "push", "--force", "origin", "main")
	out = captureOutput(t, func() { code = runFetchCommand([]string{"--no-tip", "origin"}) })
	if code != 0 {
		t.Fatalf("second runFetchCommand() = %d, want 0\n%s", code, out)
	}
	for _, want := range []string{"Rewritten branch", "+1 / -1", "force-pushed"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output after a force push:\n%s", want, out)
		}
	}

	// nothing new the third time
	out = captureOutput(t, func() { code = runFetchCommand([]string{"--no-tip"}) })
	if code != 0 || !strings.Contains(out, "Nothing new") {
		t.Errorf("third fetch: code %d, output:\n%s", code, out)
	}

	if code := runFetchCommand([]string{"--no-tip", "nope"}); code != 1 {
		t.Errorf("fetch from an unknown remote = %d, want 1", code)
	}
	if code := runFetchCommand([]string{"--no-tip", "--all", "origin"}); code != 2 {
		t.Errorf("--all with a remote name = %d, want 2", code)
	}
}
