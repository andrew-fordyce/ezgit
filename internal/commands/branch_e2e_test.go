package commands

import (
	"ezgit/internal/gittest"
	"testing"
)

// e2eBranches returns the repository's local branches, one per line, in alphabetical order.
func e2eBranches(repo *gittest.Repo) string {
	return e2eGit(repo, "for-each-ref", "--format=%(refname:short)", "refs/heads")
}

// TestE2EBranchChoicesCaseSensitive checks that a local branch and a differently-cased
// remote-tracking branch (two distinct refs; Git branch names are case-sensitive) both show up
// as separate choices, rather than one hiding the other.
func TestE2EBranchChoicesCaseSensitive(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	repo.Git("branch", "Fix")
	head := e2eGit(repo, "rev-parse", "HEAD")
	repo.Git("update-ref", "refs/remotes/origin/fix", head)

	out, code := runEzgit(t, repo, "q\n", "branch", "new-feature")
	ezgitCheck(t, out, code, 0, "Branches available as a base:", "Fix", "fix")
}

// TestE2EBranchCreate names the new branch on the command line, and answers the base picker
// (blank picks the current branch, main).
func TestE2EBranchCreate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		branch       string
		input        string
		wantCode     int
		want         string
		wantBranches string
		wantCurrent  string
	}{
		{"new branch", "feature", "\n", 0, "Switched to a new branch 'feature', based on 'main'.", "feature\nmain", "feature"},
		{"spaces become hyphens", "my feature", "\n", 0, "Switched to a new branch 'my-feature', based on 'main'.", "main\nmy-feature", "my-feature"},
		{"invalid name", "bad..name", "\n", 1, "Error: Invalid Git branch name 'bad..name'. Aborting.", "main", "main"},
		{"quit at the base", "feature", "q\n", 0, "Quit.", "main", "main"},
		{"end of input", "feature", "", 0, "Quit.", "main", "main"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eRepo(t)
			out, code := runEzgit(t, repo, tc.input, "branch", tc.branch)
			ezgitCheck(t, out, code, tc.wantCode, "Branches available as a base:", tc.want)
			if got := e2eBranches(repo); got != tc.wantBranches {
				t.Errorf("branches are %q, want %q", got, tc.wantBranches)
			}
			if got := e2eGit(repo, "branch", "--show-current"); got != tc.wantCurrent {
				t.Errorf("the current branch is %q, want %q", got, tc.wantCurrent)
			}
		})
	}
}

// TestE2EBranchCreateWithChanges checks the choice offered when a.txt has uncommitted changes:
// carry them onto the new branch, stash them, or quit.
func TestE2EBranchCreateWithChanges(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		input       string
		want        string
		wantCurrent string
		wantStatus  string // git status --porcelain afterwards
		wantStashes string
	}{
		{"carry", "c\n\n", "Continuing, these changes will carry onto the new branch.", "feature", " M a.txt\n", ""},
		{"stash", "s\n\n", "Local changes stashed, if you want these changes back, run:", "feature", "", "On main: gitbranch auto-stash before branch switch"},
		{"quit", "q\n", "Quit.", "main", " M a.txt\n", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eRepo(t)
			repo.WriteFile("a.txt", "changed\n")
			out, code := runEzgit(t, repo, tc.input, "branch", "feature")
			ezgitCheck(t, out, code, 0, "Warning: You have uncommitted changes in 1 file(s):", tc.want)
			if got := e2eGit(repo, "branch", "--show-current"); got != tc.wantCurrent {
				t.Errorf("the current branch is %q, want %q", got, tc.wantCurrent)
			}
			if got := repo.Git("status", "--porcelain"); got != tc.wantStatus {
				t.Errorf("git status is %q, want %q", got, tc.wantStatus)
			}
			if got := e2eGit(repo, "stash", "list", "--format=%gs"); got != tc.wantStashes {
				t.Errorf("stash list is %q, want %q", got, tc.wantStashes)
			}
		})
	}
}

// TestE2EBranchDelete deletes feature, which is either level with main (so deleting it loses
// nothing) or a commit ahead of it (so that commit would be lost).
func TestE2EBranchDelete(t *testing.T) {
	t.Parallel()
	const (
		nothingLost = "Every commit on 'feature' is also on another branch or tag, so no work is lost by deleting it."
		oneLost     = "Warning: 1 commit(s) exist only on 'feature'."
		deleted     = "Deleted the branch 'feature' (it pointed at "
	)
	tests := []struct {
		name         string
		ahead        bool // feature has a commit main doesn't
		args         []string
		input        string
		wantCode     int
		wants        []string
		wantBranches string
	}{
		{"nothing lost, yes", false, []string{"-d", "feature"}, "y\n", 0, []string{nothingLost, deleted}, "main"},
		{"nothing lost, no", false, []string{"-d", "feature"}, "n\n", 0, []string{nothingLost, "Quit."}, "feature\nmain"},
		{"commit lost, name typed", true, []string{"-d", "feature"}, "feature\n", 0, []string{oneLost, deleted}, "main"},
		{"commit lost, y isn't enough", true, []string{"-d", "feature"}, "y\n", 0, []string{oneLost, "Quit. The branch was not deleted."}, "feature\nmain"},
		{"force, yes", true, []string{"-D", "feature"}, "y\n", 0, []string{oneLost, deleted}, "main"},
		{"force, no", true, []string{"-D", "feature"}, "n\n", 0, []string{oneLost, "Quit."}, "feature\nmain"},
		{"no such branch", false, []string{"-d", "nope"}, "", 1, []string{"Error: there is no local branch called 'nope'. Aborting."}, "feature\nmain"},
		{"current branch", false, []string{"-d", "main"}, "", 1, []string{"Error: you're on 'main', and Git can't delete the branch you're on. Aborting."}, "feature\nmain"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var repo *gittest.Repo
			if tc.ahead {
				repo = e2eFeatureRepo(t, false)
			} else {
				repo = e2eRepo(t)
				repo.Git("branch", "feature")
			}
			out, code := runEzgit(t, repo, tc.input, append([]string{"branch"}, tc.args...)...)
			ezgitCheck(t, out, code, tc.wantCode, tc.wants...)
			if got := e2eBranches(repo); got != tc.wantBranches {
				t.Errorf("branches are %q, want %q", got, tc.wantBranches)
			}
		})
	}
}
