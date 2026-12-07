package git

import (
	"reflect"
	"testing"
)

// sampleStatus is real `git status --porcelain=v1 -z` output. For a rename Git writes the new path
// first, then the original path as a field of its own.
const sampleStatus = " M a.txt\x00R  new name.txt\x00old name.txt\x00C  copy.go\x00src.go\x00?? dir/u.txt\x00"

func TestParseStatus(t *testing.T) {
	want := []Entry{
		{Code: " M", Path: "a.txt"},
		{Code: "R ", Path: "new name.txt"},
		{Code: "C ", Path: "copy.go"},
		{Code: "??", Path: "dir/u.txt"},
	}
	if got := ParseStatus(sampleStatus); !reflect.DeepEqual(got, want) {
		t.Errorf("ParseStatus() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestParseGitStatusZ(t *testing.T) {
	want := []statusRecord{
		{Code: " M", Path: "a.txt"},
		{Code: "R ", Path: "new name.txt", Orig: "old name.txt"},
		{Code: "C ", Path: "copy.go", Orig: "src.go"},
		{Code: "??", Path: "dir/u.txt"},
	}
	if got := ParseGitStatusZ(sampleStatus); !reflect.DeepEqual(got, want) {
		t.Errorf("ParseGitStatusZ() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestParseStatusEmpty(t *testing.T) {
	if got := ParseStatus(""); got != nil {
		t.Errorf("ParseStatus(\"\") = %+v, want nil", got)
	}
	if got := ParseGitStatusZ(""); got != nil {
		t.Errorf("ParseGitStatusZ(\"\") = %+v, want nil", got)
	}
}
