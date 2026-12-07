package commands

import (
	"ezgit/internal/git"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseLineRange(t *testing.T) {
	tests := []struct {
		name        string
		in          string
		wantStart   int
		wantEnd     int
		wantProblem string // part of the message; "" when the range is fine
	}{
		{"empty means the whole file", " ", 0, 0, ""},
		{"start and end", "10,40", 10, 40, ""},
		{"start to the end of the file", "10,", 10, 0, ""},
		{"top of the file to end", ",40", 0, 40, ""},
		{"dash instead of comma", "10-40", 10, 40, ""},
		{"single line", "10", 10, 10, ""},
		{"spaces around the numbers", " 10 , 40 ", 10, 40, ""},
		{"one-line range", "7,7", 7, 7, ""},
		{"backwards", "40,10", 0, 0, "the line range '40,10' ends before it starts"},
		{"not a number", " abc ", 0, 0, "'abc' isn't a line range"},
		{"line zero", "0,5", 0, 0, "isn't a line range"},
		{"negative end", "10,-5", 0, 0, "isn't a line range"},
		{"no numbers", ",", 0, 0, "isn't a line range"},
		{"too many parts", "1,2,3", 0, 0, "isn't a line range"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			start, end, problem := parseLineRange(tc.in)
			if start != tc.wantStart || end != tc.wantEnd ||
				(problem == "") != (tc.wantProblem == "") || !strings.Contains(problem, tc.wantProblem) {
				t.Errorf("parseLineRange(%q) = %d, %d, %q, want %d, %d, %q",
					tc.in, start, end, problem, tc.wantStart, tc.wantEnd, tc.wantProblem)
			}
		})
	}
}

func TestMatchBlameFiles(t *testing.T) {
	files := []string{"README.md", "docs/README.md", "docs/guide.md", "src/main.go"}
	tests := []struct {
		name   string
		query  string
		prefix string
		want   []string
	}{
		{"empty query matches every file", "  ", "", files},
		{"exact path", "docs/guide.md", "", []string{"docs/guide.md"}},
		{"exact path beats partial matches", "README.md", "", []string{"README.md"}},
		{"exact path from the current folder", "README.md", "docs/", []string{"docs/README.md"}},
		{"exact path from the root while in a folder", "src/main.go", "docs/", []string{"src/main.go"}},
		{"dot segments are tidied", "./../README.md", "docs/", []string{"README.md"}},
		{"OS separators", filepath.FromSlash("docs/guide.md"), "", []string{"docs/guide.md"}},
		{"partial match ignores case", "readme", "", []string{"README.md", "docs/README.md"}},
		{"folder", "docs/", "", []string{"docs/README.md", "docs/guide.md"}},
		{"no match", "missing", "", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchBlameFiles(files, tc.query, tc.prefix); !slices.Equal(got, tc.want) {
				t.Errorf("matchBlameFiles(%q, %q) = %q, want %q", tc.query, tc.prefix, got, tc.want)
			}
		})
	}
}

func TestBlameShares(t *testing.T) {
	may := func(day int) time.Time { return time.Date(2024, time.May, day, 12, 0, 0, 0, time.UTC) }
	older := &git.BlameCommit{Hash: "aaaa111", Author: git.Person{Name: "Ann", When: may(1)}}
	newer := &git.BlameCommit{Hash: "bbbb222", Author: git.Person{Name: "Bob", When: may(9)}}
	sameTime := &git.BlameCommit{Hash: "cccc333", Author: git.Person{Name: "Cy", When: may(9)}}
	notYet := &git.BlameCommit{Hash: strings.Repeat("0", 40)}
	// describe shows shares by commit hash, as the pointers alone are unreadable
	describe := func(shares []blameShare) []string {
		var out []string
		for _, s := range shares {
			out = append(out, fmt.Sprintf("%s x%d %s", s.commit.Hash, s.lines, s.filename))
		}
		return out
	}
	tests := []struct {
		name            string
		lines           []git.BlameLine
		want            []blameShare
		wantUncommitted int
	}{
		{
			name: "newest first, ties in file order",
			lines: []git.BlameLine{
				{Commit: older, Filename: "old.txt"},
				{Commit: sameTime, Filename: "file.txt"},
				{Commit: newer, Filename: "file.txt"},
				{Commit: notYet, Filename: "file.txt"},
				{Commit: older, Filename: "old.txt"},
				{Commit: nil},
				{Commit: sameTime, Filename: "file.txt"},
			},
			want: []blameShare{
				{commit: sameTime, lines: 2, filename: "file.txt"},
				{commit: newer, lines: 1, filename: "file.txt"},
				{commit: older, lines: 2, filename: "old.txt"},
			},
			wantUncommitted: 2,
		},
		{
			name:            "only uncommitted lines",
			lines:           []git.BlameLine{{Commit: notYet}, {Commit: nil}},
			wantUncommitted: 2,
		},
		{name: "no lines"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, uncommitted := blameShares(tc.lines)
			if !slices.Equal(got, tc.want) || uncommitted != tc.wantUncommitted {
				t.Errorf("blameShares() = %q, %d, want %q, %d",
					describe(got), uncommitted, describe(tc.want), tc.wantUncommitted)
			}
		})
	}
}
