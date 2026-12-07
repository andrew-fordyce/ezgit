package commands

import (
	git "ezgit/internal/git"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestMergeStatusStops(t *testing.T) {
	tests := []struct {
		status mergeStatus
		want   bool
	}{
		{mergeOK, false},
		{mergeContinue, false},
		{mergeQuit, true},
		{mergeConflict, true},
		{mergeBlocked, true},
		{mergeError, true},
		{mergeDone, false},
		{mergeClean, false},
		{mergeStashed, false},
		{mergeAnyway, false},
	}
	for _, tc := range tests {
		if got := tc.status.stops(); got != tc.want {
			t.Errorf("%q.stops() = %t, want %t", tc.status, got, tc.want)
		}
	}
}

func TestMergeRequestArgs(t *testing.T) {
	tests := []struct {
		name string
		req  mergeRequest
		want []string
	}{
		{"plain", mergeRequest{branch: "feature/x"}, []string{"merge", "feature/x"}},
		{"squash", mergeRequest{branch: "origin/main", squash: true}, []string{"merge", "--squash", "origin/main"}},
		{
			"options come before the branch",
			mergeRequest{branch: "feature/x", noFF: true, noCommit: true},
			[]string{"merge", "--no-ff", "--no-commit", "feature/x"},
		},
		{"fast-forward only", mergeRequest{branch: "main", ffOnly: true}, []string{"merge", "--ff-only", "main"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.req.args(); !slices.Equal(got, tc.want) {
				t.Errorf("%+v.args() = %q, want %q", tc.req, got, tc.want)
			}
		})
	}
}

func TestMergeRequestHasOptions(t *testing.T) {
	tests := []struct {
		name string
		req  mergeRequest
		want bool
	}{
		{"just a branch", mergeRequest{branch: "main"}, false},
		{"squash", mergeRequest{branch: "main", squash: true}, true},
		{"no-ff", mergeRequest{branch: "main", noFF: true}, true},
		{"ff-only", mergeRequest{branch: "main", ffOnly: true}, true},
		{"no-commit", mergeRequest{branch: "main", noCommit: true}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.req.hasOptions(); got != tc.want {
				t.Errorf("%+v.hasOptions() = %t, want %t", tc.req, got, tc.want)
			}
		})
	}
}

func TestMergeRequestProblem(t *testing.T) {
	tests := []struct {
		name string
		req  mergeRequest
		want string
	}{
		{"no-ff alone", mergeRequest{branch: "main", noFF: true}, ""},
		{"squash without committing", mergeRequest{branch: "main", squash: true, noCommit: true}, ""},
		{"squash, fast-forward only", mergeRequest{branch: "main", squash: true, ffOnly: true}, ""},
		{
			"squash and no-ff",
			mergeRequest{branch: "main", squash: true, noFF: true},
			"--squash and --no-ff can't be used together: a squash never creates a merge commit",
		},
		{
			"ff-only and no-ff",
			mergeRequest{branch: "main", ffOnly: true, noFF: true},
			"--ff-only and --no-ff can't be used together: one forbids a merge commit, the other forces one",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.req.problem(); got != tc.want {
				t.Errorf("%+v.problem() = %q, want %q", tc.req, got, tc.want)
			}
		})
	}
}

func TestSplitRemoteRef(t *testing.T) {
	tests := []struct {
		name       string
		ref        string
		remotes    []string
		wantRemote string
		wantBranch string
	}{
		{"remote branch", "origin/feature/x", []string{"origin"}, "origin", "feature/x"},
		{"local branch", "feature/x", []string{"origin"}, "", "feature/x"},
		{"the longest remote wins", "team/a/fix", []string{"team", "team/a"}, "team/a", "fix"},
		{"the longest remote wins in any order", "team/a/fix", []string{"team/a", "team"}, "team/a", "fix"},
		{"just the remote name", "origin", []string{"origin"}, "", "origin"},
		{"remote name is only a prefix", "originals/x", []string{"origin"}, "", "originals/x"},
		{"no remotes", "origin/main", nil, "", "origin/main"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			remote, branch := splitRemoteRef(tc.ref, tc.remotes)
			if remote != tc.wantRemote || branch != tc.wantBranch {
				t.Errorf("splitRemoteRef(%q, %q) = %q, %q; want %q, %q",
					tc.ref, tc.remotes, remote, branch, tc.wantRemote, tc.wantBranch)
			}
		})
	}
}

func TestCommitNoun(t *testing.T) {
	tests := []struct {
		n    int
		want string
	}{
		{0, "commits"},
		{1, "commit"},
		{2, "commits"},
		{-1, "commits"},
	}
	for _, tc := range tests {
		if got := commitNoun(tc.n); got != tc.want {
			t.Errorf("commitNoun(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

func TestIsRemoteRef(t *testing.T) {
	remotes := []git.RemoteInfo{{Name: "origin"}, {Name: "upstream"}}
	tests := []struct {
		name string
		ref  string
		want bool
	}{
		{"remote-tracking branch", "origin/main", true},
		{"another configured remote", "upstream/main", true},
		// trunkInfo.RemoteName is just the branch name when there is no remote, so a plain name
		// must not be mistaken for a remote-tracking ref
		{"local-only trunk name", "main", false},
		{"no remotes configured", "main", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isRemoteRef(tc.ref, remotes); got != tc.want {
				t.Errorf("isRemoteRef(%q, %v) = %t, want %t", tc.ref, remotes, got, tc.want)
			}
		})
	}
}

func TestSortedUnique(t *testing.T) {
	tests := []struct {
		name   string
		values []string
		want   []string
	}{
		{"none", nil, nil},
		{"duplicates are removed", []string{"origin/main", "main", "origin/main"}, []string{"main", "origin/main"}},
		{"sorted without regard to case", []string{"main", "Feature", "apple"}, []string{"apple", "Feature", "main"}},
		{"names differing only in case count once", []string{"Main", "main", "MAIN"}, []string{"Main"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := sortedUnique(tc.values); !slices.Equal(got, tc.want) {
				t.Errorf("sortedUnique(%q) = %q, want %q", tc.values, got, tc.want)
			}
		})
	}
}

func TestDescribeMerge(t *testing.T) {
	const (
		fastForward  = "Fast-forward: main has no commits of its own since feature split off, so it will simply move up to match it. No merge commit is needed."
		noFFMerge    = "Merge commit (--no-ff): a fast-forward was possible, but a merge commit will record that feature was merged in."
		mergeCommit  = "Merge commit: main and feature both have new commits, so Git will create a merge commit that joins them."
		noCommitNote = " With --no-commit, Git stops before committing so you can review the result first."
	)
	tests := []struct {
		name  string
		req   mergeRequest
		ahead int
		want  string
	}{
		{
			"squash, even with no-commit", mergeRequest{branch: "feature", squash: true, noCommit: true}, 2,
			"Squash: every change from feature will be staged on main as one set, ready for you to commit. feature's history won't be linked to main.",
		},
		{"fast-forward", mergeRequest{branch: "feature"}, 0, fastForward},
		{"fast-forward only", mergeRequest{branch: "feature", ffOnly: true}, 0, fastForward},
		{"no-ff when a fast-forward was possible", mergeRequest{branch: "feature", noFF: true}, 0, noFFMerge},
		{"both branches have new commits", mergeRequest{branch: "feature"}, 3, mergeCommit},
		{"no-commit", mergeRequest{branch: "feature", noCommit: true}, 3, mergeCommit + noCommitNote},
		{"no-ff and no-commit", mergeRequest{branch: "feature", noFF: true, noCommit: true}, 0, noFFMerge + noCommitNote},
		// a true fast-forward has nothing to stop for: --no-commit shouldn't claim it will
		{"fast-forward with no-commit has nothing to stop for", mergeRequest{branch: "feature", noCommit: true}, 0, fastForward},
		{"fast-forward only with no-commit has nothing to stop for", mergeRequest{branch: "feature", ffOnly: true, noCommit: true}, 0, fastForward},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := describeMerge(tc.req, "main", tc.ahead); got != tc.want {
				t.Errorf("describeMerge(%+v, \"main\", %d) = %q, want %q", tc.req, tc.ahead, got, tc.want)
			}
		})
	}
}

func TestMergeIncomingName(t *testing.T) {
	// Every MERGE_MSG here names what is coming in, so `git name-rev` is never needed.
	tests := []struct {
		name string
		msg  string
		want string
	}{
		{"branch, with the conflicts listed", "Merge branch 'feature/x'\n\n# Conflicts:\n#\ta.txt\n", "feature/x"},
		{"branch merged into another branch", "Merge branch 'feature/x' into topic\n", "feature/x"},
		{"branch name containing an apostrophe", "Merge branch 'it's'\n", "it's"},
		{"branch name with an apostrophe, merged into another branch", "Merge branch 'it's' into topic\n", "it's"},
		{"remote-tracking branch", "Merge remote-tracking branch 'origin/feature/x'\n", "origin/feature/x"},
		{"remotes/ prefix is dropped", "Merge remote-tracking branch 'remotes/origin/feature/x'\n", "origin/feature/x"},
		{"commit", "Merge commit 'fa24074'\n", "fa24074"},
		{"tag", "Merge tag 'v1.0'\n\nRelease 1.0\n", "v1.0"},
		{"tag merged into another branch", "Merge tag 'v1.0' into topic\n", "v1.0"},
		{"HEAD names no branch, so the fallback is used", "Merge remote-tracking branch 'origin/HEAD'\n", "origin/main"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gitDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(gitDir, "MERGE_MSG"), []byte(tc.msg), 0o644); err != nil {
				t.Fatal(err)
			}
			if got := mergeIncomingName(gitDir, gitDir, "origin/main"); got != tc.want {
				t.Errorf("mergeIncomingName() with MERGE_MSG %q = %q, want %q", tc.msg, got, tc.want)
			}
		})
	}
}
