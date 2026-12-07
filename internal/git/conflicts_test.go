package git

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestSplitNullPaths(t *testing.T) {
	tests := []struct {
		raw  string
		want []string
	}{
		{"a.txt\x00dir/b c.txt\x00\x00", []string{"a.txt", "dir/b c.txt"}},
		{"", nil},
	}
	for _, tc := range tests {
		if got := splitNullPaths(tc.raw); !slices.Equal(got, tc.want) {
			t.Errorf("splitNullPaths(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestOverlapping(t *testing.T) {
	dirty := []Entry{{Code: " M", Path: "Src/A.go"}, {Code: "??", Path: "b.go"}, {Code: "M ", Path: "c.go"}}
	incoming := []string{"src/a.go", "c.go", "d.go"}
	// names are compared ignoring case, as on Windows and macOS
	want := []Entry{{Code: " M", Path: "Src/A.go"}, {Code: "M ", Path: "c.go"}}
	if got := Overlapping(dirty, incoming); !reflect.DeepEqual(got, want) {
		t.Errorf("Overlapping() = %+v, want %+v", got, want)
	}
	if got := Overlapping(dirty, nil); got != nil {
		t.Errorf("Overlapping(dirty, nil) = %+v, want nil", got)
	}
}

func TestFileHasConflictMarkers(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"conflicted.txt": "before\n<<<<<<< HEAD\nours\n=======\ntheirs\n>>>>>>> feature\n",
		"diff3.txt":      "||||||| base\n",
		"clean.txt":      "a line that mentions <<<<<<< in the middle\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		path string
		want bool
	}{
		{"conflicted.txt", true},
		{"diff3.txt", true},
		{"clean.txt", false},
	}
	for _, tc := range tests {
		got, err := FileHasConflictMarkers(root, tc.path)
		if err != nil || got != tc.want {
			t.Errorf("FileHasConflictMarkers(%q) = %t, %v; want %t, nil", tc.path, got, err, tc.want)
		}
	}
	if _, err := FileHasConflictMarkers(root, "missing.txt"); err == nil {
		t.Error("FileHasConflictMarkers(missing file) error = nil, want an error")
	}
}
