package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// twoHunkDiff is a file of "line 1".."line 20" where a line was inserted after line 3 and line 17
// was changed, as `git diff` prints it.
const twoHunkDiff = "diff --git a/f.txt b/f.txt\n" +
	"index 1111111..2222222 100644\n" +
	"--- a/f.txt\n" +
	"+++ b/f.txt\n" +
	"@@ -1,6 +1,7 @@\n" +
	" line 1\n line 2\n line 3\n+inserted\n line 4\n line 5\n line 6\n" +
	"@@ -14,7 +15,7 @@ section\n" +
	" line 14\n line 15\n line 16\n-line 17\n+LINE 17\n line 18\n line 19\n line 20\n"

func TestParseUnifiedDiffKeepsWhatPartialStagingNeeds(t *testing.T) {
	raw := twoHunkDiff +
		"diff --git a/crlf.txt b/crlf.txt\n" +
		"new file mode 100644\n" +
		"--- /dev/null\n" +
		"+++ b/crlf.txt\n" +
		"@@ -0,0 +1 @@\n" +
		"+new\r\n" +
		"\\ No newline at end of file\n" +
		"diff --git a/run.sh b/run.sh\n" +
		"old mode 100644\n" +
		"new mode 100755\n" +
		"diff --git a/gone.txt b/gone.txt\n" +
		"deleted file mode 100644\n" +
		"--- a/gone.txt\n" +
		"+++ /dev/null\n" +
		"@@ -1 +0,0 @@\n" +
		"-bye\n"

	files := parseUnifiedDiff(raw)
	if len(files) != 4 {
		t.Fatalf("parsed %d files, want 4", len(files))
	}
	wantHeader := []string{"diff --git a/f.txt b/f.txt", "index 1111111..2222222 100644", "--- a/f.txt", "+++ b/f.txt"}
	if !reflect.DeepEqual(files[0].header, wantHeader) || !files[0].canPickHunks() {
		t.Errorf("header = %q, canPickHunks %v", files[0].header, files[0].canPickHunks())
	}
	if added, removed := files[0].hunks[1].changes(); added != 1 || removed != 1 {
		t.Errorf("changes() = %d added, %d removed; want 1, 1", added, removed)
	}

	added := files[1]
	if !added.isNew || !added.canPickHunks() || added.hunks[0].lines[0].text != "new\r" || !added.hunks[0].lines[0].noNewline {
		t.Errorf("new CRLF file = %#v", added)
	}
	if !files[2].modeChange || files[2].canPickHunks() || len(files[2].header) != 3 {
		t.Errorf("mode change = %#v", files[2])
	}
	if !files[3].isDeleted || files[3].canPickHunks() {
		t.Errorf("deleted file = %#v", files[3])
	}
}

func TestWithHunksRenumbersKeptHunks(t *testing.T) {
	f := parseUnifiedDiff(twoHunkDiff)[0]

	// staging only the second hunk: the inserted line isn't staged, so it starts at 14 on both sides
	got, err := f.withHunks([]int{1}, false)
	if err != nil {
		t.Fatal(err)
	}
	if want := "@@ -14,7 +14,7 @@ section\n"; !strings.Contains(got, want) || strings.Contains(got, "inserted") {
		t.Errorf("forward patch missing %q or kept hunk 1:\n%s", want, got)
	}

	// unstaging only the second hunk: the staging area keeps the inserted line, so the old side moves
	got, err = f.withHunks([]int{1}, true)
	if err != nil {
		t.Fatal(err)
	}
	if want := "@@ -15,7 +15,7 @@ section\n"; !strings.Contains(got, want) {
		t.Errorf("reverse patch missing %q:\n%s", want, got)
	}

	// keeping every hunk (in any order, with repeats) gives back the original patch
	got, err = f.withHunks([]int{1, 0, 1}, false)
	if err != nil || got != twoHunkDiff {
		t.Errorf("all hunks = %q, %v; want the original", got, err)
	}
}

func TestWithHunksRejectsBadChoices(t *testing.T) {
	f := parseUnifiedDiff(twoHunkDiff)[0]
	for _, keep := range [][]int{nil, {2}, {-1}} {
		if _, err := f.withHunks(keep, false); err == nil {
			t.Errorf("withHunks(%v) should fail", keep)
		}
	}
	f.binary = true
	if _, err := f.withHunks([]int{0}, false); err == nil {
		t.Error("a binary file should only be stageable as a whole")
	}
}

func TestSplitHunkMakesOnePiecePerChangeGroup(t *testing.T) {
	raw := "diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n" +
		"@@ -3,8 +3,9 @@\n" +
		" line 3\n line 4\n line 5\n+added A\n line 6\n line 7\n line 8\n-line 9\n+line 9 changed B\n line 10\n"
	whole := parseUnifiedDiff(raw)[0]

	pieces := splitHunk(whole.hunks[0])
	if len(pieces) != 2 {
		t.Fatalf("got %d pieces, want 2", len(pieces))
	}
	ranges := [][4]int{
		{pieces[0].oldStart, pieces[0].oldCount, pieces[0].newStart, pieces[0].newCount},
		{pieces[1].oldStart, pieces[1].oldCount, pieces[1].newStart, pieces[1].newCount},
	}
	if want := [][4]int{{3, 6, 3, 7}, {6, 5, 7, 5}}; !reflect.DeepEqual(ranges, want) {
		t.Errorf("piece ranges = %v, want %v", ranges, want)
	}

	// keeping both pieces joins the shared lines back up into the original hunk
	split := whole
	split.hunks = pieces
	got, err := split.withHunks([]int{0, 1}, false)
	if err != nil || got != raw {
		t.Errorf("joined pieces = %q, %v\nwant %q", got, err, raw)
	}

	if single := splitHunk(pieces[0]); len(single) != 1 {
		t.Errorf("a hunk with one change group split into %d", len(single))
	}
}

// letterLines is "line a\n" .. "line t\n": 20 lines, so changes near the top and bottom land in
// separate hunks.
func letterLines() string {
	var b strings.Builder
	for c := 'a'; c <= 't'; c++ {
		b.WriteString("line " + string(c) + "\n")
	}
	return b.String()
}

// commitFile writes and commits one file in the test repo.
func commitFile(t *testing.T, root, name, content string) {
	t.Helper()
	commitMergeFile(t, root, name, content, "add "+name)
}

func TestApplyPatchStagesAndUnstagesChosenHunks(t *testing.T) {
	root := initTempRepo(t)
	original := letterLines()
	onlySecond := strings.Replace(original, "line q\n", "LINE Q\n", 1)
	commitFile(t, root, "f.txt", original)

	writeRepoFile(t, root, "f.txt", strings.Replace(onlySecond, "line c\n", "line c\ninserted\n", 1))

	files, ok := fileHunks(root, []string{"f.txt"}, false)
	if !ok || len(files) != 1 || len(files[0].hunks) != 2 {
		t.Fatalf("fileHunks = %#v, ok %v", files, ok)
	}
	patch, err := files[0].withHunks([]int{1}, false)
	if err != nil {
		t.Fatal(err)
	}
	if out, ok := applyPatch(root, patch, false); !ok {
		t.Fatalf("staging hunk 2 failed: %s", out)
	}
	if staged, _ := git(root, "show", ":f.txt"); staged != onlySecond {
		t.Errorf("staged version = %q, want only the second change", staged)
	}
	if unstaged, _ := git(root, "diff", "--no-color", "--", "f.txt"); !strings.Contains(unstaged, "+inserted") {
		t.Error("the first change should still be waiting, unstaged, in the file")
	}

	// stage everything, then take only the first hunk back out
	git(root, "add", "f.txt")
	files, ok = fileHunks(root, []string{"f.txt"}, true)
	if !ok || len(files) != 1 || len(files[0].hunks) != 2 {
		t.Fatalf("staged fileHunks = %#v, ok %v", files, ok)
	}
	patch, err = files[0].withHunks([]int{0}, true)
	if err != nil {
		t.Fatal(err)
	}
	if out, ok := applyPatch(root, patch, true); !ok {
		t.Fatalf("unstaging hunk 1 failed: %s", out)
	}
	if staged, _ := git(root, "show", ":f.txt"); staged != onlySecond {
		t.Errorf("after unstaging = %q, want only the second change", staged)
	}
}

func TestIntentToAddLetsNewFilesBeStagedByHunk(t *testing.T) {
	root := initTempRepo(t)
	writeRepoFile(t, root, "new.txt", "a\nb\n")
	if out, ok := git(root, intentToAddArgs([]string{"new.txt"})...); !ok {
		t.Fatalf("add -N failed: %s", out)
	}
	files, ok := fileHunks(root, []string{"new.txt"}, false)
	if !ok || len(files) != 1 || !files[0].isNew || !files[0].canPickHunks() {
		t.Fatalf("new file patch = %#v, ok %v", files, ok)
	}
	patch, err := files[0].withHunks([]int{0}, false)
	if err != nil {
		t.Fatal(err)
	}
	if out, ok := applyPatch(root, patch, false); !ok {
		t.Fatalf("applying new file failed: %s", out)
	}
	if staged, _ := git(root, "show", ":new.txt"); staged != "a\nb\n" {
		t.Errorf("staged new file = %q", staged)
	}
}

func TestRunAddPatchStagesOnlyThePickedHunk(t *testing.T) {
	root := initTempRepo(t)
	original := letterLines()
	onlySecond := strings.Replace(original, "line q\n", "LINE Q\n", 1)
	both := strings.Replace(onlySecond, "line c\n", "line c\ninserted\n", 1)
	commitFile(t, root, "f.txt", original)
	writeRepoFile(t, root, "f.txt", both)

	// file 1 (f.txt; README.md is unchanged), then hunk 2
	code, out := runQuiet(t, "1\n2\n", runAdd, "-p")
	if code != 0 {
		t.Fatalf("runAdd -p = %d\n%s", code, out)
	}
	if staged, _ := git(root, "show", ":f.txt"); staged != onlySecond {
		t.Errorf("staged = %q, want only the second change\n%s", staged, out)
	}
	if got := readFile(t, root, "f.txt"); got != both {
		t.Errorf("the file on disk changed: %q", got)
	}
}

func TestRunAddPatchSplitsAHunk(t *testing.T) {
	root := initTempRepo(t)
	original := letterLines()
	commitFile(t, root, "f.txt", original)
	// two changes close together make one hunk with two groups of changes
	writeRepoFile(t, root, "f.txt", strings.NewReplacer("line e\n", "line e\nadded A\n", "line i\n", "line I\n").Replace(original))

	code, out := runQuiet(t, "1\ns\n2\n", runAdd, "-p")
	if code != 0 {
		t.Fatalf("runAdd -p = %d\n%s", code, out)
	}
	if staged, _ := git(root, "show", ":f.txt"); staged != strings.Replace(original, "line i\n", "line I\n", 1) {
		t.Errorf("staged = %q, want only the second piece\n%s", staged, out)
	}
}

func TestRunAddPatchPutsBackNewFilesNotPicked(t *testing.T) {
	root := initTempRepo(t)
	writeRepoFile(t, root, "README.md", "# Changed\n")
	writeRepoFile(t, root, "new.txt", "brand new\n")

	// all files; git lists README.md's hunk (1) before new.txt's (2); pick only README.md's
	code, out := runQuiet(t, "a\n1\n", runAdd, "-p")
	if code != 0 {
		t.Fatalf("runAdd -p = %d\n%s", code, out)
	}
	raw, _ := git(root, "status", "--porcelain=v1", "-z")
	want := []entry{{code: "M ", path: "README.md"}, {code: "??", path: "new.txt"}}
	if got := parseStatus(raw); !reflect.DeepEqual(got, want) {
		t.Errorf("status = %+v, want %+v\n%s", got, want, out)
	}
}

func TestRunAddPatchStagesDeletionAsWholeFile(t *testing.T) {
	root := initTempRepo(t)
	if err := os.Remove(filepath.Join(root, "README.md")); err != nil {
		t.Fatal(err)
	}
	code, out := runQuiet(t, "1\n1\n", runAdd, "-p")
	if code != 0 || !strings.Contains(out, "whole file only (deleted file)") {
		t.Fatalf("runAdd -p = %d\n%s", code, out)
	}
	raw, _ := git(root, "status", "--porcelain=v1", "-z")
	if got := parseStatus(raw); len(got) != 1 || got[0].code != "D " {
		t.Errorf("status = %+v, want README.md staged as deleted", got)
	}
}

func TestRunUnstagePatchUnstagesOnlyThePickedHunk(t *testing.T) {
	root := initTempRepo(t)
	original := letterLines()
	onlySecond := strings.Replace(original, "line q\n", "LINE Q\n", 1)
	commitFile(t, root, "f.txt", original)
	writeRepoFile(t, root, "f.txt", strings.Replace(onlySecond, "line c\n", "line c\ninserted\n", 1))
	git(root, "add", "f.txt")

	code, out := runQuiet(t, "1\n1\n", runUnstage, "-p")
	if code != 0 {
		t.Fatalf("runUnstage -p = %d\n%s", code, out)
	}
	if staged, _ := git(root, "show", ":f.txt"); staged != onlySecond {
		t.Errorf("staged = %q, want only the second change left\n%s", staged, out)
	}
}

func readFile(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}