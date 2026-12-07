package commands

import (
	"ezgit/internal/git"
	"ezgit/internal/ui"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDiffSplitPath(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		wantName string
		wantDir  string
	}{
		{"file at the root", "README.md", "README.md", "."},
		{"file in a folder", "src/util/strings.go", "strings.go", "src/util"},
		{"Windows separators", `src\util\strings.go`, "strings.go", "src/util"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name, dir := diffSplitPath(tt.path)
			if name != tt.wantName || dir != tt.wantDir {
				t.Errorf("diffSplitPath(%q) = (%q, %q), want (%q, %q)", tt.path, name, dir, tt.wantName, tt.wantDir)
			}
		})
	}
}

func TestFilterDiffFiles(t *testing.T) {
	files := []git.FileDelta{
		{Path: "README.md"},
		{Path: "src/main.go"},
		{Path: "src/util/strings.go"},
		{Path: "docs/guide.md"},
	}
	tests := []struct {
		name   string
		filter string
		want   []string
	}{
		{"blank filter keeps every file", "  ",
			[]string{"README.md", "src/main.go", "src/util/strings.go", "docs/guide.md"}},
		{"text in the file name", "main", []string{"src/main.go"}},
		{"text in the folder", "util", []string{"src/util/strings.go"}},
		{"a folder holding several files", "src", []string{"src/main.go", "src/util/strings.go"}},
		{"case is ignored", "readme", []string{"README.md"}},
		{"wildcards", "*.md", []string{"README.md", "docs/guide.md"}},
		{"no match", "zzz", nil},
		{"folder and name together as one path", "src/main", []string{"src/main.go"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, f := range filterDiffFiles(files, tt.filter) {
				got = append(got, f.Path)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("filterDiffFiles(files, %q) = %q, want %q", tt.filter, got, tt.want)
			}
		})
	}
}

func TestDiffCommitRange(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		from, to string
		ok       bool
	}{
		{"two commits", "abc1234..def5678", "abc1234", "def5678", true},
		{"a missing end is HEAD", "v1.0..", "v1.0", "HEAD", true},
		{"a missing start is HEAD", "..main", "HEAD", "main", true},
		{"dots inside the names", "v1.0..v2.0", "v1.0", "v2.0", true},
		{"three dots is not a range", "main...feature", "", "", false},
		{"a branch name", "main", "", "", false},
		{"empty", "", "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			from, to, ok := diffCommitRange(tt.text)
			if from != tt.from || to != tt.to || ok != tt.ok {
				t.Errorf("diffCommitRange(%q) = (%q, %q, %v), want (%q, %q, %v)",
					tt.text, from, to, ok, tt.from, tt.to, tt.ok)
			}
		})
	}
}

func TestCommitsComparison(t *testing.T) {
	got := commitsComparison("abc1234", "def5678")
	if want := []string{"abc1234", "def5678"}; !slices.Equal(got.scope, want) {
		t.Errorf("scope = %q, want %q", got.scope, want)
	}
	if want := "abc1234 def5678"; got.text != want {
		t.Errorf("text = %q, want %q", got.text, want)
	}
	// the dates come from the commits on either side since the two histories split
	if want := []string{"abc1234...def5678"}; !slices.Equal(got.logArgs, want) {
		t.Errorf("logArgs = %q, want %q", got.logArgs, want)
	}
	if !got.commits {
		t.Error("commits = false, want true")
	}
}

func TestDiffComparisonFor(t *testing.T) {
	tests := []struct {
		name            string
		working, direct bool
		wantScope       []string
		wantLabel       string
	}{
		{"uncommitted changes", true, false, []string{"HEAD"}, "HEAD"},
		{"uncommitted changes win over --direct", true, true, []string{"HEAD"}, "HEAD"},
		{"the two branch tips", false, true, []string{"main", "HEAD"}, "main"},
		{"this branch since it split from main", false, false, []string{"main...HEAD"}, "main"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := diffComparisonFor(tt.working, tt.direct, "main")
			if !slices.Equal(got.scope, tt.wantScope) {
				t.Errorf("scope = %q, want %q", got.scope, tt.wantScope)
			}
			// text is the scope as it appears in the echoed git diff command
			if want := strings.Join(tt.wantScope, " "); got.text != want {
				t.Errorf("text = %q, want %q", got.text, want)
			}
			if got.label != tt.wantLabel {
				t.Errorf("label = %q, want %q", got.label, tt.wantLabel)
			}
		})
	}
	// a branch's Latest Commit dates come from the commits it has that main doesn't
	got := diffComparisonFor(false, false, "main")
	if want := []string{"main..HEAD"}; !slices.Equal(got.logArgs, want) {
		t.Errorf("branch comparison logArgs = %q, want %q", got.logArgs, want)
	}
	// --direct compares the tips directly, so either side may have new commits: dates come from
	// what's unique to each side (main...HEAD), not each side's whole history (main HEAD)
	direct := diffComparisonFor(false, true, "main")
	if want := []string{"main...HEAD"}; !slices.Equal(direct.logArgs, want) {
		t.Errorf("--direct logArgs = %q, want %q", direct.logArgs, want)
	}
}

func TestDiffLatestDates(t *testing.T) {
	// real `git log main..HEAD --format=__DATE__%aI --name-only` output, newest commit first; the
	// merge commit on the 6th changed no files of its own
	gitLog := "__DATE__2026-12-07T11:45:22+13:00\n" +
		"\n" +
		"café.txt\n" +
		"__DATE__2026-12-06T09:00:00+13:00\n" +
		"__DATE__2026-12-04T12:00:00Z\n" +
		"\n" +
		"a.txt\n" +
		"__DATE__2026-12-03T11:00:00-05:30\n" +
		"\n" +
		"café.txt\n" +
		"dir/b.txt\n" +
		"dir/new.txt\n" +
		"gone.txt\n"
	unreadable := "__DATE__yesterday\n" +
		"\n" +
		"lost.txt\n" +
		"__DATE__2026-12-04T12:00:00Z\n" +
		"\n" +
		"a.txt\n"
	// Git always C-quotes a path containing a tab or a double-quote, regardless of core.quotePath.
	quoted := "__DATE__2026-12-04T12:00:00Z\n" +
		"\n" +
		`"weird\tname.txt"` + "\n" +
		`"dir/quote\"d.txt"` + "\n"
	fourth := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	third := time.Date(2026, 12, 3, 16, 30, 0, 0, time.UTC) // 11:00 at -05:30
	tests := []struct {
		name string
		raw  string
		want map[string]time.Time
	}{
		{"each file gets its newest commit's date", gitLog, map[string]time.Time{
			"café.txt":    time.Date(2026, 12, 6, 22, 45, 22, 0, time.UTC), // 11:45:22 on the 7th at +13:00
			"a.txt":       fourth,
			"dir/b.txt":   third,
			"dir/new.txt": third,
			"gone.txt":    third,
		}},
		{"files under an unreadable date are skipped", unreadable, map[string]time.Time{"a.txt": fourth}},
		{"no commits", "", map[string]time.Time{}},
		{"quoted names (containing a tab or a double-quote) are unquoted", quoted, map[string]time.Time{
			"weird\tname.txt":  fourth,
			"dir/quote\"d.txt": fourth,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := diffLatestDates(tt.raw)
			if len(got) != len(tt.want) {
				t.Errorf("diffLatestDates() has %d paths, want %d: %v", len(got), len(tt.want), got)
			}
			for path, want := range tt.want {
				if !got[path].Equal(want) {
					t.Errorf("date for %q = %v, want %v", path, got[path], want)
				}
			}
		})
	}
}

func TestDiffSortFiles(t *testing.T) {
	files := []git.FileDelta{
		{Dir: "src", FileName: "b.go"},
		{Dir: ".", FileName: "README.md"},
		{Dir: "docs", FileName: "Z.md"},
		{Dir: "src", FileName: "A.go"},
		{Dir: "Docs", FileName: "a.md"},
	}
	diffSortFiles(files)
	var got []string
	for _, f := range files {
		got = append(got, f.Dir+"/"+f.FileName)
	}
	// folder first, then file name, both ignoring case
	want := []string{"./README.md", "Docs/a.md", "docs/Z.md", "src/A.go", "src/b.go"}
	if !slices.Equal(got, want) {
		t.Errorf("diffSortFiles() order = %q, want %q", got, want)
	}
}

func TestDiffDefaultIndices(t *testing.T) {
	older := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	newer := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	newerNZ := newer.In(time.FixedZone("NZDT", 13*60*60))
	tests := []struct {
		name  string
		dates []time.Time
		want  []string
	}{
		{"the newest file", []time.Time{older, newer, older}, []string{"2"}},
		{"every file sharing the newest date", []time.Time{newer, older, newer}, []string{"1", "3"}},
		{"the same moment in another time zone", []time.Time{newer, older, newerNZ}, []string{"1", "3"}},
		{"no files", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := make([]git.FileDelta, len(tt.dates))
			for i, d := range tt.dates {
				files[i].Date = d
			}
			if got := diffDefaultIndices(files); !slices.Equal(got, tt.want) {
				t.Errorf("diffDefaultIndices(%v) = %q, want %q", tt.dates, got, tt.want)
			}
		})
	}
}

func TestDiffVolumeBar(t *testing.T) {
	tests := []struct {
		name      string
		ins, del  int
		binaries  int
		maxVolume int
		want      [3]int // insertion, deletion and binary blocks
	}{
		{"the busiest path fills the bar", 30, 10, 0, 40, [3]int{15, 5, 0}},
		{"half the volume fills half the bar", 10, 10, 0, 40, [3]int{5, 5, 0}},
		{"a tiny change still gets one block", 1, 0, 0, 1000, [3]int{1, 0, 0}},
		{"a half rounds to even, as in PowerShell", 5, 0, 0, 40, [3]int{2, 0, 0}},
		{"the split is rounded", 1, 2, 0, 3, [3]int{7, 13, 0}},
		{"binary-only path: a block per file", 0, 0, 3, 40, [3]int{0, 0, 3}},
		{"binary blocks stop at the bar width", 0, 0, 25, 40, [3]int{0, 0, 20}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ins, del, bin := diffVolumeBar(tt.ins, tt.del, tt.binaries, tt.maxVolume, 20)
			if got := [3]int{ins, del, bin}; got != tt.want {
				t.Errorf("diffVolumeBar(%d, %d, %d, %d, 20) = %v, want %v",
					tt.ins, tt.del, tt.binaries, tt.maxVolume, got, tt.want)
			}
		})
	}
}

// diffCaptureStdout runs f and returns everything it printed.
func diffCaptureStdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = original }()

	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	w.Close()
	out := <-done
	r.Close()
	return out
}

// TestDiffPathTableBinaryOnly checks that a path with only binary changes draws its one block
// in a neutral colour, not green: green would wrongly read as a text insertion.
func TestDiffPathTableBinaryOnly(t *testing.T) {
	original := ui.UseColor
	ui.UseColor = true
	t.Cleanup(func() { ui.UseColor = original })

	files := []git.FileDelta{
		{Dir: "assets", FileName: "logo.png", Binary: true, Date: time.Unix(0, 0)},
	}
	cmp := diffComparison{title: "Changes", dateHeader: "Date"}
	out := diffCaptureStdout(t, func() { diffPathTable(files, cmp) })
	if strings.Contains(out, "\x1b[92m\u2588") {
		t.Errorf("diffPathTable() drew the binary-only block in green:\n%s", out)
	}
	if !strings.Contains(out, "\x1b[38m\u2588") {
		t.Errorf("diffPathTable() did not draw the binary-only block in a neutral colour:\n%s", out)
	}
}
