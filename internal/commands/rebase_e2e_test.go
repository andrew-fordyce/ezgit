package commands

import (
	"ezgit/internal/gittest"
	"testing"
)

// TestE2ERebaseOntoBranch rebases feature (a commit ahead of main) onto main after main has moved
// on, which replays feature's commit, and main onto feature, which only has to move main up.
func TestE2ERebaseOntoBranch(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		mainMoved bool
		branch    string
		onto      string
		want      string
	}{
		{"replay", true, "feature", "main", "Your 1 commit(s) will be replayed, one by one, on top of 'main'. Each gets a new hash."},
		{"move up", false, "main", "feature", "'main' has no commits of its own, so it will simply move up to match 'feature'."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eFeatureRepo(t, tc.mainMoved)
			repo.Git("switch", "-q", tc.branch)
			out, code := runEzgit(t, repo, "y\n", "rebase", tc.onto)
			ezgitCheck(t, out, code, 0,
				tc.want,
				"Rebase '"+tc.branch+"' onto '"+tc.onto+"'? Input 'y' for yes or 'n' for no",
				"Rebased '"+tc.branch+"' onto '"+tc.onto+"'.",
			)
			if _, ok := repo.TryGit("merge-base", "--is-ancestor", tc.onto, "HEAD"); !ok {
				t.Errorf("%s isn't built on top of %s", tc.branch, tc.onto)
			}
			if got := e2eGit(repo, "log", "-1", "--format=%s"); got != "feature work" {
				t.Errorf("the last commit is %q, want feature work", got)
			}
			if got := e2eGit(repo, "branch", "--show-current"); got != tc.branch {
				t.Errorf("the current branch is %q, want %s", got, tc.branch)
			}
		})
	}
}

// TestE2ERebasePreviewListsCommits checks that the commits new on the target branch, and the
// commits that will be replayed, are actually printed: ezgit used to fetch them with
// git.RecentCommits and then discard the result without ever showing them.
func TestE2ERebasePreviewListsCommits(t *testing.T) {
	t.Parallel()
	repo := e2eFeatureRepo(t, true)
	repo.Git("switch", "-q", "feature")
	out, code := runEzgit(t, repo, "y\n", "rebase", "main")
	ezgitCheck(t, out, code, 0,
		"Commits new on 'main' (1):", "main work",
		"Your commits that will be replayed on top of 'main' (1):", "feature work",
	)
}

func TestE2ERebaseNotConfirmed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
	}{
		{"no", "n\n"},
		{"anything but y", "yes please\n"},
		{"end of input", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eFeatureRepo(t, true)
			repo.Git("switch", "-q", "feature")
			before := e2eGit(repo, "rev-parse", "HEAD")
			out, code := runEzgit(t, repo, tc.input, "rebase", "main")
			ezgitCheck(t, out, code, 0, "Quit. Your branch was not changed.")
			ezgitCheckAbsent(t, out, "Rebased 'feature'")
			if after := e2eGit(repo, "rev-parse", "HEAD"); after != before {
				t.Errorf("HEAD moved from %s to %s, but the branch should be unchanged", before, after)
			}
		})
	}
}

func TestE2ERebaseNothingToRebase(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		onto     string
		wantCode int
		want     string
	}{
		{"already contains it", "main", 0, "Nothing to do: 'feature' already contains every commit on 'main'."},
		{"onto itself", "feature", 1, "Error: 'feature' is the branch you're on, so there is nothing to rebase onto. Choose another branch. Aborting."},
		{"unknown branch", "nope", 1, "Error: could not find a branch called 'nope'. Check the name (ezgit switch lists your branches). Aborting."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eFeatureRepo(t, false)
			repo.Git("switch", "-q", "feature")
			before := e2eGit(repo, "rev-parse", "HEAD")
			out, code := runEzgit(t, repo, "", "rebase", tc.onto)
			ezgitCheck(t, out, code, tc.wantCode, tc.want)
			ezgitCheckAbsent(t, out, "Input 'y' for yes or 'n' for no")
			if after := e2eGit(repo, "rev-parse", "HEAD"); after != before {
				t.Errorf("HEAD moved from %s to %s, but the branch should be unchanged", before, after)
			}
		})
	}
}

// TestE2ERebaseRefused checks that a rebase isn't started from a detached HEAD, or while a merge
// is part-way through.
func TestE2ERebaseRefused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup func(t *testing.T) *gittest.Repo
		wants []string
	}{
		{
			name: "detached HEAD",
			setup: func(t *testing.T) *gittest.Repo {
				repo := e2eFeatureRepo(t, true)
				repo.Git("switch", "-q", "--detach", "feature")
				return repo
			},
			wants: []string{"Error: you are not on a branch (detached HEAD). Switch to the branch you want to rebase (ezgit switch), then try again."},
		},
		{
			name:  "during a merge",
			setup: func(t *testing.T) *gittest.Repo { return e2eConflictRepo(t, "merge", "main") },
			wants: []string{"Error: a merge is in progress. Finish or cancel it before starting a rebase.", "ezgit merge --continue", "ezgit merge --abort"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := tc.setup(t)
			before := e2eGit(repo, "rev-parse", "HEAD")
			out, code := runEzgit(t, repo, "", "rebase", "main")
			ezgitCheck(t, out, code, 1, tc.wants...)
			if after := e2eGit(repo, "rev-parse", "HEAD"); after != before {
				t.Errorf("HEAD moved from %s to %s, but nothing should have changed", before, after)
			}
		})
	}
}

// TestE2ERebaseWithUncommittedChanges checks that uncommitted changes are put aside for the rebase
// and brought back afterwards.
func TestE2ERebaseWithUncommittedChanges(t *testing.T) {
	t.Parallel()
	repo := e2eFeatureRepo(t, true)
	repo.Git("switch", "-q", "feature")
	repo.WriteFile("a.txt", "changed\n")
	out, code := runEzgit(t, repo, "y\n", "rebase", "main")
	ezgitCheck(t, out, code, 0,
		"Your uncommitted changes in 1 file(s) will be put aside first and brought back afterwards (--autostash).",
		"Rebased 'feature' onto 'main'.",
	)
	if _, ok := repo.TryGit("merge-base", "--is-ancestor", "main", "HEAD"); !ok {
		t.Error("feature isn't built on top of main")
	}
	if got := repo.Git("status", "--porcelain"); got != " M a.txt\n" {
		t.Errorf("git status is %q, want %q", got, " M a.txt\n")
	}
	if got := repo.ReadFile("a.txt"); got != "changed\n" {
		t.Errorf("a.txt holds %q, want the uncommitted %q", got, "changed\n")
	}
	if got := e2eGit(repo, "stash", "list"); got != "" {
		t.Errorf("stash list is %q, want it empty", got)
	}
}

func TestE2ERebaseConflict(t *testing.T) {
	t.Parallel()
	repo := gittest.NewRepo(t)
	repo.ConflictingBranches()
	out, code := runEzgit(t, repo, "y\n", "rebase", "main")
	ezgitCheck(t, out, code, 1,
		"Your 1 commit(s) will be replayed, one by one, on top of 'main'. Each gets a new hash.",
		"The rebase stopped because one of your commits conflicts with the commits it is being replayed onto.",
		"It stopped on commit 1 of 1.",
		" - a.txt",
		"ezgit rebase --continue",
		"ezgit rebase --skip",
		"ezgit rebase --abort",
	)
	if !e2eExists(t, repo, ".git/rebase-merge") {
		t.Error("the rebase should have stopped part-way, but .git/rebase-merge is missing")
	}
}

// TestE2ERebaseSteps carries on, skips or cancels a rebase of other onto main that stopped on a
// conflict in a.txt. Before running ezgit, a.txt is overwritten with content (unless it is ""),
// then staged if stage is set. Once the rebase is over, other's last commit is wantSubject, and
// it is built on top of main when wantOnMain is set.
func TestE2ERebaseSteps(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		content      string
		stage        bool
		step         string
		wantCode     int
		wants        []string
		wantRebasing bool
		wantSubject  string
		wantOnMain   bool
		wantA        string
	}{
		{
			name: "abort", step: "--abort",
			wants:       []string{"Rebase cancelled. Your branch is back to how it was before it started."},
			wantSubject: "theirs", wantA: "theirs\n",
		},
		{
			name: "continue with the conflict unresolved", step: "--continue", wantCode: 1,
			wants:        []string{"Warning: these file(s) have unresolved conflicts:", " - a.txt"},
			wantRebasing: true,
		},
		{
			name: "continue with conflict markers staged", stage: true, step: "--continue", wantCode: 1,
			wants:        []string{"Warning: these staged file(s) still contain conflict markers", "git rebase --continue"},
			wantRebasing: true,
		},
		{
			name: "continue once resolved", content: "resolved\n", stage: true, step: "--continue",
			wants:       []string{"Rebase complete."},
			wantSubject: "theirs", wantOnMain: true, wantA: "resolved\n",
		},
		{
			name: "skip", step: "--skip",
			wants:       []string{"Rebase complete."},
			wantSubject: "ours", wantOnMain: true, wantA: "ours\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eConflictRepo(t, "rebase", "main")
			if tc.content != "" {
				repo.WriteFile("a.txt", tc.content)
			}
			if tc.stage {
				repo.Git("add", "a.txt")
			}
			out, code := runEzgit(t, repo, "", "rebase", tc.step)
			ezgitCheck(t, out, code, tc.wantCode, tc.wants...)
			if got := e2eExists(t, repo, ".git/rebase-merge"); got != tc.wantRebasing {
				t.Fatalf("rebase in progress = %v, want %v", got, tc.wantRebasing)
			}
			if tc.wantRebasing {
				return
			}
			if got := e2eGit(repo, "branch", "--show-current"); got != "other" {
				t.Errorf("the current branch is %q, want other", got)
			}
			if got := e2eGit(repo, "log", "-1", "--format=%s"); got != tc.wantSubject {
				t.Errorf("the last commit is %q, want %q", got, tc.wantSubject)
			}
			if _, onMain := repo.TryGit("merge-base", "--is-ancestor", "main", "HEAD"); onMain != tc.wantOnMain {
				t.Errorf("built on top of main = %v, want %v", onMain, tc.wantOnMain)
			}
			if got := repo.ReadFile("a.txt"); got != tc.wantA {
				t.Errorf("a.txt holds %q, want %q", got, tc.wantA)
			}
		})
	}
}

func TestE2ERebaseNothingInProgress(t *testing.T) {
	t.Parallel()
	tests := []struct {
		step string
		want string
	}{
		{"--continue", "There is no rebase in progress, so there is nothing to continue."},
		{"--skip", "There is no rebase in progress, so there is nothing to skip."},
		{"--abort", "There is no rebase in progress, so there is nothing to abort."},
	}
	for _, tc := range tests {
		t.Run(tc.step, func(t *testing.T) {
			t.Parallel()
			repo := e2eRepo(t)
			out, code := runEzgit(t, repo, "", "rebase", tc.step)
			ezgitCheck(t, out, code, 1, tc.want)
		})
	}
}
