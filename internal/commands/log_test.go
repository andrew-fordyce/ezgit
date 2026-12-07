package commands

import (
	"ezgit/internal/git"
	"ezgit/internal/ui"
	"flag"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLogSplitZ(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want []string
	}{
		{"file names", "a.txt\x00café.txt\x00dir/b.txt\x00", []string{"a.txt", "café.txt", "dir/b.txt"}},
		{"empty fields are dropped, line breaks kept", "C=4b7d832\x00\x00\nA\x00a.txt\x00",
			[]string{"C=4b7d832", "\nA", "a.txt"}},
		{"nothing", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := logSplitZ(tt.raw); !slices.Equal(got, tt.want) {
				t.Errorf("logSplitZ(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

func TestParseLogNameStatusZ(t *testing.T) {
	// real output of `git diff-tree --name-status -z -M` for one commit, and of `git log` with a
	// C=<date> or C=<hash> marker before each commit's files (the merge on the 6th lists none)
	diffTree := "A\x00café.txt\x00M\x00dir/b.txt\x00R100\x00old.txt\x00dir/new.txt\x00D\x00gone.txt\x00"
	byDate := "C=2026-12-07 11:45:22\x00\x00\nM\x00café.txt\x00" +
		"C=2026-12-06 09:00:00\x00\x00" +
		"C=2026-12-04 12:00:00\x00\x00\nM\x00a.txt\x00" +
		"C=2026-12-03 11:00:00\x00\x00\nA\x00café.txt\x00M\x00dir/b.txt\x00" +
		"R100\x00old.txt\x00dir/new.txt\x00D\x00gone.txt\x00"
	follow := "C=4b7d832\x00\x00\nR100\x00old.txt\x00dir/new.txt\x00C=3a68c2c\x00\x00\nA\x00old.txt\x00"
	tests := []struct {
		name   string
		raw    string
		prefix string
		want   []logNameRecord
	}{
		{"one commit", diffTree, "", []logNameRecord{
			{"", "A", "café.txt"},
			{"", "M", "dir/b.txt"},
			{"", "R100", "dir/new.txt"},
			{"", "D", "gone.txt"},
		}},
		{"each file carries its commit's date", byDate, "C=", []logNameRecord{
			{"2026-12-07 11:45:22", "M", "café.txt"},
			{"2026-12-04 12:00:00", "M", "a.txt"},
			{"2026-12-03 11:00:00", "A", "café.txt"},
			{"2026-12-03 11:00:00", "M", "dir/b.txt"},
			{"2026-12-03 11:00:00", "R100", "dir/new.txt"},
			{"2026-12-03 11:00:00", "D", "gone.txt"},
		}},
		{"a file followed through a rename", follow, "C=", []logNameRecord{
			{"4b7d832", "R100", "dir/new.txt"},
			{"3a68c2c", "A", "old.txt"},
		}},
		{"a path that looks like a marker", "C=52c7ba7\x00\x00\nA\x00C=notes.txt\x00", "C=",
			[]logNameRecord{{"52c7ba7", "A", "C=notes.txt"}}},
		{"a cut-off rename is dropped", "M\x00a.txt\x00R100\x00old.txt\x00", "",
			[]logNameRecord{{"", "M", "a.txt"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseLogNameStatusZ(tt.raw, tt.prefix); !slices.Equal(got, tt.want) {
				t.Errorf("parseLogNameStatusZ(%q, %q) = %+v, want %+v", tt.raw, tt.prefix, got, tt.want)
			}
		})
	}
}

func TestParseLogGraphLines(t *testing.T) {
	// real `git log --graph` output in the shared log format, for a branch that merged main
	graph := "* 18e1f16::2026-12-07 11:45:22::Ann Example:: (HEAD -> feature, origin/feature)::more cafe\n" +
		"*   d9402f7::2026-12-06 09:00:00::Ann Example::::Merge branch 'main' into feature\n" +
		"|\\  \n" +
		"| * d804f4b::2026-12-05 08:00:00::Ann Example:: (tag: v1.0, origin/main, main)::main only\n" +
		"* | 4020b53::2026-12-04 12:00:00::Ann Example::::more a\n" +
		"* | 4b7d832::2026-12-03 11:00:00::Bob::::rework files\n" +
		"|/  \n" +
		"* 701ea69::2026-12-02 10:00:00::Ann Example::::second\n" +
		"* 3a68c2c::2026-12-01 09:00:00::Ann Example::::first\n"
	// git writes the dates without a zone, so they are read as UTC
	latest := time.Date(2026, 12, 7, 11, 45, 22, 0, time.UTC)
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, time.UTC) }
	want := []logGraphRow{
		{prefix: "* ", Commit: git.Commit{Hash: "18e1f16", Date: latest, Author: "Ann Example",
			Decoration: "HEAD -> feature", RawDecoration: "HEAD -> feature, origin/feature", Message: "more cafe"}},
		{prefix: "*   ", Commit: git.Commit{Hash: "d9402f7", Date: at(6, 9), Author: "Ann Example",
			Message: "Merge branch 'main' into feature"}},
		{prefix: "|\\  ", continuation: true},
		{prefix: "| * ", Commit: git.Commit{Hash: "d804f4b", Date: at(5, 8), Author: "Ann Example",
			Decoration: "tag: v1.0, main", RawDecoration: "tag: v1.0, origin/main, main", Message: "main only"}},
		{prefix: "* | ", Commit: git.Commit{Hash: "4020b53", Date: at(4, 12), Author: "Ann Example", Message: "more a"}},
		{prefix: "* | ", Commit: git.Commit{Hash: "4b7d832", Date: at(3, 11), Author: "Bob", Message: "rework files"}},
		{prefix: "|/  ", continuation: true},
		{prefix: "* ", Commit: git.Commit{Hash: "701ea69", Date: at(2, 10), Author: "Ann Example", Message: "second"}},
		{prefix: "* ", Commit: git.Commit{Hash: "3a68c2c", Date: at(1, 9), Author: "Ann Example", Message: "first"}},
	}
	tests := []struct {
		name string
		raw  string
	}{
		{"git output", graph},
		{"Windows line endings", strings.ReplaceAll(graph, "\n", "\r\n")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseLogGraphLines(tt.raw, []string{"origin"})
			if len(got) != len(want) {
				t.Fatalf("parseLogGraphLines() returned %d rows, want %d: %+v", len(got), len(want), got)
			}
			for i, g := range got {
				w := want[i]
				if !g.Date.Equal(w.Date) {
					t.Errorf("row %d date = %v, want %v", i+1, g.Date, w.Date)
				}
				g.Date, w.Date = time.Time{}, time.Time{}
				if g != w {
					t.Errorf("row %d = %+v, want %+v", i+1, g, w)
				}
			}
		})
	}
}

func TestLogFilterPaths(t *testing.T) {
	paths := []string{"README.md", "src/main.go", "src/util/strings.go", "Docs/Guide.md"}
	tests := []struct {
		name   string
		filter string
		want   []string
	}{
		{"blank filter keeps every path", "  ", paths},
		{"text in a folder name", "util", []string{"src/util/strings.go"}},
		{"case is ignored", "docs/guide", []string{"Docs/Guide.md"}},
		{"text across folder and file name", "src/main", []string{"src/main.go"}},
		{"* also matches across folders", "src/*.go", []string{"src/main.go", "src/util/strings.go"}},
		{"wildcard extension", "*.md", []string{"README.md", "Docs/Guide.md"}},
		{"no match", "zzz", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := logFilterPaths(paths, tt.filter); !slices.Equal(got, tt.want) {
				t.Errorf("logFilterPaths(paths, %q) = %q, want %q", tt.filter, got, tt.want)
			}
		})
	}
}

func TestLogFilterRows(t *testing.T) {
	rows := []logFileRow{
		{fileName: "README.md", parent: ".", path: "README.md"},
		{fileName: "main.go", parent: "src", path: "src/main.go"},
		{fileName: "strings.go", parent: "src/util", path: "src/util/strings.go"},
	}
	tests := []struct {
		name   string
		filter string
		want   []string
	}{
		{"no filter", "", []string{"README.md", "src/main.go", "src/util/strings.go"}},
		{"the whole path is matched", "util/str", []string{"src/util/strings.go"}},
		{"no match", "zzz", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, r := range logFilterRows(rows, tt.filter) {
				got = append(got, r.path)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("logFilterRows(rows, %q) paths = %q, want %q", tt.filter, got, tt.want)
			}
		})
	}
}

func TestLogSplitPath(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		wantName   string
		wantParent string
	}{
		{"file at the root", "README.md", "README.md", "."},
		{"file in a folder", "src/util/strings.go", "strings.go", "src/util"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name, parent := logSplitPath(tt.path)
			if name != tt.wantName || parent != tt.wantParent {
				t.Errorf("logSplitPath(%q) = (%q, %q), want (%q, %q)", tt.path, name, parent, tt.wantName, tt.wantParent)
			}
		})
	}
}

func TestLogSortRows(t *testing.T) {
	rows := []logFileRow{
		{parent: "src", fileName: "b.go", path: "src/b.go"},
		{parent: ".", fileName: "README.md", path: "README.md"},
		{parent: "docs", fileName: "Z.md", path: "docs/Z.md"},
		{parent: "SRC", fileName: "a.go", path: "SRC/a.go"},
		{parent: "Docs", fileName: "a.md", path: "Docs/a.md"},
		{parent: "src", fileName: "A.go", path: "src/A.go"},
	}
	logSortRows(rows)
	var got []string
	for _, r := range rows {
		got = append(got, r.path)
	}
	// folder then file name, ignoring case; rows that tie keep their order
	want := []string{"README.md", "Docs/a.md", "docs/Z.md", "SRC/a.go", "src/A.go", "src/b.go"}
	if !slices.Equal(got, want) {
		t.Errorf("logSortRows() order = %q, want %q", got, want)
	}
}

func TestLogIsDigits(t *testing.T) {
	tests := []struct {
		name string
		s    string
		want bool
	}{
		{"empty", "", false},
		{"one digit", "7", true},
		{"leading zero", "042", true},
		{"letter", "1a", false},
		{"space", " 1", false},
		{"sign", "-1", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := logIsDigits(tt.s); got != tt.want {
				t.Errorf("logIsDigits(%q) = %v, want %v", tt.s, got, tt.want)
			}
		})
	}
}

func TestLogStatusColor(t *testing.T) {
	tests := []struct {
		name          string
		rawDecoration string
		remotes       []string
		want          string
	}{
		{"HEAD in sync with the remote", "HEAD -> main, origin/main", []string{"origin"}, "Green"},
		{"HEAD only", "HEAD -> feature", []string{"origin"}, "Cyan"},
		{"remote branch only", "origin/feature", []string{"origin"}, "Blue"},
		{"a non-origin remote is recognised too", "upstream/feature", []string{"origin", "upstream"}, "Blue"},
		{"a ref matching no configured remote isn't mistaken for one", "fork/feature", []string{"origin"}, "Gray"},
		{"tag", "tag: v1.0", []string{"origin"}, "Gray"},
		{"no decoration", "", []string{"origin"}, "Gray"},
		{"no configured remotes", "origin/feature", nil, "Gray"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := logStatusColor(tt.rawDecoration, tt.remotes); got != tt.want {
				t.Errorf("logStatusColor(%q, %q) = %q, want %q", tt.rawDecoration, tt.remotes, got, tt.want)
			}
		})
	}
}

func TestLogCommitRows(t *testing.T) {
	commits := []git.Commit{
		{Hash: "18e1f16", Date: time.Date(2026, 12, 7, 11, 45, 22, 0, time.UTC), Author: "Ann Example",
			Decoration: "HEAD -> feature", RawDecoration: "HEAD -> feature, upstream/feature", Message: "more cafe"},
		// a long author and message are cut short
		{Hash: "4b7d832", Date: time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC), Author: "Bartholomew Montgomery-Smythe",
			Message: "Move the settings loader into its own package so tests can stub it"},
	}
	want := [][]ui.Cell{
		{
			{Text: "18e1f16"},
			{Text: "2026-12-07 11:45:22", Color: "DarkGray"},
			{Text: "Ann Example", Color: "Gray"},
			{Text: "more cafe"},
			{Text: "HEAD -> feature", Color: "Green"},
		},
		{
			{Text: "4b7d832"},
			{Text: "2026-12-03 11:00:00", Color: "DarkGray"},
			{Text: "Bartholomew Montgomery...", Color: "Gray"},
			{Text: "Move the settings loader into its own package s..."},
			{Text: "", Color: "Gray"},
		},
	}
	// "upstream" (not "origin") is this repository's only configured remote, confirming the Status
	// colour recognises whichever remote is actually configured.
	if got := logCommitRows(commits, []string{"upstream"}); !reflect.DeepEqual(got, want) {
		t.Errorf("logCommitRows() =\n%v\nwant\n%v", got, want)
	}
}

func TestLogParseArgs(t *testing.T) {
	// logParseArgs reports an unexpected argument on stderr itself; keep that out of the test output
	stderr := os.Stderr
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = devNull
	defer func() {
		os.Stderr = stderr
		devNull.Close()
	}()
	tests := []struct {
		name      string
		args      []string
		maxPos    int
		wantPos   []string
		wantCode  int
		wantOK    bool
		wantGraph bool
		wantN     int
	}{
		{
			name:      "flags after a positional argument",
			args:      []string{"develop", "--graph"},
			maxPos:    2,
			wantPos:   []string{"develop"},
			wantOK:    true,
			wantGraph: true,
		},
		{
			name:    "flags between positional arguments",
			args:    []string{"develop", "-n", "5", "docs"},
			maxPos:  2,
			wantPos: []string{"develop", "docs"},
			wantOK:  true,
			wantN:   5,
		},
		{
			name:    "everything after -- is positional",
			args:    []string{"develop", "--", "--graph"},
			maxPos:  2,
			wantPos: []string{"develop", "--graph"},
			wantOK:  true,
		},
		{
			name:     "too many positional arguments",
			args:     []string{"a", "b", "c"},
			maxPos:   2,
			wantCode: 2,
		},
		{
			name:    "a negative maxPos allows any number",
			args:    []string{"a", "b", "c"},
			maxPos:  -1,
			wantPos: []string{"a", "b", "c"},
			wantOK:  true,
		},
		{
			name:     "unknown flag",
			args:     []string{"--bogus"},
			maxPos:   2,
			wantCode: 2,
		},
		{
			name:   "help stops without an error",
			args:   []string{"-h"},
			maxPos: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs := flag.NewFlagSet("log", flag.ContinueOnError)
			fs.SetOutput(io.Discard)
			graph := fs.Bool("graph", false, "")
			n := fs.Int("n", 0, "")
			pos, code, ok := logParseArgs(fs, tt.args, tt.maxPos)
			if !slices.Equal(pos, tt.wantPos) || code != tt.wantCode || ok != tt.wantOK {
				t.Errorf("logParseArgs(%q, %d) = %q, %d, %v, want %q, %d, %v",
					tt.args, tt.maxPos, pos, code, ok, tt.wantPos, tt.wantCode, tt.wantOK)
			}
			if *graph != tt.wantGraph || *n != tt.wantN {
				t.Errorf("logParseArgs(%q, %d) set --graph=%v -n=%d, want --graph=%v -n=%d",
					tt.args, tt.maxPos, *graph, *n, tt.wantGraph, tt.wantN)
			}
		})
	}
}

// TestLogParseArgsDashDashAsFlagValue checks that "--" right after a flag that takes a value
// (e.g. -G) is consumed as that value, not mistaken for the end-of-flags marker: searching for the
// literal text "--" (ezgit log -G --) should work, not report an unexpected argument.
func TestLogParseArgsDashDashAsFlagValue(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantPos    []string
		wantSearch string
	}{
		{"a value flag consumes a literal --", []string{"-G", "--"}, nil, "--"},
		{"-- still separates flags from positionals otherwise", []string{"--", "--graph"}, []string{"--graph"}, ""},
		{"a value flag consumes -- even with a positional after", []string{"develop", "-G", "--"}, []string{"develop"}, "--"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs := flag.NewFlagSet("log", flag.ContinueOnError)
			fs.SetOutput(io.Discard)
			fs.Bool("graph", false, "")
			var search string
			fs.StringVar(&search, "G", "", "")
			pos, code, ok := logParseArgs(fs, tt.args, -1)
			if !ok || code != 0 {
				t.Fatalf("logParseArgs(%q) = %d, %v, want 0, true", tt.args, code, ok)
			}
			if !slices.Equal(pos, tt.wantPos) {
				t.Errorf("logParseArgs(%q) pos = %q, want %q", tt.args, pos, tt.wantPos)
			}
			if search != tt.wantSearch {
				t.Errorf("logParseArgs(%q) set -G=%q, want %q", tt.args, search, tt.wantSearch)
			}
		})
	}
}

func TestLogSessionRangeHeader(t *testing.T) {
	tests := []struct {
		name    string
		session logSession
		want    string
	}{
		{"commit table", logSession{target: "main"}, "History vs main"},
		{"graph", logSession{target: "main", graph: true}, "Graph history vs main"},
		{"another branch's history", logSession{target: "main", on: "dev"}, "History vs main (on dev)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.session.rangeHeader(); got != tt.want {
				t.Errorf("rangeHeader() = %q, want %q", got, tt.want)
			}
		})
	}
}

// searchArgs, searchEcho and searchHeader all describe the same -G search.
func TestLogSessionSearch(t *testing.T) {
	tests := []struct {
		name       string
		search     string
		wantArgs   []string
		wantEcho   string
		wantHeader string
	}{
		{"no search", "", nil, "", ""},
		{"one word", "banana", []string{"-G", "banana"}, "-G banana ", " that added or removed 'banana'"},
		{
			"text with a space is quoted in the echo", "two words", []string{"-G", "two words"},
			"-G 'two words' ", " that added or removed 'two words'",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &logSession{search: tt.search}
			if got := s.searchArgs(); !slices.Equal(got, tt.wantArgs) {
				t.Errorf("searchArgs() = %q, want %q", got, tt.wantArgs)
			}
			if got := s.searchEcho(); got != tt.wantEcho {
				t.Errorf("searchEcho() = %q, want %q", got, tt.wantEcho)
			}
			if got := s.searchHeader(); got != tt.wantHeader {
				t.Errorf("searchHeader() = %q, want %q", got, tt.wantHeader)
			}
		})
	}
}
