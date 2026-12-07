package commands

import (
	"ezgit/internal/gittest"
	"testing"
)

// e2ePullRepo returns a repository tracking origin/main where main has diverged from its upstream:
// one commit ("local work") that origin doesn't have, and origin has one commit ("upstream work")
// that main doesn't have.
func e2ePullRepo(t *testing.T) *gittest.Repo {
	t.Helper()
	repo := e2eRepo(t)
	remote := gittest.NewBareRepo(t)
	repo.Git("remote", "add", "origin", remote.Root)
	repo.Git("push", "-q", "-u", "origin", "main")
	repo.WriteFile("b.txt", "upstream\n")
	repo.CommitAll("upstream work")
	repo.Git("push", "-q")
	repo.Git("reset", "-q", "--hard", "HEAD~1")
	repo.WriteFile("c.txt", "local\n")
	repo.CommitAll("local work")
	return repo
}

func TestE2EPullFastForward(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	remote := gittest.NewBareRepo(t)
	repo.Git("remote", "add", "origin", remote.Root)
	repo.Git("push", "-q", "-u", "origin", "main")
	repo.WriteFile("b.txt", "upstream\n")
	repo.CommitAll("upstream work")
	repo.Git("push", "-q")
	repo.Git("reset", "-q", "--hard", "HEAD~1")

	out, code := runEzgit(t, repo, "y\n", "pull", "--ff-only")
	ezgitCheck(t, out, code, 0,
		"Fast-forward: 'main' has no commits of its own, so it will simply move up to match 'origin/main'.",
		"Merge successful, no conflicts detected.",
	)
	if got := e2eGit(repo, "rev-parse", "HEAD"); got != e2eGit(repo, "rev-parse", "origin/main") {
		t.Errorf("HEAD is %s, want it to match origin/main (%s)", got, e2eGit(repo, "rev-parse", "origin/main"))
	}
	if got := repo.ReadFile("b.txt"); got != "upstream\n" {
		t.Errorf("b.txt holds %q, want %q", got, "upstream\n")
	}
}

func TestE2EPullMergeCommit(t *testing.T) {
	t.Parallel()
	repo := e2ePullRepo(t)
	out, code := runEzgit(t, repo, "y\n", "pull", "--merge")
	ezgitCheck(t, out, code, 0,
		"Merge commit: 'main' has 1 commit(s) of its own and 'origin/main' has 1 new commit(s), so Git will create a merge commit that joins them.",
		"Merge successful, no conflicts detected.",
	)
	if got := e2eParents(repo); got != 2 {
		t.Errorf("HEAD has %d parent(s), want 2 (a merge commit)", got)
	}
	if got := repo.ReadFile("b.txt"); got != "upstream\n" {
		t.Errorf("b.txt holds %q, want %q", got, "upstream\n")
	}
	if got := repo.ReadFile("c.txt"); got != "local\n" {
		t.Errorf("c.txt holds %q, want %q", got, "local\n")
	}
}

// TestE2EPullRebase checks that a rebase that finishes without conflicts is reported as
// successful: ezgit pull previously treated git rebase's own success as a failure (the opposite of
// what RunGit returns), so this used to wrongly print rebase-stopped instructions and exit 1.
func TestE2EPullRebase(t *testing.T) {
	t.Parallel()
	repo := e2ePullRepo(t)
	out, code := runEzgit(t, repo, "y\n", "pull", "--rebase")
	ezgitCheck(t, out, code, 0,
		"Rebase: your 1 commit(s) will be replayed, one by one, on top of 'origin/main'.",
		"Rebased 'main' onto 'origin/main'.",
	)
	ezgitCheckAbsent(t, out, "The rebase stopped part-way", "could not carry out the rebase")
	if got := e2eParents(repo); got != 1 {
		t.Errorf("HEAD has %d parent(s), want 1 (a rebase, not a merge commit)", got)
	}
	if got := e2eGit(repo, "log", "-1", "--format=%s"); got != "local work" {
		t.Errorf("the last commit is %q, want 'local work' replayed on top of origin/main", got)
	}
	if got := e2eGit(repo, "log", "-1", "--format=%s", "HEAD~1"); got != "upstream work" {
		t.Errorf("the commit below HEAD is %q, want 'upstream work'", got)
	}
}

// TestE2EPullDuringAnOperation checks that pull refuses to start while a merge is in progress
// (the guard used to be commented out).
func TestE2EPullDuringAnOperation(t *testing.T) {
	t.Parallel()
	repo := e2eConflictRepo(t, "merge", "main")
	out, code := runEzgit(t, repo, "", "pull")
	ezgitCheck(t, out, code, 1,
		"Error: a merge is in progress. Finish or cancel it before pulling.",
		"ezgit merge --continue",
		"ezgit merge --abort",
	)
	if !e2eExists(t, repo, ".git/MERGE_HEAD") {
		t.Error("the merge should still be in progress, but MERGE_HEAD is missing")
	}
}
