package commands

import (
	"ezgit/internal/gittest"
	"strings"
	"testing"
)

// e2eParents returns how many parents HEAD has: 1 for an ordinary commit, 2 for a merge commit.
func e2eParents(repo *gittest.Repo) int {
	return len(strings.Fields(e2eGit(repo, "rev-list", "--parents", "-n", "1", "HEAD"))) - 1
}

// e2eConflictRepo returns a repository with branch other checked out (see
// gittest.ConflictingBranches), after running `git args...`, which stops on a conflict in a.txt:
// merge main, rebase main or cherry-pick main.
func e2eConflictRepo(t *testing.T, args ...string) *gittest.Repo {
	t.Helper()
	repo := gittest.NewRepo(t)
	repo.ConflictingBranches()
	if out, ok := repo.TryGit(args...); ok {
		t.Fatalf("git %s should have stopped on a conflict, but it succeeded:\n%s", strings.Join(args, " "), out)
	}
	return repo
}

func TestE2EMergeBranch(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		mainMoved   bool
		want        string
		wantParents int
	}{
		{"fast-forward", false, "Fast-forward: main has no commits of its own since feature split off, so it will simply move up to match it. No merge commit is needed.", 1},
		{"merge commit", true, "Merge commit: main and feature both have new commits, so Git will create a merge commit that joins them.", 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eFeatureRepo(t, tc.mainMoved)
			out, code := runEzgit(t, repo, "y\n", "merge", "feature")
			ezgitCheck(t, out, code, 0, "Commits feature will bring in, newest first (1):", "feature work", "Files the merge will change (1):", "b.txt", tc.want, "Merge successful, no conflicts detected.")
			if got := e2eParents(repo); got != tc.wantParents {
				t.Errorf("HEAD has %d parent(s), want %d", got, tc.wantParents)
			}
			if got := repo.ReadFile("b.txt"); got != "feature\n" {
				t.Errorf("b.txt holds %q, want feature's %q", got, "feature\n")
			}
			if got := e2eGit(repo, "branch", "--show-current"); got != "main" {
				t.Errorf("the current branch is %q, want main", got)
			}
		})
	}
}

func TestE2EMergeBranchNotConfirmed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		input    string
		wantCode int
		want     string
	}{
		{"quit", "q\n", 0, "Quit. Nothing was merged."},
		{"no", "n\n", 0, "Quit. Nothing was merged."},
		{"end of input", "", 0, "Quit. Nothing was merged."},
		{"invalid answer", "x\n", 1, "Error: Invalid input 'x'. Expected 'y', 'd', or 'q'. Aborting."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eFeatureRepo(t, true)
			before := e2eGit(repo, "rev-parse", "HEAD")
			out, code := runEzgit(t, repo, tc.input, "merge", "feature")
			ezgitCheck(t, out, code, tc.wantCode, "Merge feature into main?", tc.want)
			ezgitCheckAbsent(t, out, "Merge successful")
			if after := e2eGit(repo, "rev-parse", "HEAD"); after != before {
				t.Errorf("HEAD moved from %s to %s, but nothing should have been merged", before, after)
			}
		})
	}
}

// TestE2EMergeNoCommitFastForward checks that `ezgit merge --no-commit` on a branch that merges by
// fast-forward doesn't falsely claim Git stops before committing: a true fast-forward has nothing
// left to review, and the merge finishes straight away with no MERGE_HEAD.
func TestE2EMergeNoCommitFastForward(t *testing.T) {
	t.Parallel()
	repo := e2eFeatureRepo(t, false)
	out, code := runEzgit(t, repo, "y\n", "merge", "feature", "--no-commit")
	ezgitCheck(t, out, code, 0,
		"Fast-forward: main has no commits of its own since feature split off, so it will simply move up to match it. No merge commit is needed.",
		"Merge prepared without committing, no conflicts detected.",
	)
	ezgitCheckAbsent(t, out, "Git stops before committing", "ezgit merge --continue", "ezgit merge --abort")
	if e2eExists(t, repo, ".git/MERGE_HEAD") {
		t.Error("MERGE_HEAD should not exist after a fast-forward")
	}
}

func TestE2EMergeNothingToMerge(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		branch   string
		wantCode int
		want     string
	}{
		{"already up to date", "feature", 0, "Already up to date: feature has no commits that main doesn't already have."},
		{"unknown branch", "nope", 1, "Error: could not find a branch or commit called 'nope'. Check the name, or add --fetch if it only exists on the remote. Aborting."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eRepo(t)
			repo.Git("branch", "feature")
			before := e2eGit(repo, "rev-parse", "HEAD")
			out, code := runEzgit(t, repo, "", "merge", tc.branch)
			ezgitCheck(t, out, code, tc.wantCode, tc.want)
			ezgitCheckAbsent(t, out, "Input 'y' for yes, 'd' to inspect the differences")
			if after := e2eGit(repo, "rev-parse", "HEAD"); after != before {
				t.Errorf("HEAD moved from %s to %s, but nothing should have been merged", before, after)
			}
		})
	}
}

// TestE2EMergeBlockedByUncommittedChanges checks that a merge isn't started when it would change a
// file that has uncommitted changes.
func TestE2EMergeBlockedByUncommittedChanges(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	repo.Git("switch", "-q", "-c", "feature")
	repo.WriteFile("a.txt", "feature\n")
	repo.CommitAll("feature work")
	repo.Git("switch", "-q", "main")
	repo.WriteFile("a.txt", "local\n")
	out, code := runEzgit(t, repo, "", "merge", "feature")
	ezgitCheck(t, out, code, 1,
		"you have uncommitted changes here too",
		"Merging blocked: you have uncommitted changes in 1 file(s) that 'feature' also touches (flagged above).",
	)
	if got := repo.ReadFile("a.txt"); got != "local\n" {
		t.Errorf("a.txt holds %q, want the uncommitted %q", got, "local\n")
	}
	if got := e2eGit(repo, "log", "-1", "--format=%s"); got != "base" {
		t.Errorf("the last commit is %q, want base", got)
	}
}

func TestE2EMergeConflict(t *testing.T) {
	t.Parallel()
	repo := gittest.NewRepo(t)
	repo.ConflictingBranches()
	out, code := runEzgit(t, repo, "y\n", "merge", "main")
	ezgitCheck(t, out, code, 1,
		"Merge commit: other and main both have new commits, so Git will create a merge commit that joins them.",
		"Error: Merge conflicts detected. Aborting.",
		" - a.txt",
		">>>>>>> main",
		"ezgit merge --continue",
		"ezgit merge --abort",
	)
	if !e2eExists(t, repo, ".git/MERGE_HEAD") {
		t.Error("the merge should have stopped part-way, but MERGE_HEAD is missing")
	}
}

// TestE2EMergeSteps finishes or cancels a merge of main into other that stopped on a conflict in
// a.txt. Before running ezgit, a.txt is overwritten with content (unless it is ""), then staged if
// stage is set.
func TestE2EMergeSteps(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		content     string
		stage       bool
		step        string
		wantCode    int
		wants       []string
		wantMerging bool
		wantParents int
		wantA       string // what a.txt holds afterwards; "" skips the check
	}{
		{
			name: "abort", step: "--abort",
			wants:       []string{"Merge cancelled. Your branch is back to how it was before the merge started."},
			wantParents: 1, wantA: "theirs\n",
		},
		{
			name: "continue with the conflict unresolved", step: "--continue", wantCode: 1,
			wants:       []string{"Warning: these file(s) have unresolved conflicts:", " - a.txt"},
			wantMerging: true, wantParents: 1,
		},
		{
			name: "continue with conflict markers staged", stage: true, step: "--continue", wantCode: 1,
			wants:       []string{"Warning: these staged file(s) still contain conflict markers", "git commit --no-edit"},
			wantMerging: true, wantParents: 1,
		},
		{
			name: "continue once resolved", content: "resolved\n", stage: true, step: "--continue",
			wants:       []string{"Merge complete."},
			wantParents: 2, wantA: "resolved\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eConflictRepo(t, "merge", "main")
			if tc.content != "" {
				repo.WriteFile("a.txt", tc.content)
			}
			if tc.stage {
				repo.Git("add", "a.txt")
			}
			out, code := runEzgit(t, repo, "", "merge", tc.step)
			ezgitCheck(t, out, code, tc.wantCode, tc.wants...)
			if got := e2eExists(t, repo, ".git/MERGE_HEAD"); got != tc.wantMerging {
				t.Errorf("merge in progress = %v, want %v", got, tc.wantMerging)
			}
			if got := e2eParents(repo); got != tc.wantParents {
				t.Errorf("HEAD has %d parent(s), want %d", got, tc.wantParents)
			}
			if tc.wantA != "" {
				if got := repo.ReadFile("a.txt"); got != tc.wantA {
					t.Errorf("a.txt holds %q, want %q", got, tc.wantA)
				}
			}
		})
	}
}

func TestE2EMergeNothingInProgress(t *testing.T) {
	t.Parallel()
	tests := []struct {
		step string
		want string
	}{
		{"--abort", "There is no merge in progress, so there is nothing to abort."},
		{"--continue", "There is no merge in progress, so there is nothing to finish."},
	}
	for _, tc := range tests {
		t.Run(tc.step, func(t *testing.T) {
			t.Parallel()
			repo := e2eRepo(t)
			out, code := runEzgit(t, repo, "", "merge", tc.step)
			ezgitCheck(t, out, code, 1, tc.want)
		})
	}
}

func TestE2EMergeDuringARebase(t *testing.T) {
	t.Parallel()
	repo := e2eConflictRepo(t, "rebase", "main")
	out, code := runEzgit(t, repo, "", "merge", "main")
	ezgitCheck(t, out, code, 1,
		"Error: a rebase is in progress. Finish or cancel it before starting a merge.",
		"ezgit rebase --continue",
		"ezgit rebase --abort",
	)
	if !e2eExists(t, repo, ".git/rebase-merge") {
		t.Error("the rebase should still be in progress, but .git/rebase-merge is missing")
	}
}

// TestE2EMergeDriftCheck runs ezgit merge without a branch while feature is a commit behind main.
// With no remote, feature is compared with the local main.
func TestE2EMergeDriftCheck(t *testing.T) {
	t.Parallel()
	const behind = "Your branch is 1 commit behind your local branch (main)."
	tests := []struct {
		name        string
		input       string
		wantCode    int
		wants       []string
		wantParents int
	}{
		{"merge", "y\n", 0, []string{behind, "Merge successful, no conflicts detected.", "Drift check and merge resolution complete, no blocking issues detected."}, 2},
		{"decline", "n\n", 0, []string{behind, "Skipping merge from 'main' for now.", "Drift check complete. You chose not to merge updates from the following branch(es):", " - main"}, 1},
		// quitting the drift check exits 0, same as quitting anywhere else
		{"quit", "q\n", 0, []string{behind, "Quit."}, 1},
		{"end of input", "", 0, []string{behind, "Quit."}, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eFeatureRepo(t, true)
			repo.Git("switch", "-q", "feature")
			out, code := runEzgit(t, repo, tc.input, "merge")
			ezgitCheck(t, out, code, tc.wantCode, tc.wants...)
			if got := e2eParents(repo); got != tc.wantParents {
				t.Errorf("HEAD has %d parent(s), want %d", got, tc.wantParents)
			}
			if got := e2eGit(repo, "branch", "--show-current"); got != "feature" {
				t.Errorf("the current branch is %q, want feature", got)
			}
		})
	}
}

func TestE2EMergeDriftCheckUpToDate(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	out, code := runEzgit(t, repo, "", "merge")
	ezgitCheck(t, out, code, 0, "Drift check and merge resolution complete, no blocking issues detected.")
	ezgitCheckAbsent(t, out, "commits behind")
}

// TestE2EMergeDriftCheckRemoteUpstream checks the wording used when the upstream being compared
// against really is a remote-tracking branch, unlike TestE2EMergeDriftCheck's local-only trunk.
func TestE2EMergeDriftCheckRemoteUpstream(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	remote := gittest.NewBareRepo(t)
	repo.Git("remote", "add", "origin", remote.Root)
	repo.Git("push", "-q", "-u", "origin", "main")

	// advance the remote-tracking ref past main without touching main itself, so the drift check
	// reports main as one commit behind origin/main
	repo.Git("switch", "-q", "-c", "ahead")
	repo.WriteFile("d.txt", "ahead\n")
	repo.CommitAll("ahead work")
	aheadSHA := strings.TrimSpace(e2eGit(repo, "rev-parse", "ahead"))
	repo.Git("switch", "-q", "main")
	repo.Git("branch", "-D", "ahead")
	repo.Git("update-ref", "refs/remotes/origin/main", aheadSHA)

	out, code := runEzgit(t, repo, "n\n", "merge")
	ezgitCheck(t, out, code, 0,
		"Your branch is 1 commit behind its remote counterpart (origin/main).",
	)
	ezgitCheckAbsent(t, out, "your local branch")
}
