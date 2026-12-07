package git

import (
	"slices"
	"testing"
	"time"
)

// sampleBlame is `git blame --porcelain` output for a three-line file: two lines from the first
// (boundary) commit, then one from the second. Git describes each commit in full only the first
// time it appears. It is real output, except that the second commit was given a different author,
// time zone and filename (as after a rename) so those can be told apart.
const sampleBlame = "6ba46be3b2b304e79d3e6d3850c23df1485d37cf 1 1 2\n" +
	"author Ann Example\n" +
	"author-mail <ann@example.com>\n" +
	"author-time 1796597122\n" +
	"author-tz +1300\n" +
	"committer Ann Example\n" +
	"committer-mail <ann@example.com>\n" +
	"committer-time 1796597122\n" +
	"committer-tz +1300\n" +
	"summary first commit\n" +
	"boundary\n" +
	"filename a.txt\n" +
	"\tone\n" +
	"6ba46be3b2b304e79d3e6d3850c23df1485d37cf 2 2\n" +
	"\ttwo\n" +
	"c8e77e68174d450b49eca21a74bf44f86e4c7cbb 3 3 1\n" +
	"author Bob\n" +
	"author-mail <bob@example.com>\n" +
	"author-time 1796600000\n" +
	"author-tz -0530\n" +
	"committer Bob\n" +
	"committer-mail <bob@example.com>\n" +
	"committer-time 1796600000\n" +
	"committer-tz -0530\n" +
	"summary second\n" +
	"previous 6ba46be3b2b304e79d3e6d3850c23df1485d37cf a.txt\n" +
	"filename old.txt\n" +
	"\tthree\n"

func TestParseBlamePorcelain(t *testing.T) {
	lines := parseBlamePorcelain(sampleBlame)
	if len(lines) != 3 {
		t.Fatalf("parseBlamePorcelain() returned %d lines, want 3: %+v", len(lines), lines)
	}

	type lineWant struct {
		hash     string
		origLine int
		final    int
		filename string
		text     string
	}
	wantLines := []lineWant{
		{"6ba46be3b2b304e79d3e6d3850c23df1485d37cf", 1, 1, "a.txt", "one"},
		{"6ba46be3b2b304e79d3e6d3850c23df1485d37cf", 2, 2, "a.txt", "two"},
		{"c8e77e68174d450b49eca21a74bf44f86e4c7cbb", 3, 3, "old.txt", "three"},
	}
	for i, w := range wantLines {
		l := lines[i]
		if l.Commit == nil || l.Commit.Hash != w.hash || l.origLine != w.origLine || l.FinalLine != w.final ||
			l.Filename != w.filename || l.Text != w.text {
			t.Errorf("line %d = %+v (commit %+v), want %+v", i, l, l.Commit, w)
		}
	}
	if lines[0].Commit != lines[1].Commit {
		t.Error("lines from the same commit should share one *BlameCommit")
	}

	first := lines[0].Commit
	if first.Author.Name != "Ann Example" || first.Author.Email != "ann@example.com" ||
		first.committer.Name != "Ann Example" || first.committer.Email != "ann@example.com" ||
		first.Summary != "first commit" || !first.boundary {
		t.Errorf("first commit = %+v", *first)
	}
	if !first.Author.When.Equal(time.Unix(1796597122, 0)) {
		t.Errorf("first author time = %v", first.Author.When)
	}
	if _, offset := first.Author.When.Zone(); offset != 13*3600 {
		t.Errorf("first author time zone offset = %d, want +13:00", offset)
	}

	second := lines[2].Commit
	if second.Author.Name != "Bob" || second.Summary != "second" || second.boundary {
		t.Errorf("second commit = %+v", *second)
	}
	if _, offset := second.committer.When.Zone(); offset != -(5*3600 + 30*60) {
		t.Errorf("second committer time zone offset = %d, want -05:30", offset)
	}
}

func TestBlameCommitIsUncommitted(t *testing.T) {
	tests := []struct {
		name   string
		commit *BlameCommit
		want   bool
	}{
		{"working tree line", &BlameCommit{Hash: "0000000000000000000000000000000000000000"}, true},
		{"committed line", &BlameCommit{Hash: "6ba46be3b2b304e79d3e6d3850c23df1485d37cf"}, false},
		{"no hash", &BlameCommit{}, false},
		{"no commit", nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.commit.IsUncommitted(); got != tc.want {
				t.Errorf("IsUncommitted() = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestGroupBlame(t *testing.T) {
	a, b := &BlameCommit{Hash: "a"}, &BlameCommit{Hash: "b"}
	lines := []BlameLine{
		{Commit: a, FinalLine: 1},
		{Commit: a, FinalLine: 2},
		{Commit: b, FinalLine: 3},
		{Commit: b, FinalLine: 5}, // same commit, but not the next line
		{Commit: a, FinalLine: 6},
	}
	type blockWant struct {
		commit *BlameCommit
		start  int
		end    int
		lines  int
	}
	want := []blockWant{{a, 1, 2, 2}, {b, 3, 3, 1}, {b, 5, 5, 1}, {a, 6, 6, 1}}

	blocks := GroupBlame(lines)
	if len(blocks) != len(want) {
		t.Fatalf("GroupBlame() returned %d blocks, want %d: %+v", len(blocks), len(want), blocks)
	}
	for i, w := range want {
		got := blocks[i]
		if got.Commit != w.commit || got.startLine != w.start || got.EndLine != w.end || len(got.Lines) != w.lines {
			t.Errorf("block %d = %s lines %d-%d (%d lines), want %s lines %d-%d (%d lines)",
				i, got.Commit.Hash, got.startLine, got.EndLine, len(got.Lines), w.commit.Hash, w.start, w.end, w.lines)
		}
	}
}

func TestBlameRequestArgs(t *testing.T) {
	tests := []struct {
		name string
		req  BlameRequest
		want []string
	}{
		{"whole file", BlameRequest{Path: "a.go"}, []string{"blame", "--porcelain", "--", "a.go"}},
		{
			"everything",
			BlameRequest{Revision: "HEAD~1", Path: "a.go", LineStart: 5, LineEnd: 9, IgnoreWhitespace: true, DetectMoves: true},
			[]string{"blame", "--porcelain", "-w", "-M", "-C", "-L", "5,9", "HEAD~1", "--", "a.go"},
		},
		{"to the end", BlameRequest{Path: "a.go", LineStart: 5}, []string{"blame", "--porcelain", "-L", "5,", "--", "a.go"}},
		{"from the top", BlameRequest{Path: "a.go", LineEnd: 9}, []string{"blame", "--porcelain", "-L", "1,9", "--", "a.go"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.req.Args(); !slices.Equal(got, tc.want) {
				t.Errorf("Args() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestUnixTime(t *testing.T) {
	if got := UnixTime("1796597122"); !got.Equal(time.Unix(1796597122, 0)) {
		t.Errorf("UnixTime() = %v", got)
	}
	if got := UnixTime("not a number"); !got.IsZero() {
		t.Errorf("UnixTime(bad) = %v, want the zero time", got)
	}
}
