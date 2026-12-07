package commands

import (
	"ezgit/internal/gittest"
	"testing"
)

// TestE2ECherryPick copies feature's commit onto main, which has moved on, by naming it or by
// choosing it from the list of feature's commits that main doesn't have.
func TestE2ECherryPick(t *testing.T) {
	t.Parallel()
	const listed = "Commits on feature that main doesn't have, oldest first:"
	tests := []struct {
		name  string
		args  []string
		input string
		wants []string
	}{
		{"named", []string{"feature"}, "y\n", nil},
		{"chosen by ID", []string{"--from", "feature"}, "1\ny\n", []string{listed, "feature work"}},
		{"all chosen", []string{"--from", "feature"}, "a\ny\n", []string{listed, "feature work"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eFeatureRepo(t, true)
			original := e2eGit(repo, "rev-parse", "feature")
			out, code := runEzgit(t, repo, tc.input, append([]string{"cherry-pick"}, tc.args...)...)
			ezgitCheck(t, out, code, 0, append([]string{
				"Commits that will be copied onto main (1):",
				"Each commit will be copied onto main as a new commit with the same changes and message.",
				"Copy 1 commit(s) onto main?",
				"Copied 1 commit(s) onto main.",
				"Commits on main now, newest first (1):",
			}, tc.wants...)...)
			if got := e2eGit(repo, "log", "-1", "--format=%s"); got != "feature work" {
				t.Errorf("the last commit is %q, want the copied feature work", got)
			}
			if got := e2eGit(repo, "log", "-1", "--format=%s", "HEAD~1"); got != "main work" {
				t.Errorf("the commit before the copy is %q, want main work", got)
			}
			if got := e2eGit(repo, "rev-parse", "HEAD"); got == original {
				t.Error("the copy should be a new commit, but HEAD is feature's own commit")
			}
			if got := repo.ReadFile("b.txt"); got != "feature\n" {
				t.Errorf("b.txt holds %q, want feature's %q", got, "feature\n")
			}
		})
	}
}

func TestE2ECherryPickNothingCopied(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		args     []string
		input    string
		wantCode int
		want     string
	}{
		{"not confirmed", []string{"feature"}, "n\n", 0, "Quit. Nothing was copied."},
		{"end of input at the confirmation", []string{"feature"}, "", 0, "Quit. Nothing was copied."},
		{"quit at the list", []string{"--from", "feature"}, "q\n", 0, "Quit. Nothing was copied."},
		{"end of input at the list", []string{"--from", "feature"}, "", 0, "Quit. Nothing was copied."},
		{"ID out of range", []string{"--from", "feature"}, "5\n", 1, "Error: ID(s) 5 are out of range (1-1). Aborting."},
		{"unknown branch", []string{"--from", "nope"}, "", 1, "Error: could not find a branch called 'nope'. Check the name (ezgit switch lists your branches). Aborting."},
		{"unknown commit", []string{"nope"}, "", 1, "Error: could not find the commit(s) 'nope'. Check the hashes or branch names (ezgit log shows them). Aborting."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eFeatureRepo(t, true)
			before := e2eGit(repo, "rev-parse", "HEAD")
			out, code := runEzgit(t, repo, tc.input, append([]string{"cherry-pick"}, tc.args...)...)
			ezgitCheck(t, out, code, tc.wantCode, tc.want)
			ezgitCheckAbsent(t, out, "Copied ")
			if after := e2eGit(repo, "rev-parse", "HEAD"); after != before {
				t.Errorf("HEAD moved from %s to %s, but nothing should have been copied", before, after)
			}
		})
	}
}

// TestE2ECherryPickNothingToCopy uses --from with a branch whose commits main already has: the
// same commits, or copies of them.
func TestE2ECherryPickNothingToCopy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup func(t *testing.T) *gittest.Repo
	}{
		{"same commits", func(t *testing.T) *gittest.Repo {
			repo := e2eRepo(t)
			repo.Git("branch", "feature")
			return repo
		}},
		{"already copied", func(t *testing.T) *gittest.Repo {
			repo := e2eFeatureRepo(t, true)
			repo.Git("cherry-pick", "feature")
			return repo
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := tc.setup(t)
			before := e2eGit(repo, "rev-parse", "HEAD")
			out, code := runEzgit(t, repo, "", "cherry-pick", "--from", "feature")
			ezgitCheck(t, out, code, 0, "Nothing to cherry-pick: every commit on feature is already on main.")
			ezgitCheckAbsent(t, out, "Input the IDs of the commits to copy")
			if after := e2eGit(repo, "rev-parse", "HEAD"); after != before {
				t.Errorf("HEAD moved from %s to %s, but nothing should have been copied", before, after)
			}
		})
	}
}

func TestE2ECherryPickWithUncommittedChanges(t *testing.T) {
	t.Parallel()
	repo := e2eFeatureRepo(t, true)
	repo.WriteFile("a.txt", "changed\n")
	before := e2eGit(repo, "rev-parse", "HEAD")
	out, code := runEzgit(t, repo, "", "cherry-pick", "feature")
	ezgitCheck(t, out, code, 1, "Cherry-pick blocked: you have uncommitted changes in 1 file(s).")
	ezgitCheckAbsent(t, out, "Copy 1 commit(s) onto main?")
	if after := e2eGit(repo, "rev-parse", "HEAD"); after != before {
		t.Errorf("HEAD moved from %s to %s, but nothing should have been copied", before, after)
	}
	if got := repo.ReadFile("a.txt"); got != "changed\n" {
		t.Errorf("a.txt holds %q, want the uncommitted %q", got, "changed\n")
	}
}

func TestE2ECherryPickConflict(t *testing.T) {
	t.Parallel()
	repo := gittest.NewRepo(t)
	repo.ConflictingBranches()
	out, code := runEzgit(t, repo, "y\n", "cherry-pick", "main")
	ezgitCheck(t, out, code, 1,
		"Copy 1 commit(s) onto other?",
		"The cherry-pick stopped because the commit being copied conflicts with your branch.",
		" - a.txt",
		"ezgit cherry-pick --continue",
		"ezgit cherry-pick --skip",
		"ezgit cherry-pick --abort",
	)
	if !e2eExists(t, repo, ".git/CHERRY_PICK_HEAD") {
		t.Error("the cherry-pick should have stopped part-way, but CHERRY_PICK_HEAD is missing")
	}
}

// TestE2ECherryPickSteps carries on, skips or cancels copying main's commit ("ours") onto other,
// which stopped on a conflict in a.txt. Before running ezgit, a.txt is overwritten with content
// (unless it is ""), then staged if stage is set. Once the cherry-pick is over, other's last commit
// is wantSubject, and other has wantCommits commits.
func TestE2ECherryPickSteps(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		content     string
		stage       bool
		step        string
		wantCode    int
		wants       []string
		wantPicking bool
		wantSubject string
		wantCommits string
		wantA       string
	}{
		{
			name: "abort", step: "--abort",
			wants:       []string{"Cherry-pick cancelled. Your branch is back to how it was before it started."},
			wantSubject: "theirs", wantCommits: "2", wantA: "theirs\n",
		},
		{
			name: "continue with the conflict unresolved", step: "--continue", wantCode: 1,
			wants:       []string{"Warning: these file(s) have unresolved conflicts:", " - a.txt"},
			wantPicking: true,
		},
		{
			name: "continue with conflict markers staged", stage: true, step: "--continue", wantCode: 1,
			wants:       []string{"Warning: these staged file(s) still contain conflict markers", "git cherry-pick --no-edit --continue"},
			wantPicking: true,
		},
		{
			name: "continue once resolved", content: "resolved\n", stage: true, step: "--continue",
			wants:       []string{"Cherry-pick complete."},
			wantSubject: "ours", wantCommits: "3", wantA: "resolved\n",
		},
		{
			name: "skip", step: "--skip",
			wants:       []string{"Cherry-pick complete."},
			wantSubject: "theirs", wantCommits: "2", wantA: "theirs\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eConflictRepo(t, "cherry-pick", "main")
			if tc.content != "" {
				repo.WriteFile("a.txt", tc.content)
			}
			if tc.stage {
				repo.Git("add", "a.txt")
			}
			out, code := runEzgit(t, repo, "", "cherry-pick", tc.step)
			ezgitCheck(t, out, code, tc.wantCode, tc.wants...)
			if got := e2eExists(t, repo, ".git/CHERRY_PICK_HEAD"); got != tc.wantPicking {
				t.Fatalf("cherry-pick in progress = %v, want %v", got, tc.wantPicking)
			}
			if tc.wantPicking {
				return
			}
			if got := e2eGit(repo, "log", "-1", "--format=%s"); got != tc.wantSubject {
				t.Errorf("the last commit is %q, want %q", got, tc.wantSubject)
			}
			if got := e2eGit(repo, "rev-list", "--count", "HEAD"); got != tc.wantCommits {
				t.Errorf("other has %s commits, want %s", got, tc.wantCommits)
			}
			if got := repo.ReadFile("a.txt"); got != tc.wantA {
				t.Errorf("a.txt holds %q, want %q", got, tc.wantA)
			}
		})
	}
}

func TestE2ECherryPickNothingInProgress(t *testing.T) {
	t.Parallel()
	tests := []struct {
		step string
		want string
	}{
		{"--continue", "There is no cherry-pick in progress, so there is nothing to continue."},
		{"--skip", "There is no cherry-pick in progress, so there is nothing to skip."},
		{"--abort", "There is no cherry-pick in progress, so there is nothing to abort."},
	}
	for _, tc := range tests {
		t.Run(tc.step, func(t *testing.T) {
			t.Parallel()
			repo := e2eRepo(t)
			out, code := runEzgit(t, repo, "", "cherry-pick", tc.step)
			ezgitCheck(t, out, code, 1, tc.want)
		})
	}
}
