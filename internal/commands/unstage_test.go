package commands

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestParseStagedRows(t *testing.T) {
	root := t.TempDir()
	modified := time.Date(2024, 5, 1, 14, 30, 0, 0, time.Local)
	for _, name := range []string{"a.txt", "d.txt"} {
		p := filepath.Join(root, name)
		if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	// git status --porcelain=v1 -z: "XY path", and for a rename the original path as its own field
	raw := "M  a.txt\x00" +
		" M unstaged.txt\x00" +
		"R  new.txt\x00old.txt\x00" +
		"?? untracked.txt\x00" +
		"UU conflict.txt\x00" +
		"MD d.txt\x00"
	numstat := "3\t1\ta.txt\n"

	type row struct {
		path, orig, code, fullState string
		modified                    time.Time
		insertions, deletions       int
	}
	want := []row{
		{"a.txt", "", "M ", "M ", modified, 3, 1},
		// Git says it's deleted from the working tree, so its time isn't read even though it's on disk here
		{"d.txt", "", "M ", "MD", time.Time{}, 0, 0},
		// not on disk in this test, so no time either
		{"new.txt", "old.txt", "R ", "R ", time.Time{}, 0, 0},
	}
	var got []row
	for _, r := range parseStagedRows(raw, root, numstat) {
		got = append(got, row{r.Path, r.Orig, r.Code, r.fullState, r.Modified, r.Stats.Insertions, r.Stats.Deletions})
	}
	if len(got) != len(want) {
		t.Fatalf("parseStagedRows() = %+v, want %+v", got, want)
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.path != w.path || g.orig != w.orig || g.code != w.code || g.fullState != w.fullState ||
			!g.modified.Equal(w.modified) || g.insertions != w.insertions || g.deletions != w.deletions {
			t.Errorf("row %d = %+v, want %+v", i+1, g, w)
		}
	}
}

func TestUnstageFileArgs(t *testing.T) {
	tests := []struct {
		name  string
		head  bool
		paths []string
		want  []string
	}{
		{"restores the index from HEAD", true, []string{"a.txt"}, []string{"--literal-pathspecs", "restore", "--staged", "--", "a.txt"}},
		{"rename unstages both paths", true, []string{"new.txt", "old.txt"}, []string{"--literal-pathspecs", "restore", "--staged", "--", "new.txt", "old.txt"}},
		{"no commits yet", false, []string{"a.txt"}, []string{"--literal-pathspecs", "rm", "--cached", "--quiet", "--", "a.txt"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := unstageFileArgs(tt.head, tt.paths); !slices.Equal(got, tt.want) {
				t.Errorf("unstageFileArgs(%v, %q) = %q, want %q", tt.head, tt.paths, got, tt.want)
			}
		})
	}
}
