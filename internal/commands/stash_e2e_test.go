package commands

import (
	"ezgit/internal/gittest"
	"strings"
	"testing"
)

// e2eStashRepo returns an e2eRepo with one stash, "saved work", which changes a.txt to "stashed".
// The working tree is clean.
func e2eStashRepo(t *testing.T) *gittest.Repo {
	t.Helper()
	repo := e2eRepo(t)
	repo.WriteFile("a.txt", "stashed\n")
	repo.Git("stash", "push", "-q", "-m", "saved work")
	return repo
}

// e2eStashes returns the messages of the repository's stashes, newest first, one per line.
func e2eStashes(repo *gittest.Repo) string {
	return e2eGit(repo, "stash", "list", "--format=%gs")
}

func TestE2EStashPush(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	repo.WriteFile("a.txt", "changed\n")
	out, code := runEzgit(t, repo, "", "stash", "--push", "--message", "wip")
	ezgitCheck(t, out, code, 0, "Stash created successfully")
	if got := e2eStashes(repo); got != "On main: wip" {
		t.Errorf("stash list is %q, want %q", got, "On main: wip")
	}
	if got := e2eGit(repo, "status", "--porcelain"); got != "" {
		t.Errorf("the working tree isn't clean after stashing:\n%s", got)
	}
}

func TestE2EStashPushIncludeUntracked(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	repo.WriteFile("new.txt", "new\n")
	out, code := runEzgit(t, repo, "", "stash", "--push", "--include-untracked")
	ezgitCheck(t, out, code, 0, "Stash created successfully")
	if got := e2eStashes(repo); !strings.HasPrefix(got, "WIP on main:") || strings.Contains(got, "\n") {
		t.Errorf("stash list is %q, want one stash with git's own message", got)
	}
	if got := e2eGit(repo, "status", "--porcelain"); got != "" {
		t.Errorf("the untracked file wasn't stashed:\n%s", got)
	}
}

// TestE2EStashPushCleanTree checks that `ezgit stash --push` on a clean tree doesn't falsely claim
// a stash was created: Git itself says nothing was stashed, and prints only that.
func TestE2EStashPushCleanTree(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	out, code := runEzgit(t, repo, "", "stash", "--push")
	ezgitCheck(t, out, code, 0, "No local changes to save")
	ezgitCheckAbsent(t, out, "Stash created successfully")
	if got := e2eStashes(repo); got != "" {
		t.Errorf("stash list is %q, want no stashes", got)
	}
}

func TestE2EStashNothingToDo(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	out, code := runEzgit(t, repo, "", "stash")
	ezgitCheck(t, out, code, 0, "Working tree is clean and there are no stashes, ezgit stash has nothing to do. Exiting.")
}

// TestE2EStashCreateInteractively creates the first stash from the menu, with each way of
// choosing what goes into it. a.txt and b.txt are tracked and edited (IDs 1 and 2) and new.txt is
// untracked (ID 3).
func TestE2EStashCreateInteractively(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		input      string
		wantStatus string // git status --porcelain afterwards: what was left out of the stash
		wantStash  string // the start of the stash's message
	}{
		{"tracked changes", "c\na\n\n", "?? new.txt\n", "On main: wip: "},
		{"tracked and untracked changes", "c\nu\n\n", "", "On main: wip: "},
		{"selected files", "c\ns\n1\n\n", " M b.txt\n?? new.txt\n", "On main: wip: "},
		{"with a message", "c\na\nmy stash\n", "?? new.txt\n", "On main: my stash"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eRepo(t)
			repo.WriteFile("b.txt", "b\n")
			repo.CommitAll("add b")
			repo.WriteFile("a.txt", "a edited\n")
			repo.WriteFile("b.txt", "b edited\n")
			repo.WriteFile("new.txt", "new\n")
			out, code := runEzgit(t, repo, tc.input, "stash")
			ezgitCheck(t, out, code, 0, "No stashes exist yet.", "Changed files:", "Stash created successfully.")
			if got := repo.Git("status", "--porcelain"); got != tc.wantStatus {
				t.Errorf("git status is %q, want %q", got, tc.wantStatus)
			}
			if got := e2eStashes(repo); !strings.HasPrefix(got, tc.wantStash) || strings.Contains(got, "\n") {
				t.Errorf("stash list is %q, want one stash starting %q", got, tc.wantStash)
			}
		})
	}
}

func TestE2EStashApply(t *testing.T) {
	t.Parallel()
	repo := e2eStashRepo(t)
	out, code := runEzgit(t, repo, "1\na\n", "stash")
	ezgitCheck(t, out, code, 0,
		"Working tree is clean, no changes to stash.",
		"Current stash entries:",
		"Selected stash: stash@{",
		"Stash applied. The stash itself is still saved, your working tree now also includes these changes.")
	if got := repo.ReadFile("a.txt"); got != "stashed\n" {
		t.Errorf("a.txt is %q after applying the stash, want %q", got, "stashed\n")
	}
	if got := e2eStashes(repo); got != "On main: saved work" {
		t.Errorf("stash list is %q, want the stash kept (%q)", got, "On main: saved work")
	}
}

// TestE2EStashBranch checks that 'b' makes a branch from the stash, with spaces in the name typed
// turned into hyphens, and switches to it with the stashed changes.
func TestE2EStashBranch(t *testing.T) {
	t.Parallel()
	repo := e2eStashRepo(t)
	out, code := runEzgit(t, repo, "1\nb\nfrom stash\n", "stash")
	ezgitCheck(t, out, code, 0, "Branch 'from-stash' created from stash and checked out.")
	if got := e2eGit(repo, "branch", "--show-current"); got != "from-stash" {
		t.Errorf("the current branch is %q, want %q", got, "from-stash")
	}
	if got := repo.ReadFile("a.txt"); got != "stashed\n" {
		t.Errorf("a.txt is %q on the new branch, want %q", got, "stashed\n")
	}
}

// TestE2EStashLeftAlone checks the answers that leave the stash and the working tree as they
// were.
func TestE2EStashLeftAlone(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		input    string
		wantCode int
		want     string
	}{
		{"pop cancelled", "1\np\nn\n", 0, "Cancelled."},
		{"drop cancelled", "1\nd\nn\n", 0, "Cancelled."},
		{"invalid ID", "5\n", 1, "Error: Invalid stash ID '5'. Aborting."},
		{"quit at the ID", "q\n", 0, "Quit."},
		{"invalid action", "1\nx\n", 1, "Error: Invalid action 'x'. Aborting."},
		{"end of input at the action", "1\n", 0, "Quit."},
		// a blank ID, or no answer at all, picks stash 1
		{"end of input", "", 0, "Selected stash: stash@{"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eStashRepo(t)
			out, code := runEzgit(t, repo, tc.input, "stash")
			ezgitCheck(t, out, code, tc.wantCode, tc.want)
			if got := e2eStashes(repo); got != "On main: saved work" {
				t.Errorf("stash list is %q, want it unchanged (%q)", got, "On main: saved work")
			}
			if got := repo.ReadFile("a.txt"); got != "base\n" {
				t.Errorf("a.txt is %q, want it unchanged (%q)", got, "base\n")
			}
		})
	}
}

// TestE2EStashPopDropAndBranchRemoveTheStash checks that popping, dropping or branching from a
// stash takes that stash, and only that stash, off the list.
func TestE2EStashPopDropAndBranchRemoveTheStash(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
	}{
		{"pop", "1\np\ny\n"},
		{"drop", "1\nd\ny\n"},
		{"branch", "1\nb\nfrom-stash\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eStashRepo(t)
			out, code := runEzgit(t, repo, tc.input, "stash")
			ezgitCheck(t, out, code, 0)
			if got := e2eStashes(repo); got != "" {
				t.Errorf("stash list is %q, want it empty", got)
			}
		})
	}

	// with two stashes, ID 1 is the newer one
	twoStashes := []struct {
		name  string
		input string
		want  string // the stash left afterwards
	}{
		{"drop the newer of two", "1\nd\ny\n", "On main: older"},
		{"drop the older of two", "2\nd\ny\n", "On main: newer"},
	}
	for _, tc := range twoStashes {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eRepo(t)
			repo.WriteFile("a.txt", "older\n")
			repo.Git("stash", "push", "-q", "-m", "older")
			// made in the same second, so only their positions tell them apart
			repo.WriteFile("a.txt", "newer\n")
			repo.Git("stash", "push", "-q", "-m", "newer")
			out, code := runEzgit(t, repo, tc.input, "stash")
			ezgitCheck(t, out, code, 0, "Stash dropped.")
			if got := e2eStashes(repo); got != tc.want {
				t.Errorf("stash list is %q, want %q", got, tc.want)
			}
		})
	}
}
