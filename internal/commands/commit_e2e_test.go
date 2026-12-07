package commands

import (
	"ezgit/internal/gittest"
	"testing"
)

// e2eStagedRepo returns an e2eRepo with an edit to a.txt staged, ready to commit.
func e2eStagedRepo(t *testing.T) *gittest.Repo {
	t.Helper()
	repo := e2eRepo(t)
	repo.WriteFile("a.txt", "changed\n")
	repo.Git("add", "a.txt")
	return repo
}

// e2eCommitCheck fails the test unless HEAD's message is subject and the branch has count
// commits.
func e2eCommitCheck(t *testing.T, repo *gittest.Repo, subject, count string) {
	t.Helper()
	if got := e2eGit(repo, "log", "-1", "--format=%s"); got != subject {
		t.Errorf("the last commit's message is %q, want %q", got, subject)
	}
	if got := e2eGit(repo, "rev-list", "--count", "HEAD"); got != count {
		t.Errorf("the branch has %s commit(s), want %s", got, count)
	}
}

func TestE2ECommit(t *testing.T) {
	t.Parallel()
	repo := e2eStagedRepo(t)
	out, code := runEzgit(t, repo, "my change\n", "commit")
	ezgitCheck(t, out, code, 0,
		"Checking for drift: ezgit merge",
		"Drift check and merge resolution complete, no blocking issues detected.",
		"Staged changes ready to commit:",
		"Commit made locally. Warning: This repository does not have a remote yet.")
	e2eCommitCheck(t, repo, "my change", "2")
	if got := e2eGit(repo, "status", "--porcelain"); got != "" {
		t.Errorf("the working tree isn't clean after committing:\n%s", got)
	}
}

// TestE2ECommitWithoutAMessage checks that each way of leaving at the message prompt makes no
// commit and leaves a.txt staged.
func TestE2ECommitWithoutAMessage(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"blank", "\n", "Commit message blank, staged files will remain staged; no commit has been made. Exiting."},
		{"quit", "q\n", "Quit."},
		{"end of input", "", "Quit."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eStagedRepo(t)
			out, code := runEzgit(t, repo, tc.input, "commit")
			ezgitCheck(t, out, code, 0, tc.want)
			ezgitCheckAbsent(t, out, "Commit made locally")
			e2eCommitCheck(t, repo, "base", "1")
			if got := e2eGit(repo, "diff", "--cached", "--name-only"); got != "a.txt" {
				t.Errorf("staged files are %q, want a.txt still staged", got)
			}
		})
	}
}

// TestE2ECommitNothingStaged checks that unstaged changes, untracked files included, are counted
// and pointed at instead of committing.
func TestE2ECommitNothingStaged(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	repo.WriteFile("a.txt", "changed\n")
	repo.WriteFile("new.txt", "new\n")
	out, code := runEzgit(t, repo, "", "commit")
	ezgitCheck(t, out, code, 0, "Nothing is staged for commit, but you have 2 unstaged file(s). To stage changes, run:")
	e2eCommitCheck(t, repo, "base", "1")
}

func TestE2ECommitFirstCommit(t *testing.T) {
	t.Parallel()
	repo := gittest.NewRepo(t)
	repo.WriteFile("a.txt", "first\n")
	repo.Git("add", "a.txt")
	out, code := runEzgit(t, repo, "first commit\n", "commit")
	ezgitCheck(t, out, code, 0,
		"This repository has no commits yet, so there is no branch history to check for drift.",
		"Commit made locally. Warning: This repository does not have a remote yet.")
	e2eCommitCheck(t, repo, "first commit", "1")
}

func TestE2ECommitAmendRewordsTheLastCommit(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	out, code := runEzgit(t, repo, "reworded\n", "commit", "--amend")
	ezgitCheck(t, out, code, 0,
		"You are about to amend your most recent commit:",
		"Nothing is staged, so only the commit message of your last commit can change.",
		"Commit amended. Warning: This repository does not have a remote yet.")
	ezgitCheckAbsent(t, out, "Checking for drift")
	e2eCommitCheck(t, repo, "reworded", "1")
}

func TestE2ECommitAmendWithNothingToChange(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	head := e2eGit(repo, "rev-parse", "HEAD")
	out, code := runEzgit(t, repo, "\n", "commit", "--amend")
	ezgitCheck(t, out, code, 0, "Nothing staged and message unchanged, so there is nothing to amend. Exiting.")
	if got := e2eGit(repo, "rev-parse", "HEAD"); got != head {
		t.Errorf("HEAD moved from %s to %s", head, got)
	}
}

// TestE2ECommitAmendAddsStagedChanges checks that a blank message keeps the last commit's
// message while adding the staged b.txt to it.
func TestE2ECommitAmendAddsStagedChanges(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	repo.WriteFile("b.txt", "b\n")
	repo.Git("add", "b.txt")
	out, code := runEzgit(t, repo, "\n", "commit", "--amend")
	ezgitCheck(t, out, code, 0,
		"Staged changes to add to your last commit:",
		"Commit amended. Warning: This repository does not have a remote yet.")
	e2eCommitCheck(t, repo, "base", "1")
	if got := e2eGit(repo, "ls-tree", "-r", "--name-only", "HEAD"); got != "a.txt\nb.txt" {
		t.Errorf("the amended commit has files %q, want %q", got, "a.txt\nb.txt")
	}
}

func TestE2ECommitAmendWithoutACommit(t *testing.T) {
	t.Parallel()
	repo := gittest.NewRepo(t)
	out, code := runEzgit(t, repo, "", "commit", "--amend")
	ezgitCheck(t, out, code, 1, "Error: there is no commit to amend yet. Aborting.")
}

// TestE2ECommitOfferToAmend checks that with nothing to commit, 'a' goes on to amend the last
// commit, without saying again which commit that is.
func TestE2ECommitOfferToAmend(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	out, code := runEzgit(t, repo, "a\nreworded\n", "commit")
	ezgitCheck(t, out, code, 0,
		"Nothing is staged for commit, and no unstaged changes were found.",
		"Commit amended. Warning: This repository does not have a remote yet.")
	ezgitCheckAbsent(t, out, "You are about to amend your most recent commit:")
	e2eCommitCheck(t, repo, "reworded", "1")
}

func TestE2ECommitOfferAnswers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		input    string
		wantCode int
		want     string
	}{
		{"invalid", "x\n", 1, "Error: Invalid input 'x'. Aborting."},
		{"quit", "q\n", 0, "Quit."},
		{"end of input", "", 0, "Quit."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eRepo(t)
			head := e2eGit(repo, "rev-parse", "HEAD")
			out, code := runEzgit(t, repo, tc.input, "commit")
			ezgitCheck(t, out, code, tc.wantCode, "Nothing is staged for commit, and no unstaged changes were found.", tc.want)
			if got := e2eGit(repo, "rev-parse", "HEAD"); got != head {
				t.Errorf("HEAD moved from %s to %s", head, got)
			}
		})
	}
}
