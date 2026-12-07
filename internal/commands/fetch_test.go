package commands

import (
	"ezgit/internal/git"
	"ezgit/internal/ui"
	"slices"
	"testing"
)

func TestFetchRequestArgs(t *testing.T) {
	tests := []struct {
		name string
		req  fetchRequest
		want []string
	}{
		{"plain", fetchRequest{}, []string{"fetch"}},
		{"options come before the remote", fetchRequest{remote: "origin", quiet: true}, []string{"fetch", "--quiet", "origin"}},
		{
			"refspecs come after the remote",
			fetchRequest{remote: "upstream", refspecs: []string{"main", "dev"}, prune: true, tags: true},
			[]string{"fetch", "--prune", "--tags", "upstream", "main", "dev"},
		},
		{
			"all leaves out the remote and refspecs",
			fetchRequest{all: true, remote: "origin", refspecs: []string{"main"}, prune: true},
			[]string{"fetch", "--all", "--prune"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.req.args(); !slices.Equal(got, tc.want) {
				t.Errorf("%+v.args() = %q, want %q", tc.req, got, tc.want)
			}
		})
	}
}

func TestChooseFetchRemote(t *testing.T) {
	tests := []struct {
		name     string
		remotes  []string
		upstream string
		want     string
	}{
		{"the remote the branch tracks", []string{"origin", "upstream"}, "upstream", "upstream"},
		{"tracked remote no longer exists", []string{"origin"}, "gone", "origin"},
		{"origin, in any case", []string{"fork", "Origin"}, "", "Origin"},
		{"the only remote", []string{"upstream"}, "", "upstream"},
		{"several remotes, none called origin", []string{"fork", "upstream"}, "", ""},
		{"no remotes", nil, "origin", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var remotes []git.RemoteInfo
			for _, name := range tc.remotes {
				remotes = append(remotes, git.RemoteInfo{Name: name})
			}
			if got := chooseFetchRemote(remotes, tc.upstream); got != tc.want {
				t.Errorf("chooseFetchRemote(%q, %q) = %q, want %q", tc.remotes, tc.upstream, got, tc.want)
			}
		})
	}
}

func TestDiffRefSnapshots(t *testing.T) {
	branch := func(name, hash string) git.GitRef {
		return git.GitRef{FullName: "refs/remotes/" + name, Name: name, Kind: git.RefRemote, Hash: hash}
	}
	tag := func(name, hash string) git.GitRef {
		return git.GitRef{FullName: "refs/tags/" + name, Name: name, Kind: git.RefTag, Hash: hash}
	}
	snapshot := func(refs ...git.GitRef) map[string]git.GitRef {
		snap := map[string]git.GitRef{}
		for _, r := range refs {
			snap[r.FullName] = r
		}
		return snap
	}
	tests := []struct {
		name          string
		before, after map[string]git.GitRef
		want          []refChange
	}{
		{
			name:   "nothing changed",
			before: snapshot(branch("origin/main", "a1"), tag("1.0", "t1")),
			after:  snapshot(branch("origin/main", "a1"), tag("1.0", "t1")),
			want:   nil,
		},
		{
			// tag names that sort before "origin/..." show that branches still come first
			name:   "first fetch",
			before: snapshot(),
			after:  snapshot(tag("1.0", "t1"), branch("origin/main", "a1"), branch("origin/dev", "d1")),
			want: []refChange{
				{kind: refAdded, ref: branch("origin/dev", "d1")},
				{kind: refAdded, ref: branch("origin/main", "a1")},
				{kind: refAdded, ref: tag("1.0", "t1")},
			},
		},
		{
			name:   "added, moved and deleted",
			before: snapshot(branch("origin/main", "a1"), branch("origin/old", "o1"), tag("1.0", "t1")),
			after:  snapshot(branch("origin/main", "a2"), branch("origin/new", "n1"), tag("1.1", "t2")),
			want: []refChange{
				{kind: refUpdated, ref: branch("origin/main", "a2"), oldHash: "a1"},
				{kind: refAdded, ref: branch("origin/new", "n1")},
				{kind: refDeleted, ref: branch("origin/old", "o1"), oldHash: "o1"},
				{kind: refDeleted, ref: tag("1.0", "t1"), oldHash: "t1"},
				{kind: refAdded, ref: tag("1.1", "t2")},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := diffRefSnapshots(tc.before, tc.after); !slices.Equal(got, tc.want) {
				t.Errorf("diffRefSnapshots() =\n%+v\nwant\n%+v", got, tc.want)
			}
		})
	}
}

func TestRefChangeRows(t *testing.T) {
	branch := git.GitRef{Name: "origin/main", Kind: git.RefRemote, Subject: "Fix the build"}
	tag := git.GitRef{Name: "v1.0", Kind: git.RefTag, Subject: "Release 1.0"}
	tests := []struct {
		name    string
		change  refChange
		label   string
		color   string
		commits string
		subject string
	}{
		{
			"new branch", refChange{kind: refAdded, ref: branch},
			"New branch", "Green", "", "Fix the build",
		},
		{
			"updated branch", refChange{kind: refUpdated, ref: branch, oldHash: "a1", added: 3},
			"Updated branch", "Yellow", "+3", "Fix the build",
		},
		{
			"updated tag with no new commits", refChange{kind: refUpdated, ref: tag, oldHash: "t1"},
			"Updated tag", "Yellow", "", "Release 1.0",
		},
		{
			"rewritten branch", refChange{kind: refForced, ref: branch, oldHash: "a1", added: 2, removed: 1},
			"Rewritten branch", "Magenta", "+2 / -1", "Fix the build",
		},
		{
			"deleted tag, whose old subject isn't shown", refChange{kind: refDeleted, ref: tag, oldHash: "t1"},
			"Deleted tag", "Red", "", "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			want := []ui.Cell{
				{Text: tc.label, Color: tc.color},
				{Text: tc.change.ref.Name},
				{Text: tc.commits},
				{Text: tc.subject, Color: "DarkGray"},
			}
			got := refChangeRows([]refChange{tc.change})
			if len(got) != 1 || !slices.Equal(got[0], want) {
				t.Errorf("refChangeRows(%+v) = %+v, want [%+v]", tc.change, got, want)
			}
		})
	}
}
