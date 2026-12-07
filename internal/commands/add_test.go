package commands

import (
	"reflect"
	"testing"
	"time"
)

func TestParseNumstat(t *testing.T) {
	// lines as printed by `git -c core.quotepath=off diff --cached --numstat`
	tests := []struct {
		name     string
		out      string
		wantPath string
		want     numstat
	}{
		{"counts", "3\t1\ta.txt\n", "a.txt", numstat{insertions: 3, deletions: 1}},
		{"CRLF line ending", "3\t1\ta.txt\r\n", "a.txt", numstat{insertions: 3, deletions: 1}},
		{"blank lines are skipped", "\n\r\n3\t1\ta.txt\n\n", "a.txt", numstat{insertions: 3, deletions: 1}},
		{"binary file", "-\t-\tbin.dat\n", "bin.dat", numstat{binary: true}},
		{"accented name", "2\t0\tcafé.txt\n", "café.txt", numstat{insertions: 2}},
		{"name with a space", "1\t0\tmy file.txt\n", "my file.txt", numstat{insertions: 1}},
		{"renamed file", "1\t0\told.txt => new.txt\n", "new.txt", numstat{insertions: 1}},
		{"renamed folder", "0\t0\t{a => b}/c.go\n", "b/c.go", numstat{}},
		{"renamed inside a folder", "1\t1\tsrc/{ui => cli}/x.go\n", "src/cli/x.go", numstat{insertions: 1, deletions: 1}},
		{"moved into a subfolder", "0\t0\tsrc/{ => sub}/y.go\n", "src/sub/y.go", numstat{}},
		{"moved out to the parent folder", "0\t0\tsrc/{old => }/z.go\n", "src/z.go", numstat{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			want := map[string]numstat{tc.wantPath: tc.want}
			if got := parseNumstat(tc.out); !reflect.DeepEqual(got, want) {
				t.Errorf("parseNumstat(%q) = %+v, want %+v", tc.out, got, want)
			}
		})
	}
}

func TestFormatSeconds(t *testing.T) {
	tests := []struct {
		name string
		d    time.Duration
		want string
	}{
		{"zero", 0, "0"},
		{"one decimal place", 1500 * time.Millisecond, "1.5"},
		{"hundredths", 50 * time.Millisecond, "0.05"},
		{"rounded down", 1234 * time.Millisecond, "1.23"},
		{"rounded up", 999 * time.Millisecond, "1"},
		{"too small to show", 3 * time.Millisecond, "0"},
		{"whole seconds", 90 * time.Second, "90"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatSeconds(tc.d); got != tc.want {
				t.Errorf("formatSeconds(%v) = %q, want %q", tc.d, got, tc.want)
			}
		})
	}
}
