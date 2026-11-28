package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRunRebaseUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"--continue", "--abort"},
		{"--skip", "main"},
		{"--abort", "-i"},
		{"-n", "3"},              // -n only goes with -i
		{"-i", "-n", "3", "abc"}, // a starting commit or -n, not both
		{"-i", "-n", "-1"},
		{"main", "extra"},
	} {
		if code := runRebaseCommand(args); code != 2 {
			t.Errorf("runRebaseCommand(%q) = %d, want 2", args, code)
		}
	}
}

func TestRebasePlanCommands(t *testing.T) {
	rows := []planRow{
		{hash: "a", short: "a", subject: "one", action: "pick"},
		{hash: "b", short: "b", subject: "two", action: "pick"},
		{hash: "c", short: "c", subject: "three", action: "pick"},
	}
	for _, bad := range []string{"", "x 1", "f", "f 4", "r 1 2", "m 1", "m 1 9", "g now"} {
		if _, problem := parsePlanCommand(bad, len(rows)); problem == "" {
			t.Errorf("parsePlanCommand(%q) should be a problem", bad)
		}
	}

	cmd, problem := parsePlanCommand("m 3 1", len(rows))
	moved := applyPlanCommand(rows, cmd)
	if problem != "" || moved[0].hash != "c" || moved[1].hash != "a" || rows[0].hash != "a" {
		t.Fatalf("m 3 1 gave %#v (problem %q); the original must not change", moved, problem)
	}
	if !rebasePlanChanged(rows, moved) || rebasePlanChanged(rows, rows) {
		t.Error("rebasePlanChanged() gave the wrong answer")
	}

	// folding the first commit has nothing above it; dropping 2 makes 3 fold into 1 instead
	cmd, _ = parsePlanCommand("f 1", len(rows))
	if rebasePlanProblem(applyPlanCommand(rows, cmd)) == "" {
		t.Error("folding the first commit should be a problem")
	}
	cmd, _ = parsePlanCommand("d 2", len(rows))
	plan := applyPlanCommand(rows, cmd)
	cmd, _ = parsePlanCommand("F 3", len(rows))
	plan = applyPlanCommand(plan, cmd)
	if foldTarget(plan, 2) != 0 || rebasePlanProblem(plan) != "" {
		t.Errorf("fold after a drop: target %d, problem %q", foldTarget(plan, 2), rebasePlanProblem(plan))
	}
	cmd, _ = parsePlanCommand("d 1-3", len(rows))
	if rebasePlanProblem(applyPlanCommand(rows, cmd)) == "" {
		t.Error("dropping every commit should be a problem")
	}

	plan[0].action, plan[0].message = "reword", "New"
	got := formatRebaseTodo(buildRebaseTodo(plan, func(i int) string { return `C:\it's\msg.txt` }))
	want := "pick a one\nexec git commit --amend --allow-empty --no-verify --quiet -F 'C:/it'\\''s/msg.txt'\ndrop b two\nfixup c three\n"
	if filepath.Separator != '\\' {
		want = strings.ReplaceAll(want, "C:/it'\\''s/msg.txt", "C:\\it'\\''s\\msg.txt")
	}
	if got != want {
		t.Errorf("buildRebaseTodo() =\n%s\nwant\n%s", got, want)
	}
}

// runRebaseTest runs `ezgit rebase --no-tip args...` with stdinText as the typed answers.
func runRebaseTest(t *testing.T, stdinText string, args ...string) (int, string) {
	t.Helper()
	return runQuiet(t, stdinText, runRebaseCommand, args...)
}

func TestRunRebaseOntoBranch(t *testing.T) {
	dir := initTempRepo(t)
	mergeGit(t, dir, "switch", "-c", "feature")
	commitMergeFile(t, dir, "f.txt", "f\n", "feature work")
	mergeGit(t, dir, "switch", "main")
	commitMergeFile(t, dir, "m.txt", "m\n", "main work")
	mergeGit(t, dir, "switch", "feature")

	code, out := runRebaseTest(t, "y\n", "main")
	if code != 0 || !strings.Contains(out, "Rebased 'feature' onto 'main'.") {
		t.Fatalf("rebase main = %d\n%s", code, out)
	}
	if got := mergeGit(t, dir, "log", "-2", "--format=%s"); got != "feature work\nmain work" {
		t.Errorf("feature's newest commits = %q, want feature work on top of main work", got)
	}
	if code, out := runRebaseTest(t, "", "main"); code != 0 || !strings.Contains(out, "Nothing to do") {
		t.Errorf("second rebase = %d, want nothing to do\n%s", code, out)
	}
}

func TestRunRebaseConflictThenContinue(t *testing.T) {
	dir := initTempRepo(t)
	mergeGit(t, dir, "switch", "-c", "feature")
	commitMergeFile(t, dir, "clash.txt", "feature\n", "feature clash")
	mergeGit(t, dir, "switch", "main")
	commitMergeFile(t, dir, "clash.txt", "main\n", "main clash")
	mergeGit(t, dir, "switch", "feature")
	t.Cleanup(func() { git(dir, "rebase", "--abort") })

	code, out := runRebaseTest(t, "y\n", "main")
	if code != 1 || !strings.Contains(out, "clash.txt") || !strings.Contains(out, "ezgit rebase --continue") {
		t.Fatalf("conflicting rebase = %d, want 1 with --continue advice\n%s", code, out)
	}
	if code, out := runRebaseTest(t, "", "main"); code != 1 || !strings.Contains(out, "a rebase is in progress") {
		t.Fatalf("a second rebase during the first = %d\n%s", code, out)
	}

	// resolving and continuing must not wait for an editor to check the message
	writeRepoFile(t, dir, "clash.txt", "both\n")
	mergeGit(t, dir, "add", "clash.txt")
	if code, out := runRebaseTest(t, "", "--continue"); code != 0 || !strings.Contains(out, "Rebase complete.") {
		t.Fatalf("--continue = %d\n%s", code, out)
	}
	if got := mergeGit(t, dir, "log", "-2", "--format=%s"); got != "feature clash\nmain clash" {
		t.Errorf("feature's newest commits = %q", got)
	}
	if code, out := runRebaseTest(t, "", "--abort"); code != 1 || !strings.Contains(out, "There is no rebase in progress") {
		t.Errorf("--abort with nothing in progress = %d\n%s", code, out)
	}
}

func TestRunRebaseTidyFoldDropReword(t *testing.T) {
	dir := initTempRepo(t)
	mergeGit(t, dir, "switch", "-c", "feature")
	commitMergeFile(t, dir, "b.txt", "b\n", "add b")
	commitMergeFile(t, dir, "b.txt", "b2\n", "fix typo in b")
	commitMergeFile(t, dir, "d.txt", "d\n", "drop me")
	commitMergeFile(t, dir, "e.txt", "e\n", "keep me")

	// fold 2 into 1, drop 3, reword 1, then go
	code, out := runRebaseTest(t, "f 2\nd 3\nr 1\nAdd b, properly\ng\n", "-i")
	if code != 0 || !strings.Contains(out, "Tidied the commits on 'feature'.") {
		t.Fatalf("rebase -i = %d\n%s", code, out)
	}
	if got := mergeGit(t, dir, "log", "--format=%s", "main..HEAD"); got != "keep me\nAdd b, properly" {
		t.Errorf("feature's commits = %q", got)
	}
	if got := mergeGit(t, dir, "show", "HEAD:b.txt"); got != "b2" {
		t.Errorf("b.txt = %q, want the folded-in fix", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "d.txt")); !os.IsNotExist(err) {
		t.Error("the dropped commit's file is still there")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", rebasePlanDir)); !os.IsNotExist(err) {
		t.Error("the plan folder was not cleaned up")
	}
}
