package main

import (
	"strings"
	"testing"
)

func TestRunShowNamedCommit(t *testing.T) {
	dir := initTempRepo(t)
	commitMergeFile(t, dir, "app.txt", "hello\n", "add the app")
	var code int
	out := captureOutput(t, func() { code = runShowCommand([]string{"--no-tip", "HEAD~1"}) })
	if code != 0 || !strings.Contains(out, "initial commit") || strings.Contains(out, "add the app") {
		t.Fatalf("show HEAD~1 = %d\n%s", code, out)
	}
	out = captureOutput(t, func() { code = runShowCommand([]string{"--no-tip", "no-such-commit"}) })
	if code != 1 || !strings.Contains(out, "could not find a commit called 'no-such-commit'") {
		t.Fatalf("show of a missing commit = %d\n%s", code, out)
	}
}

func TestRunTagCreateAndList(t *testing.T) {
	dir := initTempRepo(t)
	var code int

	// a message makes an annotated tag
	setMockStdin(t, "First release\n")
	out := captureOutput(t, func() { code = runTagCommand([]string{"--no-tip", "v1.0"}) })
	if code != 0 || mergeGit(t, dir, "cat-file", "-t", "v1.0") != "tag" || !strings.Contains(out, "ezgit push --tags") {
		t.Fatalf("tag v1.0 = %d\n%s", code, out)
	}
	// -m "" asks only for a y, and makes a lightweight tag (just a name for the commit)
	setMockStdin(t, "y\n")
	if code := runTagCommand([]string{"--no-tip", "light", "HEAD", "-m", ""}); code != 0 || mergeGit(t, dir, "cat-file", "-t", "light") != "commit" {
		t.Fatalf("lightweight tag = %d", code)
	}
	for _, name := range []string{"v1.0", "bad..name"} {
		if code := runTagCommand([]string{"--no-tip", name}); code != 1 {
			t.Errorf("tag %q = %d, want 1", name, code)
		}
	}

	out = captureOutput(t, func() { code = runTagCommand([]string{"--no-tip"}) })
	for _, want := range []string{"v1.0", "Annotated", "First release", "light", "Lightweight"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("tag list = %d, missing %q:\n%s", code, want, out)
		}
	}
}

func TestRunRemoteAddAndList(t *testing.T) {
	server := t.TempDir()
	mergeGit(t, server, "init", "-q", "--bare")
	dir := initTempRepo(t)
	var code int

	out := captureOutput(t, func() { code = runRemoteCommand([]string{"--no-tip"}) })
	if code != 0 || !strings.Contains(out, "no remotes yet") {
		t.Fatalf("remote with none = %d\n%s", code, out)
	}
	// name and URL asked for; blank name takes the suggested 'origin'; then fetch from it
	setMockStdin(t, "\n"+server+"\ny\n")
	out = captureOutput(t, func() { code = runRemoteCommand([]string{"--no-tip", "add"}) })
	if code != 0 || mergeGit(t, dir, "remote", "get-url", "origin") != server || !strings.Contains(out, "Fetched from 'origin'.") {
		t.Fatalf("remote add = %d\n%s", code, out)
	}
	if code := runRemoteCommand([]string{"--no-tip", "add", "origin", "https://example.com/x.git"}); code != 1 {
		t.Errorf("adding origin twice = %d, want 1", code)
	}
	out = captureOutput(t, func() { code = runRemoteCommand([]string{"--no-tip"}) })
	if code != 0 || !strings.Contains(out, "origin") || !strings.Contains(out, server) {
		t.Fatalf("remote list = %d\n%s", code, out)
	}
	if code := runRemoteCommand([]string{"--no-tip", "remove"}); code != 2 {
		t.Errorf("unknown action = %d, want a usage error", code)
	}
}
