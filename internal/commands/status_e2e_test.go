package commands

import (
	"ezgit/internal/gittest"
	"testing"
)

func TestE2EStatusCleanRepository(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	out, code := runEzgit(t, repo, "", "status")
	ezgitCheck(t, out, code, 0,
		"On branch main last fetched: never",
		"No upstream - this branch hasn't been pushed to origin yet.",
		"Nothing to commit, working tree clean.")
	ezgitCheckAbsent(t, out, "stash(es) saved", "A merge is in progress", "Staged changes")
}

// TestE2EStatusTables checks that each change lands in the right table: a.txt is staged and then
// edited again (MM), b.txt is edited (" M"), c.txt is deleted with git rm ("D ") and new.txt is
// untracked.
func TestE2EStatusTables(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	repo.WriteFile("b.txt", "b\n")
	repo.WriteFile("c.txt", "c\n")
	repo.CommitAll("more files")
	repo.WriteFile("a.txt", "staged\n")
	repo.Git("add", "a.txt")
	repo.WriteFile("a.txt", "staged, then edited again\n")
	repo.WriteFile("b.txt", "edited\n")
	repo.Git("rm", "-q", "c.txt")
	repo.WriteFile("new.txt", "new\n")
	before := repo.Git("status", "--porcelain")

	out, code := runEzgit(t, repo, "", "status")
	ezgitCheck(t, out, code, 0,
		"Staged changes - in the index, will go into your next commit (2):",
		"Unstaged changes - changed on disk, but not yet added to the index (2):",
		"Untracked changes - new files git isn't tracking yet (1):",
		"Note: a file with both Staged changes and Unstaged changes has more edits since you staged it; only the staged version will be committed.",
		"new.txt")
	ezgitCheckAbsent(t, out, "Conflicts - both sides changed these", "Nothing to commit")
	if after := repo.Git("status", "--porcelain"); after != before {
		t.Errorf("ezgit status changed the repository; git status went from\n%s\nto\n%s", before, after)
	}
}

func TestE2EStatusMergeConflict(t *testing.T) {
	t.Parallel()
	repo := gittest.NewRepo(t)
	repo.ConflictingBranches()
	if out, ok := repo.TryGit("merge", "main"); ok {
		t.Fatalf("merging main into other should stop on a conflict, but it succeeded:\n%s", out)
	}
	out, code := runEzgit(t, repo, "", "status")
	ezgitCheck(t, out, code, 0,
		"On branch other last fetched: never",
		"A merge is in progress - resolve any conflicts, then commit to finish it.",
		"Conflicts - both sides changed these, fix them before committing (1):",
		"a.txt")
}

func TestE2EStatusDetachedHead(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	repo.Git("switch", "-q", "--detach", "HEAD")
	short := e2eGit(repo, "rev-parse", "--short", "HEAD")
	out, code := runEzgit(t, repo, "", "status")
	ezgitCheck(t, out, code, 0, "HEAD detached at "+short+" (you're not on any branch).")
	ezgitCheckAbsent(t, out, "On branch")
}

func TestE2EStatusStashCount(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	repo.WriteFile("a.txt", "changed\n")
	repo.Git("stash", "push", "-q")
	out, code := runEzgit(t, repo, "", "status")
	ezgitCheck(t, out, code, 0, "  1 stash(es) saved.", "Nothing to commit, working tree clean.")
}

// TestE2EStatusUpstream compares main with origin/main when they match, when main is a commit
// ahead, and when it is a commit behind.
func TestE2EStatusUpstream(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	remote := gittest.NewBareRepo(t)
	repo.Git("remote", "add", "origin", remote.Root)
	repo.Git("push", "-q", "-u", "origin", "main")

	out, code := runEzgit(t, repo, "", "status")
	ezgitCheck(t, out, code, 0, "On branch main last fetched: never", "Up to date with 'origin/main'.")
	ezgitCheckAbsent(t, out, "No upstream")

	repo.WriteFile("a.txt", "ahead\n")
	repo.CommitAll("ahead")
	out, code = runEzgit(t, repo, "", "status")
	ezgitCheck(t, out, code, 0, "Compared with 'origin/main': 1 commit(s) ahead (yours, not pushed).")

	repo.Git("push", "-q")
	repo.Git("reset", "-q", "--hard", "HEAD~1")
	out, code = runEzgit(t, repo, "", "status")
	ezgitCheck(t, out, code, 0, "Compared with 'origin/main': 1 commit(s) behind (theirs, not pulled).")
}
