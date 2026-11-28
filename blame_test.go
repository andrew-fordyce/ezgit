package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseLineRange(t *testing.T) {
	cases := []struct {
		in         string
		start, end int
	}{
		{"", 0, 0},
		{"10,40", 10, 40},
		{"10,", 10, 0},
		{",40", 0, 40},
		{"10-40", 10, 40},
		{" 7 ", 7, 7},
	}
	for _, c := range cases {
		start, end, problem := parseLineRange(c.in)
		if start != c.start || end != c.end || problem != "" {
			t.Errorf("parseLineRange(%q) = %d, %d, %q; want %d, %d", c.in, start, end, problem, c.start, c.end)
		}
	}
	for _, bad := range []string{"abc", "0", ",", "1,2,3", "-5,-2", "40,10"} {
		if _, _, problem := parseLineRange(bad); problem == "" {
			t.Errorf("parseLineRange(%q) should be a problem", bad)
		}
	}
}

func TestMatchBlameFiles(t *testing.T) {
	files := []string{"README.md", "docs/guide.md", "src/main.go"}
	cases := []struct {
		query, prefix string
		want          []string
	}{
		{"./src/main.go", "", []string{"src/main.go"}},
		{"guide.md", "docs/", []string{"docs/guide.md"}},   // relative to the folder you're in
		{"../README.md", "docs/", []string{"README.md"}},   // .. is tidied away
		{"MD", "", []string{"README.md", "docs/guide.md"}}, // otherwise, any path containing it
		{"", "", files},
		{"nothing", "", nil},
	}
	for _, c := range cases {
		if got := matchBlameFiles(files, c.query, c.prefix); !reflect.DeepEqual(got, c.want) {
			t.Errorf("matchBlameFiles(%q, %q) = %q, want %q", c.query, c.prefix, got, c.want)
		}
	}
}

func runBlameTest(t *testing.T, stdinText string, args ...string) (int, string) {
	t.Helper()
	return runQuiet(t, stdinText, runBlame, args...)
}

func TestRunBlameShowsLinesAndCommits(t *testing.T) {
	dir := initTempRepo(t)
	commitMergeFile(t, dir, "notes.txt", "one\ntwo\n", "add notes")
	writeRepoFile(t, dir, "notes.txt", "one\nTWO\n")

	// the whole file, then pick commit 1 to see what it changed
	code, out := runBlameTest(t, "1\n\n", "notes.txt")
	if code != 0 {
		t.Fatalf("blame = %d, want 0\n%s", code, out)
	}
	for _, want := range []string{"add notes", "1 | one", "Not committed yet", "2 | TWO", "1 line(s) are changes you haven't committed yet", "Commit "} {
		if !strings.Contains(out, want) {
			t.Errorf("blame output is missing %q:\n%s", want, out)
		}
	}

	// -L 2 shows only line 2; a part of the name is enough when only one file matches
	code, out = runBlameTest(t, "", "-L", "2", "NOTE")
	if code != 0 || !strings.Contains(out, "2 | TWO") || strings.Contains(out, "1 | one") {
		t.Errorf("blame -L 2 = %d\n%s", code, out)
	}

	// --rev blames the committed version
	code, out = runBlameTest(t, "\n", "notes.txt", "--rev", "HEAD")
	if code != 0 || !strings.Contains(out, "2 | two") || strings.Contains(out, "Not committed yet") {
		t.Errorf("blame --rev HEAD = %d\n%s", code, out)
	}
}

func TestRunBlameErrors(t *testing.T) {
	initTempRepo(t)
	if code, out := runBlameTest(t, "", "nothing-like-this"); code != 1 || !strings.Contains(out, "no tracked file matches 'nothing-like-this'") {
		t.Errorf("blame of an unknown file = %d\n%s", code, out)
	}
	if code, _ := runBlameTest(t, "", "README.md", "-L", "9,2"); code != 2 {
		t.Errorf("blame with a backwards range = %d, want 2", code)
	}
	if code, out := runBlameTest(t, "", "README.md", "--rev", "no-such-rev"); code != 1 || !strings.Contains(out, "could not find a commit") {
		t.Errorf("blame --rev of an unknown revision = %d\n%s", code, out)
	}
}
