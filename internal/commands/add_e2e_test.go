package commands

import (
	"ezgit/internal/gittest"
	"os"
	"testing"
	"time"
)

// e2eAddRepo returns a repository where a.txt and b.txt are committed and then edited, and c.txt
// is new, so ezgit add lists them as IDs 1 (a.txt), 2 (b.txt) and 3 (c.txt).
func e2eAddRepo(t *testing.T) *gittest.Repo {
	t.Helper()
	repo := e2eRepo(t)
	repo.WriteFile("b.txt", "b\n")
	repo.CommitAll("add b")
	repo.WriteFile("a.txt", "a edited\n")
	repo.WriteFile("b.txt", "b edited\n")
	repo.WriteFile("c.txt", "c\n")
	return repo
}

func TestE2EAddSelection(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		input      string
		wantCode   int
		wantOut    string
		wantStaged string // git diff --cached --name-only afterwards
	}{
		{"IDs", "1 3\n", 0, "Staging complete: all 2 selected file(s) staged successfully.", "a.txt\nc.txt"},
		{"all", "a\n", 0, "Staging complete: all 3 selected file(s) staged successfully.", "a.txt\nb.txt\nc.txt"},
		{"range with an exclusion", "1-3 ^2\n", 0, "Staging complete: all 2 selected file(s) staged successfully.", "a.txt\nc.txt"},
		{"quit", "q\n", 0, "Quit.", ""},
		{"end of input", "", 0, "Quit.", ""},
		{"none", "n\n", 0, "No files selected for staging. Any files already staged will remain staged.", ""},
		{"out of range", "9\n", 1, "Error: ID(s) 9 are out of range (1-3). Aborting.", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eAddRepo(t)
			out, code := runEzgit(t, repo, tc.input, "add")
			ezgitCheck(t, out, code, tc.wantCode, "Unstaged changes ready to stage:", tc.wantOut)
			if got := e2eGit(repo, "diff", "--cached", "--name-only"); got != tc.wantStaged {
				t.Errorf("staged files are %q, want %q", got, tc.wantStaged)
			}
		})
	}
}

// TestE2EAddDefaultIsTheLatestEditedFiles checks that a blank answer stages the files edited in
// the most recent minute: b.txt was edited an hour ago, and a.txt and c.txt two hours ago.
func TestE2EAddDefaultIsTheLatestEditedFiles(t *testing.T) {
	t.Parallel()
	repo := e2eAddRepo(t)
	now := time.Now()
	for name, age := range map[string]time.Duration{"a.txt": 2 * time.Hour, "b.txt": time.Hour, "c.txt": 2 * time.Hour} {
		when := now.Add(-age)
		if err := os.Chtimes(repo.Path(name), when, when); err != nil {
			t.Fatal(err)
		}
	}
	out, code := runEzgit(t, repo, "\n", "add")
	ezgitCheck(t, out, code, 0,
		"[blank] = default: 2, 'a' for all",
		"Staging complete: all 1 selected file(s) staged successfully.")
	if got := e2eGit(repo, "diff", "--cached", "--name-only"); got != "b.txt" {
		t.Errorf("staged files are %q, want %q", got, "b.txt")
	}
}

func TestE2EAddStagesADeletion(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	if err := os.Remove(repo.Path("a.txt")); err != nil {
		t.Fatal(err)
	}
	out, code := runEzgit(t, repo, "1\n", "add")
	ezgitCheck(t, out, code, 0, "Staging complete: all 1 selected file(s) staged successfully.")
	if got := e2eGit(repo, "status", "--porcelain"); got != "D  a.txt" {
		t.Errorf("git status is %q, want the deletion staged (%q)", got, "D  a.txt")
	}
}

func TestE2EAddNothingToStage(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	repo.WriteFile("a.txt", "staged\n")
	repo.Git("add", "a.txt")
	out, code := runEzgit(t, repo, "", "add")
	ezgitCheck(t, out, code, 0, "No unstaged changes found. Any remaining changes are already staged.")
	ezgitCheckAbsent(t, out, "Unstaged changes ready to stage:")
}

// TestE2EAddUnstageSwitch checks that 'u' hands straight over to ezgit unstage for files already
// staged, instead of claiming unstage isn't available.
func TestE2EAddUnstageSwitch(t *testing.T) {
	t.Parallel()
	repo := e2eAddRepo(t)
	repo.Git("add", "a.txt")
	out, code := runEzgit(t, repo, "u\nq\n", "add")
	ezgitCheck(t, out, code, 0,
		"'u' to unstage files instead (hands over to gitunstage)",
		"Handing over to: gitunstage",
		"Staged changes that can be unstaged:",
	)
	ezgitCheckAbsent(t, out, "isn't available yet")
	if got := e2eGit(repo, "diff", "--cached", "--name-only"); got != "a.txt" {
		t.Errorf("staged files are %q, want %q (quitting unstage shouldn't change anything)", got, "a.txt")
	}
}
// staging anything.
func TestE2EAddStashSwitch(t *testing.T) {
	t.Parallel()
	repo := e2eAddRepo(t)
	out, code := runEzgit(t, repo, "s\n", "add")
	ezgitCheck(t, out, code, 0,
		"Stash created successfully.",
		"Local changes stashed, if you want these changes back, run:")
	if got := e2eGit(repo, "stash", "list", "--format=%gs"); got != "On main: gitadd stash" {
		t.Errorf("stash list is %q, want %q", got, "On main: gitadd stash")
	}
	if got := e2eGit(repo, "status", "--porcelain"); got != "" {
		t.Errorf("the working tree isn't clean after stashing:\n%s", got)
	}
}
