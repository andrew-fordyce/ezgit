package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFilesWithConflictMarkersFindsEveryMarker(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"ours.txt":   "<<<<<<< HEAD\n",
		"base.txt":   "||||||| base\n", // only written by the diff3/zdiff3 conflict styles
		"middle.txt": "=======\n",
		"theirs.txt": ">>>>>>> feature\n",
		"clean.txt":  "a || b\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got := filesWithConflictMarkers(root, []string{"base.txt", "clean.txt", "middle.txt", "ours.txt", "theirs.txt"})
	want := []string{"base.txt", "middle.txt", "ours.txt", "theirs.txt"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("filesWithConflictMarkers() = %v, want %v", got, want)
	}
}

func TestOverlapping(t *testing.T) {
	dirty := []entry{
		{code: " M", path: "src/main.go"},
		{code: "??", path: "notes.txt"},
	}
	incoming := []string{"SRC/main.go", "README.md"}

	got := overlapping(dirty, incoming)
	if len(got) != 1 || got[0].path != "src/main.go" {
		t.Fatalf("overlapping() = %+v, want src/main.go", got)
	}
}

func TestSortedUnique(t *testing.T) {
	got := sortedUnique([]string{"origin/main", "feature", "Feature", "origin/main"})
	want := []string{"feature", "origin/main"}
	if len(got) != len(want) {
		t.Fatalf("sortedUnique() = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sortedUnique() = %#v, want %#v", got, want)
		}
	}
}

func TestIncomingMergeFiles(t *testing.T) {
	dir := initTempRepo(t)

	if _, ok := git(dir, "switch", "-c", "incoming"); !ok {
		t.Fatal("git switch -c incoming failed")
	}
	writeRepoFile(t, dir, "incoming.txt", "incoming\n")
	if _, ok := git(dir, "add", "incoming.txt"); !ok {
		t.Fatal("git add failed")
	}
	if _, ok := git(dir, "commit", "-m", "incoming commit"); !ok {
		t.Fatal("git commit failed")
	}
	if _, ok := git(dir, "switch", "main"); !ok {
		t.Fatal("git switch main failed")
	}

	files, problem := incomingMergeFiles(dir, "incoming")
	if problem != "" {
		t.Fatalf("incomingMergeFiles() problem = %q", problem)
	}
	if len(files) != 1 || files[0] != "incoming.txt" {
		t.Fatalf("incomingMergeFiles() = %#v, want incoming.txt", files)
	}
}

func TestRunMerge_UpToDateLocalRepository(t *testing.T) {
	initTempRepo(t)

	var code int
	out := captureOutput(t, func() {
		code = runMerge([]string{"--no-tip"})
	})

	if code != 0 {
		t.Fatalf("runMerge() = %d, want 0\n%s", code, out)
	}
	if !strings.Contains(out, "Drift check and merge resolution complete") {
		t.Errorf("missing merge completion message in output:\n%s", out)
	}
}

func TestMergeRequestArgs(t *testing.T) {
	tests := []struct {
		req  mergeRequest
		want string
	}{
		{mergeRequest{branch: "feature"}, "merge feature"},
		{mergeRequest{branch: "feature", squash: true}, "merge --squash feature"},
		{mergeRequest{branch: "feature", noFF: true, noCommit: true}, "merge --no-ff --no-commit feature"},
		{mergeRequest{branch: "origin/main", ffOnly: true}, "merge --ff-only origin/main"},
	}
	for _, tt := range tests {
		if got := strings.Join(tt.req.args(), " "); got != tt.want {
			t.Errorf("%+v.args() = %q, want %q", tt.req, got, tt.want)
		}
	}

	if (mergeRequest{squash: true, noFF: true}).problem() == "" {
		t.Error("--squash with --no-ff should be reported as a problem")
	}
	if (mergeRequest{ffOnly: true, noFF: true}).problem() == "" {
		t.Error("--ff-only with --no-ff should be reported as a problem")
	}
	if p := (mergeRequest{squash: true, ffOnly: true}).problem(); p != "" {
		t.Errorf("--squash with --ff-only is allowed by git, got problem %q", p)
	}
}

func TestSplitRemoteRef(t *testing.T) {
	tests := []struct {
		name, wantRemote, wantBranch string
		remotes                      []string
	}{
		{"origin/feature/x", "origin", "feature/x", []string{"origin"}},
		{"feature/x", "", "feature/x", []string{"origin"}},
		{"team/a/x", "team/a", "x", []string{"team", "team/a"}},
	}
	for _, tt := range tests {
		remote, branch := splitRemoteRef(tt.name, tt.remotes)
		if remote != tt.wantRemote || branch != tt.wantBranch {
			t.Errorf("splitRemoteRef(%q) = (%q, %q), want (%q, %q)", tt.name, remote, branch, tt.wantRemote, tt.wantBranch)
		}
	}
}

func TestResolveMergeTarget(t *testing.T) {
	dir := initTempRepo(t)
	mergeGit(t, dir, "branch", "feature")
	// A remote that is never contacted: the remote-tracking refs are created by hand.
	mergeGit(t, dir, "remote", "add", "origin", "https://example.invalid/repo.git")
	mergeGit(t, dir, "update-ref", "refs/remotes/origin/feature", "HEAD")
	mergeGit(t, dir, "update-ref", "refs/remotes/origin/only-remote", "HEAD")
	remotes, ok := listRemotes(dir)
	if !ok {
		t.Fatal("listRemotes failed")
	}

	tests := []struct {
		name         string
		preferRemote bool
		want         string
	}{
		{"feature", false, "feature"},
		{"feature", true, "origin/feature"},
		{"only-remote", false, "origin/only-remote"},
		{"origin/feature", true, "origin/feature"},
	}
	for _, tt := range tests {
		if got, ok := resolveMergeTarget(dir, tt.name, remotes, tt.preferRemote); !ok || got != tt.want {
			t.Errorf("resolveMergeTarget(%q, %v) = (%q, %v), want %q", tt.name, tt.preferRemote, got, ok, tt.want)
		}
	}
	if got, ok := resolveMergeTarget(dir, "missing", remotes, false); ok {
		t.Errorf("resolveMergeTarget(missing) = %q, want not found", got)
	}
}

func TestRunMergeUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"--abort", "feature"},
		{"--abort", "--continue"},
		{"--squash"},
		{"--squash", "--no-ff", "feature"},
		{"feature", "--branch-target", "main"},
		{"--pick", "feature"},
	} {
		if code := runMerge(args); code != 2 {
			t.Errorf("runMerge(%q) = %d, want 2", args, code)
		}
	}
}

func TestRunMergeFastForwardsNamedBranch(t *testing.T) {
	dir := initTempRepo(t)
	mergeGit(t, dir, "switch", "-c", "feature")
	commitMergeFile(t, dir, "feature.txt", "feature\n", "feature work")
	mergeGit(t, dir, "switch", "main")

	setMockStdin(t, "y\n")
	var code int
	// the flag comes after the branch name on purpose: both orders must work
	out := captureOutput(t, func() { code = runMerge([]string{"feature", "--no-tip"}) })

	if code != 0 {
		t.Fatalf("runMerge() = %d, want 0\n%s", code, out)
	}
	for _, want := range []string{"Commits coming in from feature (1)", "feature.txt", "Fast-forward"} {
		if !strings.Contains(out, want) {
			t.Errorf("output is missing %q:\n%s", want, out)
		}
	}
	if head, tip := mergeGit(t, dir, "rev-parse", "HEAD"), mergeGit(t, dir, "rev-parse", "feature"); head != tip {
		t.Errorf("HEAD = %s, want feature's tip %s", head, tip)
	}
}

func TestRunMergeSquashStagesChanges(t *testing.T) {
	dir := initDivergedMergeRepo(t)
	before := mergeGit(t, dir, "rev-parse", "HEAD")

	setMockStdin(t, "y\n")
	var code int
	out := captureOutput(t, func() { code = runMerge([]string{"--no-tip", "--squash", "feature"}) })

	if code != 0 {
		t.Fatalf("runMerge(--squash) = %d, want 0\n%s", code, out)
	}
	if after := mergeGit(t, dir, "rev-parse", "HEAD"); after != before {
		t.Errorf("a squash must not commit: HEAD moved from %s to %s", before, after)
	}
	if staged := mergeGit(t, dir, "diff", "--cached", "--name-only"); staged != "feature.txt" {
		t.Errorf("staged files = %q, want feature.txt", staged)
	}
	if !strings.Contains(out, "ezgit commit") {
		t.Errorf("output should tell you to commit the squash:\n%s", out)
	}
}

func TestRunMergeFFOnlyRefusesDivergedBranch(t *testing.T) {
	dir := initDivergedMergeRepo(t)
	before := mergeGit(t, dir, "rev-parse", "HEAD")

	var code int
	out := captureOutput(t, func() { code = runMerge([]string{"--no-tip", "--ff-only", "feature"}) })

	if code != 1 {
		t.Fatalf("runMerge(--ff-only) = %d, want 1\n%s", code, out)
	}
	if !strings.Contains(out, "can't fast-forward") {
		t.Errorf("output should explain the fast-forward is impossible:\n%s", out)
	}
	if after := mergeGit(t, dir, "rev-parse", "HEAD"); after != before {
		t.Errorf("HEAD moved from %s to %s", before, after)
	}
}

func TestRunMergeRefusesDuringRebase(t *testing.T) {
	dir := initDivergedMergeRepo(t)
	// Git marks a rebase in progress with this directory, which is all readRepoState looks for.
	gitDir := mergeGit(t, dir, "rev-parse", "--absolute-git-dir")
	if err := os.MkdirAll(filepath.Join(gitDir, "rebase-merge"), 0o755); err != nil {
		t.Fatal(err)
	}

	var code int
	out := captureOutput(t, func() { code = runMerge([]string{"--no-tip", "feature"}) })

	if code != 1 {
		t.Fatalf("runMerge() = %d, want 1\n%s", code, out)
	}
	if !strings.Contains(out, "a rebase is in progress") {
		t.Errorf("output should mention the rebase:\n%s", out)
	}
}

func TestRunMergeConflictAbortAndContinue(t *testing.T) {
	dir := initTempRepo(t)
	mergeGit(t, dir, "switch", "-c", "feature")
	commitMergeFile(t, dir, "README.md", "# Feature\n", "feature heading")
	mergeGit(t, dir, "switch", "main")
	commitMergeFile(t, dir, "README.md", "# Main\n", "main heading")

	merging := func() bool {
		_, ok := git(dir, "rev-parse", "--verify", "--quiet", "MERGE_HEAD")
		return ok
	}
	run := func(stdinText string, args ...string) (int, string) {
		t.Helper()
		if stdinText != "" {
			setMockStdin(t, stdinText)
		}
		var code int
		out := captureOutput(t, func() { code = runMerge(append([]string{"--no-tip"}, args...)) })
		return code, out
	}

	// 1. the merge stops with a conflict and explains how to finish or cancel
	if code, out := run("y\n", "feature"); code != 1 || !strings.Contains(out, "ezgit merge --continue") {
		t.Fatalf("conflicting merge = %d, want 1 with --continue advice\n%s", code, out)
	}
	if !merging() {
		t.Fatal("MERGE_HEAD should exist after a conflicting merge")
	}

	// 2. --abort puts everything back
	if code, out := run("", "--abort"); code != 0 || merging() {
		t.Fatalf("--abort = %d (merging=%v), want 0 and no merge\n%s", code, merging(), out)
	}

	// 3. --continue refuses while the conflict is unresolved, then while markers are still staged
	run("y\n", "feature")
	if code, out := run("", "--continue"); code != 1 || !strings.Contains(out, "still have unresolved conflicts") {
		t.Fatalf("--continue with conflicts = %d, want 1\n%s", code, out)
	}
	mergeGit(t, dir, "add", "README.md")
	if code, out := run("", "--continue"); code != 1 || !strings.Contains(out, "still contain conflict markers") {
		t.Fatalf("--continue with staged markers = %d, want 1\n%s", code, out)
	}

	// 4. once resolved and staged, --continue creates the merge commit
	writeRepoFile(t, dir, "README.md", "# Main and feature\n")
	mergeGit(t, dir, "add", "README.md")
	if code, out := run("", "--continue"); code != 0 {
		t.Fatalf("--continue after resolving = %d, want 0\n%s", code, out)
	}
	parents, ok := commitParents(dir, "HEAD")
	if !ok || len(parents) != 2 || merging() {
		t.Errorf("HEAD parents = %v (merging=%v), want a finished two-parent merge commit", parents, merging())
	}
}

// mergeGit runs git in dir, failing the test if it fails, and returns its trimmed output.
func mergeGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, ok := git(dir, args...)
	if !ok {
		t.Fatalf("git %v failed:\n%s", args, out)
	}
	return strings.TrimSpace(out)
}

// commitMergeFile writes one file and commits it.
func commitMergeFile(t *testing.T, dir, name, content, message string) {
	t.Helper()
	writeRepoFile(t, dir, name, content)
	mergeGit(t, dir, "add", name)
	mergeGit(t, dir, "commit", "-m", message)
}

// initDivergedMergeRepo makes a repo where main and feature each have a commit the other lacks,
// touching different files, so a merge needs a merge commit but has no conflicts.
func initDivergedMergeRepo(t *testing.T) string {
	t.Helper()
	dir := initTempRepo(t)
	mergeGit(t, dir, "switch", "-c", "feature")
	commitMergeFile(t, dir, "feature.txt", "feature\n", "feature work")
	mergeGit(t, dir, "switch", "main")
	commitMergeFile(t, dir, "main.txt", "main\n", "main work")
	return dir
}
