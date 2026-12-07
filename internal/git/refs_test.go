package git

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// refLine joins the gitRefFields values for one ref the way for-each-ref writes them.
func refLine(fields ...string) string {
	return strings.Join(fields, "\x00")
}

func TestParseGitRefs(t *testing.T) {
	const head = "c8e77e68174d450b49eca21a74bf44f86e4c7cbb"
	raw := strings.Join([]string{
		refLine("refs/heads/main", "main", head, "commit", "", "2026-12-07T11:45:22+13:00", "*", "", "origin/main", "[ahead 1]", "", "", "", "second"),
		refLine("refs/remotes/origin/feature/x", "origin/feature/x", "aaa", "commit", "", "2026-12-06T10:00:00+13:00", " ", "", "", "", "", "", "", "wip"),
		refLine("refs/remotes/origin/HEAD", "origin", "aaa", "commit", "", "2026-12-06T10:00:00+13:00", " ", "refs/remotes/origin/main", "", "", "", "", "", "wip"),
		refLine("refs/tags/v1", "v1", "tagobj", "tag", head, "2026-12-07T11:46:00+13:00", " ", "", "", "", "Ann Example", "<ann@example.com>", "2026-12-07T11:46:00+13:00", "release one"),
		refLine("refs/stash", "stash", "s1", "commit", "", "2026-12-07T12:00:00+13:00", " ", "", "", "", "", "", "", "WIP on main"),
		"",
		"refs/heads/short\x00line",
	}, "\n")

	want := []GitRef{
		{FullName: "refs/heads/main", Name: "main", Kind: refLocal, Hash: head, Target: head, Subject: "second",
			current: true, Tracking: TrackingInfo{Upstream: "origin/main", Ahead: 1}},
		{FullName: "refs/remotes/origin/feature/x", Name: "origin/feature/x", Kind: RefRemote, Remote: "origin",
			Hash: "aaa", Target: "aaa", Subject: "wip"},
		{FullName: "refs/remotes/origin/HEAD", Name: "origin", Kind: RefRemote, Remote: "origin",
			Hash: "aaa", Target: "aaa", Subject: "wip", Symref: "refs/remotes/origin/main"},
		// an annotated tag points at a tag object; Target is the commit behind it
		{FullName: "refs/tags/v1", Name: "v1", Kind: RefTag, Hash: "tagobj", Target: head, Subject: "release one",
			Annotated: true, tagger: Person{Name: "Ann Example", Email: "ann@example.com"}},
		{FullName: "refs/stash", Name: "stash", Kind: refOther, Hash: "s1", Target: "s1", Subject: "WIP on main"},
	}
	wantDates := []string{
		"2026-12-06T22:45:22Z", "2026-12-05T21:00:00Z", "2026-12-05T21:00:00Z", "2026-12-06T22:46:00Z", "2026-12-06T23:00:00Z",
	}

	got := parseGitRefs(raw)
	if len(got) != len(want) {
		t.Fatalf("parseGitRefs() returned %d refs, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if d := got[i].Date.UTC().Format(time.RFC3339); d != wantDates[i] {
			t.Errorf("%s Date = %s, want %s", want[i].FullName, d, wantDates[i])
		}
		if want[i].Annotated && !got[i].tagger.When.Equal(got[i].Date) {
			t.Errorf("%s tagger.When = %v, want %v", want[i].FullName, got[i].tagger.When, got[i].Date)
		}
		got[i].Date, got[i].tagger.When = time.Time{}, time.Time{}
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("ref %d =\n%+v\nwant\n%+v", i, got[i], want[i])
		}
	}
}

func TestGitRefToBranchItem(t *testing.T) {
	when := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		ref  GitRef
		want BranchItem
	}{
		{
			name: "local branch",
			ref:  GitRef{Name: "main", Kind: refLocal, Date: when, current: true},
			want: BranchItem{Ref: "main", Name: "main", Kind: "Local", Date: when, Current: true},
		},
		{
			name: "remote branch drops the remote from Name",
			ref:  GitRef{Name: "origin/feature/x", Kind: RefRemote, Remote: "origin", Date: when},
			want: BranchItem{Ref: "origin/feature/x", Name: "feature/x", Kind: "Remote", Date: when},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.ref.ToBranchItem(); got != tc.want {
				t.Errorf("ToBranchItem() = %+v, want %+v", got, tc.want)
			}
		})
	}
}
