package git

import (
	"slices"
	"testing"
	"time"
)

func TestParseGitZone(t *testing.T) {
	tests := []struct {
		tz         string
		wantOffset int
	}{
		{"+1300", 13 * 3600},
		{"-0530", -(5*3600 + 30*60)},
		{"+0000", 0},
		{"", 0},
		{"1300", 0},
		{"+13:0", 0},
		{"+ab00", 0},
	}
	for _, tc := range tests {
		loc := parseGitZone(tc.tz)
		if _, offset := time.Date(2024, 1, 1, 0, 0, 0, 0, loc).Zone(); offset != tc.wantOffset {
			t.Errorf("parseGitZone(%q) offset = %d, want %d", tc.tz, offset, tc.wantOffset)
		}
	}
}

func TestParseGitTime(t *testing.T) {
	want := time.Date(2024, 5, 6, 7, 8, 9, 0, time.FixedZone("", 12*3600))
	if got := parseGitTime(" 2024-05-06T07:08:09+12:00\n"); !got.Equal(want) {
		t.Errorf("parseGitTime() = %v, want %v", got, want)
	}
	if got := parseGitTime(""); !got.IsZero() {
		t.Errorf("parseGitTime(\"\") = %v, want the zero time", got)
	}
}

func TestParseCommitDetail(t *testing.T) {
	raw := "c8e77e68174d450b49eca21a74bf44f86e4c7cbb\x00c8e77e6\x00" +
		"1111111111111111111111111111111111111111 2222222222222222222222222222222222222222\x00" +
		"Ann Example\x00ann@example.com\x002024-05-06T07:08:09+12:00\x00" +
		"Bob\x00bob@example.com\x002024-05-07T08:00:00+12:00\x00" +
		"HEAD -> main, origin/main\x00Merge branch 'x'\x00" +
		"First paragraph.\n\nSecond paragraph.\r\n\n"

	got, ok := parseCommitDetail(raw)
	if !ok {
		t.Fatal("parseCommitDetail() ok = false")
	}
	if got.Hash != "c8e77e68174d450b49eca21a74bf44f86e4c7cbb" || got.ShortHash != "c8e77e6" {
		t.Errorf("hashes = %q, %q", got.Hash, got.ShortHash)
	}
	wantParents := []string{"1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222"}
	if !slices.Equal(got.Parents, wantParents) || !got.IsMerge() {
		t.Errorf("Parents = %v (IsMerge %t), want %v", got.Parents, got.IsMerge(), wantParents)
	}
	if got.Author.Name != "Ann Example" || got.Author.Email != "ann@example.com" ||
		!got.Author.When.Equal(time.Date(2024, 5, 5, 19, 8, 9, 0, time.UTC)) {
		t.Errorf("Author = %+v", got.Author)
	}
	if got.committer.Name != "Bob" || got.committer.Email != "bob@example.com" {
		t.Errorf("committer = %+v", got.committer)
	}
	if got.Decoration != "HEAD -> main, origin/main" || got.Subject != "Merge branch 'x'" {
		t.Errorf("Decoration, Subject = %q, %q", got.Decoration, got.Subject)
	}
	if want := "First paragraph.\n\nSecond paragraph."; got.Body != want {
		t.Errorf("Body = %q, want %q", got.Body, want)
	}

	s := got.summary()
	if s.Hash != "c8e77e6" || s.Author != "Ann Example" || s.Message != "Merge branch 'x'" ||
		s.RawDecoration != got.Decoration || !s.Date.Equal(got.Author.When) {
		t.Errorf("summary() = %+v", s)
	}
}

func TestParseCommitDetailRootCommit(t *testing.T) {
	raw := "abc\x00abc\x00\x00Ann\x00a@x\x00\x00Ann\x00a@x\x00\x00\x00Initial\x00"
	got, ok := parseCommitDetail(raw)
	if !ok {
		t.Fatal("parseCommitDetail() ok = false")
	}
	if len(got.Parents) != 0 || got.IsMerge() || got.Body != "" || got.Subject != "Initial" {
		t.Errorf("parseCommitDetail() = %+v", got)
	}
}

func TestParseCommitDetailRejectsBadInput(t *testing.T) {
	for _, raw := range []string{"", "abc\x00abc\x00only a few fields", "\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"} {
		if _, ok := parseCommitDetail(raw); ok {
			t.Errorf("parseCommitDetail(%q) ok = true, want false", raw)
		}
	}
}
