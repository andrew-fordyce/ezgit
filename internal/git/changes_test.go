package git

import (
	"reflect"
	"testing"
)

func TestParseGitNameStatusZ(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want []FileDelta
	}{
		{
			name: "modified, renamed, copied and added",
			raw:  "M\x00a.txt\x00R100\x00old.txt\x00new.txt\x00C75\x00src.go\x00copy.go\x00A\x00dir/n.go\x00",
			want: []FileDelta{
				{Code: "M", Path: "a.txt"},
				{Code: "R100", Path: "new.txt", Orig: "old.txt"},
				{Code: "C75", Path: "copy.go", Orig: "src.go"},
				{Code: "A", Path: "dir/n.go"},
			},
		},
		{
			name: "a record cut short is dropped",
			raw:  "M\x00a.txt\x00R100\x00old.txt",
			want: []FileDelta{{Code: "M", Path: "a.txt"}},
		},
		{name: "empty", raw: "", want: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseGitNameStatusZ(tc.raw); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ParseGitNameStatusZ(%q) =\n%+v\nwant\n%+v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestParseGitNumstatZ(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want []FileDelta
	}{
		{
			// with -z a rename leaves the path empty and gives the old and new paths as two more fields
			name: "NUL-separated",
			raw:  "3\t1\ta.txt\x000\t0\t\x00old.txt\x00new.txt\x00-\t-\tbin.dat\x001\t0\ta => b.txt\x00",
			want: []FileDelta{
				{Path: "a.txt", Ins: 3, Del: 1},
				{Path: "new.txt", Orig: "old.txt"},
				{Path: "bin.dat", Binary: true},
				{Path: "a => b.txt", Ins: 1}, // a real name: -z paths are never rewritten
			},
		},
		{
			name: "one per line",
			raw:  "3\t1\ta.txt\r\n0\t0\told.txt => new.txt\n2\t2\tsrc/{ui => cli}/x.go\n-\t-\tbin.dat\n\n",
			want: []FileDelta{
				{Path: "a.txt", Ins: 3, Del: 1},
				{Path: "new.txt"},
				{Path: "src/cli/x.go", Ins: 2, Del: 2},
				{Path: "bin.dat", Binary: true},
			},
		},
		{name: "empty", raw: "", want: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseGitNumstatZ(tc.raw); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ParseGitNumstatZ(%q) =\n%+v\nwant\n%+v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestResolveGitNumstatPath(t *testing.T) {
	tests := []struct{ in, want string }{
		{"a.txt", "a.txt"},
		{"old.txt => new.txt", "new.txt"},
		{"src/{ui => cli}/x.go", "src/cli/x.go"},
		{"src/{ => sub}/y.go", "src/sub/y.go"},
		{"src/{old => }/z.go", "src/z.go"},
		{"{a => b}/c.go", "b/c.go"},
	}
	for _, tc := range tests {
		if got := resolveGitNumstatPath(tc.in); got != tc.want {
			t.Errorf("resolveGitNumstatPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseGitNumstat(t *testing.T) {
	got := ParseGitNumstat("3\t1\ta.txt\x000\t2\t\x00old.txt\x00new.txt\x00-\t-\tbin.dat\x00")
	want := map[string]fileStats{
		"a.txt":   {Insertions: 3, Deletions: 1},
		"new.txt": {Deletions: 2},
		"bin.dat": {Binary: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseGitNumstat() = %+v, want %+v", got, want)
	}
}
