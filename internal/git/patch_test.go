package git

import (
	"reflect"
	"strings"
	"testing"
)

// samplePatch is real `git diff --cached -M` output (run with patchFormatArgs) covering the cases
// parseUnifiedDiff has to tell apart. gone.txt's removed line was changed by hand to "-- not a
// header", so it reads "--- not a header" in the patch: the parser must count it as a removed line
// rather than a "---" file header.
const samplePatch = `diff --git a/a.txt b/a.txt
index 624b469..8abb7e8 100644
--- a/a.txt
+++ b/a.txt
@@ -1,5 +1,6 @@
 line 1
 line 2
+inserted
 line 3
 line 4
 line 5
@@ -8,5 +9,5 @@ line 7
 line 8
 line 9
 line 10
-line 11
+eleven
 line 12
diff --git a/added.txt b/added.txt
new file mode 100644
index 0000000..cda2e30
--- /dev/null
+++ b/added.txt
@@ -0,0 +1 @@
+-- a/x
diff --git a/bin.dat b/bin.dat
index eaf36c1..f75c32a 100644
Binary files a/bin.dat and b/bin.dat differ
diff --git a/gone.txt b/gone.txt
deleted file mode 100644
index b023018..0000000
--- a/gone.txt
+++ /dev/null
@@ -1 +0,0 @@
--- not a header
diff --git a/old name.txt b/new name.txt
similarity index 100%
rename from old name.txt
rename to new name.txt
diff --git a/nonl.txt b/nonl.txt
index 1b32298..6e94b48 100644
--- a/nonl.txt
+++ b/nonl.txt
@@ -1,2 +1,2 @@
 x
-y
\ No newline at end of file
+z
\ No newline at end of file
`

func ctx(text string, oldNo, newNo int) DiffLine {
	return DiffLine{Kind: LineContext, Text: text, oldNo: oldNo, newNo: newNo}
}

func add(text string, newNo int) DiffLine {
	return DiffLine{Kind: LineAdded, Text: text, newNo: newNo}
}

func del(text string, oldNo int) DiffLine {
	return DiffLine{Kind: LineRemoved, Text: text, oldNo: oldNo}
}

func TestParseUnifiedDiff(t *testing.T) {
	want := []FilePatch{
		{
			GitPath: GitPath{Path: "a.txt"},
			Header:  []string{"diff --git a/a.txt b/a.txt", "index 624b469..8abb7e8 100644", "--- a/a.txt", "+++ b/a.txt"},
			Hunks: []DiffHunk{
				{
					oldStart: 1, oldCount: 5, newStart: 1, newCount: 6,
					Lines: []DiffLine{
						ctx("line 1", 1, 1), ctx("line 2", 2, 2), add("inserted", 3),
						ctx("line 3", 3, 4), ctx("line 4", 4, 5), ctx("line 5", 5, 6),
					},
				},
				{
					oldStart: 8, oldCount: 5, newStart: 9, newCount: 5, section: "line 7",
					Lines: []DiffLine{
						ctx("line 8", 8, 9), ctx("line 9", 9, 10), ctx("line 10", 10, 11),
						del("line 11", 11), add("eleven", 12), ctx("line 12", 12, 13),
					},
				},
			},
		},
		// "@@ -0,0 +1 @@": a missing count means 1
		{
			GitPath: GitPath{Path: "added.txt"},
			Header:  []string{"diff --git a/added.txt b/added.txt", "new file mode 100644", "index 0000000..cda2e30", "--- /dev/null", "+++ b/added.txt"},
			IsNew:   true,
			Hunks:   []DiffHunk{{oldStart: 0, oldCount: 0, newStart: 1, newCount: 1, Lines: []DiffLine{add("-- a/x", 1)}}},
		},
		{
			GitPath: GitPath{Path: "bin.dat"},
			Header:  []string{"diff --git a/bin.dat b/bin.dat", "index eaf36c1..f75c32a 100644", "Binary files a/bin.dat and b/bin.dat differ"},
			Binary:  true,
		},
		{
			// "+++ /dev/null" has no name, so the path comes from the "---" line
			GitPath:   GitPath{Path: "gone.txt"},
			Header:    []string{"diff --git a/gone.txt b/gone.txt", "deleted file mode 100644", "index b023018..0000000", "--- a/gone.txt", "+++ /dev/null"},
			IsDeleted: true,
			Hunks:     []DiffHunk{{oldStart: 1, oldCount: 1, newStart: 0, newCount: 0, Lines: []DiffLine{del("-- not a header", 1)}}},
		},
		{
			GitPath: GitPath{Path: "new name.txt", Orig: "old name.txt"},
			Header:  []string{"diff --git a/old name.txt b/new name.txt", "similarity index 100%", "rename from old name.txt", "rename to new name.txt"},
		},
		{
			GitPath: GitPath{Path: "nonl.txt"},
			Header:  []string{"diff --git a/nonl.txt b/nonl.txt", "index 1b32298..6e94b48 100644", "--- a/nonl.txt", "+++ b/nonl.txt"},
			Hunks: []DiffHunk{{
				oldStart: 1, oldCount: 2, newStart: 1, newCount: 2,
				Lines: []DiffLine{
					ctx("x", 1, 1),
					{Kind: LineRemoved, Text: "y", oldNo: 2, NoNewline: true},
					{Kind: LineAdded, Text: "z", newNo: 2, NoNewline: true},
				},
			}},
		},
	}

	got := parseUnifiedDiff(samplePatch)
	if len(got) != len(want) {
		t.Fatalf("parseUnifiedDiff() returned %d files, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("file %d (%s):\ngot  %+v\nwant %+v", i, want[i].Path, got[i], want[i])
		}
	}
}

func TestParseUnifiedDiffSkipsTextBeforeTheFirstFile(t *testing.T) {
	raw := "commit abc1234\nAuthor: Ann <a@x>\n\n    --- not a header\n\n" +
		"diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-a\n+b\n"
	got := parseUnifiedDiff(raw)
	if len(got) != 1 || got[0].Path != "a.txt" || len(got[0].Hunks) != 1 {
		t.Fatalf("parseUnifiedDiff() = %+v, want just a.txt with one hunk", got)
	}
}

func TestPathFromDiffGitLine(t *testing.T) {
	tests := []struct {
		name string
		rest string
		want string
	}{
		{"same name", "a/a.txt b/a.txt", "a.txt"},
		{"spaces in the name", "a/dir/x y.txt b/dir/x y.txt", "dir/x y.txt"},
		{"b/ inside the name", "a/x b/y b/x b/y", "x b/y"},
		{"rename to a name of the same length", "a/old.txt b/new.txt", ""},
		{"rename", "a/old.txt b/newer.txt", ""},
		{"quoted names are read from ---/+++ instead", `"a/caf\303\251" "b/caf\303\251"`, ""},
		{"empty names", "a/ b/", ""},
		{"empty", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := pathFromDiffGitLine(tc.rest); got != tc.want {
				t.Errorf("pathFromDiffGitLine(%q) = %q, want %q", tc.rest, got, tc.want)
			}
		})
	}
}

func TestPatchHeaderPath(t *testing.T) {
	tests := []struct {
		field, prefix string
		want          string
	}{
		{"a/a.txt", "a/", "a.txt"},
		{"b/new name.txt\t", "b/", "new name.txt"}, // git adds a tab after names with spaces
		{`"a/caf\303\251.txt"`, "a/", "café.txt"},
		{"/dev/null", "b/", ""},
	}
	for _, tc := range tests {
		if got := patchHeaderPath(tc.field, tc.prefix); got != tc.want {
			t.Errorf("patchHeaderPath(%q, %q) = %q, want %q", tc.field, tc.prefix, got, tc.want)
		}
	}
}

func TestUnquoteGitPath(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"plain.txt", "plain.txt"},
		{`"caf\303\251.txt"`, "café.txt"},
		{`"tab\there"`, "tab\there"},
		{`"say \"hi\""`, `say "hi"`},
		{`"unterminated`, `"unterminated`}, // not valid quoting: left alone
	}
	for _, tc := range tests {
		if got := unquoteGitPath(tc.in); got != tc.want {
			t.Errorf("unquoteGitPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCanPickHunks(t *testing.T) {
	hunks := []DiffHunk{{oldStart: 1, oldCount: 1, newStart: 1, newCount: 1}}
	tests := []struct {
		name string
		file FilePatch
		want bool
	}{
		{"modified", FilePatch{Hunks: hunks}, true},
		{"new file", FilePatch{IsNew: true, Hunks: hunks}, true},
		{"no hunks", FilePatch{}, false},
		{"binary", FilePatch{Binary: true, Hunks: hunks}, false},
		{"deleted", FilePatch{IsDeleted: true, Hunks: hunks}, false},
		{"renamed", FilePatch{GitPath: GitPath{Path: "b", Orig: "a"}, Hunks: hunks}, false},
		{"mode change", FilePatch{ModeChange: true, Hunks: hunks}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.file.CanPickHunks(); got != tc.want {
				t.Errorf("CanPickHunks() = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestHunkChangesAndCounts(t *testing.T) {
	h := parseUnifiedDiff(samplePatch)[0].Hunks[1]
	if added, removed := h.Changes(); added != 1 || removed != 1 {
		t.Errorf("Changes() = %d, %d; want 1, 1", added, removed)
	}
	if oldCount, newCount := h.counts(); oldCount != 5 || newCount != 5 {
		t.Errorf("counts() = %d, %d; want 5, 5", oldCount, newCount)
	}
}

// splittable is a file with one hunk holding two groups of changes: line 2 becomes two lines,
// and line 5 changes.
const splittable = `diff --git a/s.txt b/s.txt
index 1111111..2222222 100644
--- a/s.txt
+++ b/s.txt
@@ -1,6 +1,7 @@ func f
 a
-b
+B
+B2
 c
 d
-e
+E
 f
`

const splittableHeader = "diff --git a/s.txt b/s.txt\nindex 1111111..2222222 100644\n--- a/s.txt\n+++ b/s.txt\n"

func TestSplitHunk(t *testing.T) {
	h := parseUnifiedDiff(splittable)[0].Hunks[0]
	want := []DiffHunk{
		{
			oldStart: 1, oldCount: 4, newStart: 1, newCount: 5, section: "func f",
			Lines: []DiffLine{ctx("a", 1, 1), del("b", 2), add("B", 2), add("B2", 3), ctx("c", 3, 4), ctx("d", 4, 5)},
		},
		{
			// the unchanged lines c and d sit between the two groups, so both pieces have them
			oldStart: 3, oldCount: 4, newStart: 4, newCount: 4, section: "func f",
			Lines: []DiffLine{ctx("c", 3, 4), ctx("d", 4, 5), del("e", 5), add("E", 6), ctx("f", 6, 7)},
		},
	}
	if got := SplitHunk(h); !reflect.DeepEqual(got, want) {
		t.Errorf("SplitHunk() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestSplitHunkWithOneGroupIsUnchanged(t *testing.T) {
	h := parseUnifiedDiff(samplePatch)[0].Hunks[1]
	if got := SplitHunk(h); len(got) != 1 || !reflect.DeepEqual(got[0], h) {
		t.Errorf("SplitHunk() = %+v, want the hunk unchanged", got)
	}
}

func TestWithHunks(t *testing.T) {
	sample := parseUnifiedDiff(samplePatch)
	aHeader := strings.Join(sample[0].Header, "\n") + "\n"
	firstHunk := "@@ -1,5 +1,6 @@\n line 1\n line 2\n+inserted\n line 3\n line 4\n line 5\n"
	secondHunkBody := " line 8\n line 9\n line 10\n-line 11\n+eleven\n line 12\n"

	split := parseUnifiedDiff(splittable)[0]
	split.Hunks = SplitHunk(split.Hunks[0])

	tests := []struct {
		name    string
		file    FilePatch
		keep    []int
		reverse bool
		want    string
	}{
		{
			name: "every hunk is written as git wrote it",
			file: sample[0],
			keep: []int{0, 1},
			want: aHeader + firstHunk + "@@ -8,5 +9,5 @@ line 7\n" + secondHunkBody,
		},
		{
			name: "order and repeats in the choice don't matter",
			file: sample[0],
			keep: []int{1, 0, 1},
			want: aHeader + firstHunk + "@@ -8,5 +9,5 @@ line 7\n" + secondHunkBody,
		},
		{
			// without the inserted line above it, the hunk is still at line 8 once staged
			name: "staging a later hunk alone moves its new start",
			file: sample[0],
			keep: []int{1},
			want: aHeader + "@@ -8,5 +8,5 @@ line 7\n" + secondHunkBody,
		},
		{
			// the staged copy already has the inserted line, so its new start stays at 9
			name:    "unstaging a later hunk alone moves its old start",
			file:    sample[0],
			keep:    []int{1},
			reverse: true,
			want:    aHeader + "@@ -9,5 +9,5 @@ line 7\n" + secondHunkBody,
		},
		{
			name: "a new file keeps its empty old side",
			file: sample[1],
			keep: []int{0},
			want: strings.Join(sample[1].Header, "\n") + "\n" + "@@ -0,0 +1 @@\n+-- a/x\n",
		},
		{
			name: "no newline markers are written back",
			file: sample[5],
			keep: []int{0},
			want: strings.Join(sample[5].Header, "\n") + "\n" +
				"@@ -1,2 +1,2 @@\n x\n-y\n" + noNewlineMarker + "\n+z\n" + noNewlineMarker + "\n",
		},
		{
			name: "both split pieces join back into the original hunk",
			file: split,
			keep: []int{0, 1},
			want: splittable,
		},
		{
			name: "staging the second split piece alone",
			file: split,
			keep: []int{1},
			want: splittableHeader + "@@ -3,4 +3,4 @@ func f\n c\n d\n-e\n+E\n f\n",
		},
		{
			name:    "unstaging the second split piece alone",
			file:    split,
			keep:    []int{1},
			reverse: true,
			want:    splittableHeader + "@@ -4,4 +4,4 @@ func f\n c\n d\n-e\n+E\n f\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.file.withHunks(tc.keep, tc.reverse)
			if err != nil {
				t.Fatalf("withHunks(%v, %t) error: %v", tc.keep, tc.reverse, err)
			}
			if got != tc.want {
				t.Errorf("withHunks(%v, %t) =\n%s\nwant\n%s", tc.keep, tc.reverse, got, tc.want)
			}
		})
	}
}

func TestWithHunksDoesNotChangeTheFile(t *testing.T) {
	split := parseUnifiedDiff(splittable)[0]
	split.Hunks = SplitHunk(split.Hunks[0])
	before := len(split.Hunks[0].Lines)
	if _, err := split.withHunks([]int{0, 1}, false); err != nil {
		t.Fatal(err)
	}
	if after := len(split.Hunks[0].Lines); after != before {
		t.Errorf("joining pieces changed the first piece from %d lines to %d", before, after)
	}
}

func TestWithHunksErrors(t *testing.T) {
	sample := parseUnifiedDiff(samplePatch)
	tests := []struct {
		name string
		file FilePatch
		keep []int
		want string
	}{
		{"nothing chosen", sample[0], nil, "no hunks were chosen for 'a.txt'"},
		{"past the last hunk", sample[0], []int{2}, "hunk 3 doesn't exist; 'a.txt' has 2"},
		{"binary file", sample[2], []int{0}, "'bin.dat' can only be staged as a whole file"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.file.withHunks(tc.keep, false)
			if err == nil || err.Error() != tc.want {
				t.Errorf("withHunks(%v) error = %v, want %q", tc.keep, err, tc.want)
			}
		})
	}
}

func TestShiftedStart(t *testing.T) {
	tests := []struct {
		name                             string
		start, count, otherCount, offset int
		want                             int
	}{
		{"lines on both sides", 8, 5, 5, 0, 8},
		{"moved by earlier hunks", 8, 5, 5, 1, 9},
		{"insertion: no lines on the kept side", 0, 0, 1, 0, 1},
		{"removal: no lines on the other side", 5, 1, 0, 0, 4},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := shiftedStart(tc.start, tc.count, tc.otherCount, tc.offset); got != tc.want {
				t.Errorf("shiftedStart(%d, %d, %d, %d) = %d, want %d",
					tc.start, tc.count, tc.otherCount, tc.offset, got, tc.want)
			}
		})
	}
}

func TestHunkRange(t *testing.T) {
	tests := []struct {
		start, count int
		want         string
	}{
		{10, 4, "10,4"},
		{10, 1, "10"},
		{0, 0, "0,0"},
	}
	for _, tc := range tests {
		if got := hunkRange(tc.start, tc.count); got != tc.want {
			t.Errorf("hunkRange(%d, %d) = %q, want %q", tc.start, tc.count, got, tc.want)
		}
	}
}

func TestHunkRows(t *testing.T) {
	sample := parseUnifiedDiff(samplePatch)
	files := []FilePatch{sample[0], sample[2], sample[1]} // two hunks, binary, new file
	want := []HunkRow{{File: 0, Hunk: 0}, {File: 0, Hunk: 1}, {File: 1, Hunk: -1}, {File: 2, Hunk: 0}}
	if got := HunkRows(files); !reflect.DeepEqual(got, want) {
		t.Errorf("HunkRows() = %v, want %v", got, want)
	}
}

func TestHunkLines(t *testing.T) {
	tests := []struct {
		name string
		hunk DiffHunk
		want string
	}{
		{"several lines", DiffHunk{newStart: 10, newCount: 5}, "10-14"},
		{"one line", DiffHunk{newStart: 7, newCount: 1}, "7"},
		{"only removes lines", DiffHunk{newStart: 4, newCount: 0}, "after 4"},
		{"removes the first lines", DiffHunk{newStart: 0, newCount: 0}, "at the start"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := HunkLines(tc.hunk); got != tc.want {
				t.Errorf("HunkLines() = %q, want %q", got, tc.want)
			}
		})
	}
}
