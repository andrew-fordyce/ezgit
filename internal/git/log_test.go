package git

import (
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestParseLogGraphLine(t *testing.T) {
	when := time.Date(2026, 12, 7, 11, 45, 22, 0, time.UTC)
	tests := []struct {
		name       string
		line       string
		wantPrefix string
		want       Commit
	}{
		{
			name: "decorated commit",
			line: "c8e77e6::2026-12-07 11:45:22::Ann Example:: (HEAD -> main, tag: v1)::second",
			want: Commit{Hash: "c8e77e6", Date: when, Author: "Ann Example",
				Decoration: "HEAD -> main, tag: v1", RawDecoration: "HEAD -> main, tag: v1", Message: "second"},
		},
		{
			name:       "graph art before the hash",
			line:       "* | 6ba46be::2026-12-07 11:45:22::Ann Example::::first commit",
			wantPrefix: "* | ",
			want:       Commit{Hash: "6ba46be", Date: when, Author: "Ann Example", Message: "first commit"},
		},
		{
			name: "the subject may contain ::",
			line: "abc1234::2026-12-07 11:45:22::Bob::::fix: a::b\r",
			want: Commit{Hash: "abc1234", Date: when, Author: "Bob", Message: "fix: a::b"},
		},
		{
			name: "an unreadable date is kept as NoDate",
			line: "abc1234::yesterday::Bob::::subject",
			want: Commit{Hash: "abc1234", Date: NoDate, Author: "Bob", Message: "subject"},
		},
		{
			name: "remote copy of a local branch is dropped from Decoration only",
			line: "abc1234::2026-12-07 11:45:22::Bob:: (HEAD -> main, origin/main)::subject",
			want: Commit{Hash: "abc1234", Date: when, Author: "Bob",
				Decoration: "HEAD -> main", RawDecoration: "HEAD -> main, origin/main", Message: "subject"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			prefix, got, ok := ParseLogGraphLine(tc.line, []string{"origin"})
			if !ok {
				t.Fatalf("ParseLogGraphLine(%q) ok = false", tc.line)
			}
			if prefix != tc.wantPrefix {
				t.Errorf("prefix = %q, want %q", prefix, tc.wantPrefix)
			}
			if !got.Date.Equal(tc.want.Date) {
				t.Errorf("Date = %v, want %v", got.Date, tc.want.Date)
			}
			got.Date, tc.want.Date = time.Time{}, time.Time{}
			if got != tc.want {
				t.Errorf("commit =\n%+v\nwant\n%+v", got, tc.want)
			}
		})
	}
}

func TestParseLogGraphLineWithOnlyGraphArt(t *testing.T) {
	for _, line := range []string{"| |", "|/", `| \`, ""} {
		if _, _, ok := ParseLogGraphLine(line, nil); ok {
			t.Errorf("ParseLogGraphLine(%q) ok = true, want false", line)
		}
	}
}

func TestParseLog(t *testing.T) {
	out := "c8e77e6::2026-12-07 11:45:22::Ann:: (HEAD -> main)::second\r\n" +
		"\r\n" +
		"6ba46be::2026-12-07 11:40:00::Ann::::first\r\n"
	got := ParseLog(out, nil)
	var hashes []string
	for _, c := range got {
		hashes = append(hashes, c.Hash)
	}
	if want := []string{"c8e77e6", "6ba46be"}; !slices.Equal(hashes, want) {
		t.Fatalf("ParseLog() hashes = %v, want %v", hashes, want)
	}
	// ParseLogLines repeats ParseLogGraphLine's parsing; the two must agree.
	if lines := ParseLogLines(NonEmptyLines(out), nil); !reflect.DeepEqual(lines, got) {
		t.Errorf("ParseLogLines() =\n%+v\nParseLog() =\n%+v", lines, got)
	}
}

func TestDedupeDecoration(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		remotes []string
		want    string
	}{
		{"no remotes", "main, origin/main", nil, "main, origin/main"},
		{"remote copy of a local branch", "main, origin/main", []string{"origin"}, "main"},
		{"local branch checked out", "HEAD -> main, origin/main, origin/HEAD", []string{"origin"}, "HEAD -> main, origin/HEAD"},
		{"remote branch with no local copy", "main, origin/feature", []string{"origin"}, "main, origin/feature"},
		{"tags are never dropped", "tag: v1, origin/v1", []string{"origin"}, "tag: v1, origin/v1"},
		{"case is ignored", "Main, Origin/main", []string{"origin"}, "Main"},
		{"every remote is checked", "main, upstream/main, origin/main", []string{"origin", "upstream"}, "main"},
		{"empty", "", []string{"origin"}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := dedupeDecoration(tc.raw, tc.remotes); got != tc.want {
				t.Errorf("dedupeDecoration(%q, %v) = %q, want %q", tc.raw, tc.remotes, got, tc.want)
			}
		})
	}
}

func TestDecorationHasRemote(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		remotes []string
		want    bool
	}{
		{"a remote ref", "main, origin/main", []string{"origin"}, true},
		{"only local refs", "main, feature", []string{"origin"}, false},
		{"a non-origin remote is recognised", "upstream/feature", []string{"origin", "upstream"}, true},
		{"a ref matching no configured remote isn't mistaken for one", "fork/feature", []string{"origin"}, false},
		{"HEAD pointing at a remote", "HEAD -> origin/main", []string{"origin"}, true},
		{"tags are never remote refs", "tag: origin/v1", []string{"origin"}, false},
		{"no configured remotes", "origin/main", nil, false},
		{"empty", "", []string{"origin"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := DecorationHasRemote(tc.raw, tc.remotes); got != tc.want {
				t.Errorf("DecorationHasRemote(%q, %v) = %v, want %v", tc.raw, tc.remotes, got, tc.want)
			}
		})
	}
}

func TestRecentCommitsArgs(t *testing.T) {
	logArgs := CommitLogArgs()
	tests := []struct {
		name     string
		count    int
		revRange string
		paths    []string
		want     []string
	}{
		{
			name:  "just a count",
			count: 10,
			want:  append([]string{"log", "-n", "10"}, logArgs...),
		},
		{
			name:     "several revisions and paths",
			count:    5,
			revRange: "main..feature  other",
			paths:    []string{"a.go", "dir"},
			want:     append(append([]string{"log", "-n", "5"}, logArgs...), "main..feature", "other", "--", "a.go", "dir"),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := recentCommitsArgs(tc.count, tc.revRange, tc.paths); !slices.Equal(got, tc.want) {
				t.Errorf("recentCommitsArgs() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestShortHash(t *testing.T) {
	tests := []struct{ in, want string }{
		{"c8e77e68174d450b49eca21a74bf44f86e4c7cbb", "c8e77e6"},
		{"c8e77e6", "c8e77e6"},
		{"abc", "abc"},
	}
	for _, tc := range tests {
		if got := ShortHash(tc.in); got != tc.want {
			t.Errorf("ShortHash(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
