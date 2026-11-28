package main

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestDiffNumstatColumnsAndBinary(t *testing.T) {
	got, ok := parseGitNumstatLine("12\t3\tsrc/a.go")
	if !ok || got.ins != 12 || got.del != 3 || got.binary {
		t.Fatalf("got %#v, ok=%v", got, ok)
	}
	bin, ok := parseGitNumstatLine("-\t-\tassets/logo.png")
	if !ok || !bin.binary || bin.ins != 0 || bin.del != 0 {
		t.Fatalf("binary %#v, ok=%v", bin, ok)
	}
}

func TestDiffWildcardFilterMatchesFileAndPath(t *testing.T) {
	files := []fileDelta{{path: "src/api/server.go", fileName: "server.go", dir: "src/api"}, {path: "docs/readme.md", fileName: "readme.md", dir: "docs"}}
	if got := filterDiffFiles(files, "*.go"); len(got) != 1 || got[0].path != "src/api/server.go" {
		t.Fatalf("wildcard result %#v", got)
	}
	if got := filterDiffFiles(files, "api"); len(got) != 1 || got[0].path != "src/api/server.go" {
		t.Fatalf("path result %#v", got)
	}
}

func TestDiffDefaultIndicesSelectAllLatestFiles(t *testing.T) {
	d := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	got := diffDefaultIndices([]fileDelta{{date: d.Add(-time.Hour)}, {date: d}, {date: d}, {date: d.Add(-time.Minute)}})
	if len(got) != 2 || got[0] != "2" || got[1] != "3" {
		t.Fatalf("defaults = %#v", got)
	}
}

func TestDiffUntrackedOnlyOffersToggle(t *testing.T) {
	dir := initTempRepo(t)
	writeRepoFile(t, dir, "new.txt", "new content\n")
	setMockStdin(t, "q\n")
	out := captureOutput(t, func() {
		if code := runDiff([]string{"HEAD"}); code != 0 {
			t.Fatalf("runDiff code = %d", code)
		}
	})
	if !strings.Contains(out, "No tracked changes vs 'HEAD', but 1 untracked file(s) exist.") ||
		!strings.Contains(out, "Input 'u' to include untracked files, 'c' to change the comparison") {
		t.Fatalf("output did not offer untracked toggle: %s", out)
	}
}

func TestDiffUntrackedToggleThenBlankDiffsLatest(t *testing.T) {
	dir := initTempRepo(t)
	writeRepoFile(t, dir, "new.txt", "one\ntwo\n")
	setMockStdin(t, "u\n\n")
	out := captureOutput(t, func() {
		if code := runDiff([]string{"HEAD"}); code != 0 {
			t.Fatalf("runDiff code = %d", code)
		}
	})
	for _, want := range []string{"Including untracked files.", "[blank] = default: 1,", "Executing git diff for 1 file(s)",
		"New untracked file", "two"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in output:\n%s", want, out)
		}
	}
}

func TestDiffTableShowsLineCountsAndVolume(t *testing.T) {
	dir := initTempRepo(t)
	writeRepoFile(t, dir, "README.md", "# Changed\nextra\nmore\n")
	setMockStdin(t, "q\n")
	out := captureOutput(t, func() {
		if code := runDiff(nil); code != 0 {
			t.Fatalf("runDiff code = %d", code)
		}
	})
	for _, want := range []string{"Uncommitted changes found in your working tree", "by path:", "Volume",
		"File Name", "README.md", "Modified", "█"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in output:\n%s", want, out)
		}
	}
	var row string
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "1 ") {
			row = line
		}
	}
	if f := strings.Fields(row); len(f) < 7 || f[5] != "3" || f[6] != "1" {
		t.Fatalf("file row should show +3 -1, got %q", row)
	}
}

func TestDiffStagedShowsOnlyStagedChanges(t *testing.T) {
	dir := initTempRepo(t)
	writeRepoFile(t, dir, "staged.txt", "staged line\n")
	writeRepoFile(t, dir, "README.md", "# Changed but not staged\n")
	writeRepoFile(t, dir, "untracked.txt", "new\n")
	if out, err := exec.Command("git", "-C", dir, "add", "staged.txt").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	writeRepoFile(t, dir, "staged.txt", "staged line\nunstaged line\n")

	var code int
	out := captureOutput(t, func() { code = runDiff([]string{"--no-tip", "--staged", "--no-list"}) })
	if code != 0 || !strings.Contains(out, "Executing git diff for 1 file(s)") || !strings.Contains(out, "+staged line") {
		t.Fatalf("diff --staged = %d\n%s", code, out)
	}
	for _, unwanted := range []string{"README.md", "untracked.txt", "unstaged line"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("diff --staged showed %q, which isn't staged:\n%s", unwanted, out)
		}
	}
	if code := runDiff([]string{"--staged", "--direct"}); code != 2 {
		t.Errorf("--staged --direct = %d, want a usage error", code)
	}
}

func TestDiffComparesAnyTwoCommits(t *testing.T) {
	dir := initTempRepo(t)
	commit := func(file, content, msg string) {
		writeRepoFile(t, dir, file, content)
		if out, err := exec.Command("git", "-C", dir, "add", file).CombinedOutput(); err != nil {
			t.Fatalf("git add: %v\n%s", err, out)
		}
		if out, err := exec.Command("git", "-C", dir, "commit", "-q", "-m", msg).CombinedOutput(); err != nil {
			t.Fatalf("git commit: %v\n%s", err, out)
		}
	}
	commit("one.txt", "first file\n", "add one")
	commit("README.md", "# Hello\nsecond line\n", "extend readme")
	writeRepoFile(t, dir, "one.txt", "an uncommitted edit\n") // must not show up: neither end is the working folder

	check := func(name string, args []string, want, unwanted []string) {
		t.Helper()
		var code int
		out := captureOutput(t, func() { code = runDiff(append([]string{"--no-tip", "--no-list"}, args...)) })
		if code != 0 {
			t.Fatalf("%s: runDiff = %d\n%s", name, code, out)
		}
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: missing %q\n%s", name, w, out)
			}
		}
		for _, u := range unwanted {
			if strings.Contains(out, u) {
				t.Errorf("%s: should not show %q\n%s", name, u, out)
			}
		}
	}
	check("older pair", []string{"HEAD~2..HEAD~1"}, []string{"Executing git diff for 1 file(s)", "+first file"},
		[]string{"second line", "uncommitted edit"})
	check("open-ended range", []string{"HEAD~1.."}, []string{"Executing git diff for 1 file(s)", "+second line"},
		[]string{"first file", "uncommitted edit"})
	// --commits lists newest first; blank answers pick row 2 (from) and row 1 (to)
	setMockStdin(t, "\n\n")
	check("picked", []string{"--commits"}, []string{"Recent commits:", "+second line"}, []string{"uncommitted edit"})

	if code := runDiff([]string{"--staged", "HEAD~1..HEAD"}); code != 2 {
		t.Errorf("--staged with a range = %d, want a usage error", code)
	}
}

func TestDiffVolumeBarSplitsAndMarksBinary(t *testing.T) {
	if ins, del, bin := diffVolumeBar(30, 10, 0, 40, 20); ins != 15 || del != 5 || bin != 0 {
		t.Fatalf("bar = %d %d %d", ins, del, bin)
	}
	if ins, del, bin := diffVolumeBar(0, 0, 2, 40, 20); ins != 0 || del != 0 || bin != 2 {
		t.Fatalf("binary bar = %d %d %d", ins, del, bin)
	}
}
