package commands

import (
	"ezgit/internal/gittest"
	"os"
	"testing"
)

// e2eCleanRepo returns an e2eRepo that ignores *.log, with three paths git doesn't track:
// new.txt, dir/inner.txt and the ignored debug.log.
func e2eCleanRepo(t *testing.T) *gittest.Repo {
	t.Helper()
	repo := e2eRepo(t)
	repo.WriteFile(".gitignore", "*.log\n")
	repo.CommitAll("ignore logs")
	repo.WriteFile("new.txt", "new\n")
	repo.WriteFile("dir/inner.txt", "inner\n")
	repo.WriteFile("debug.log", "log\n")
	return repo
}

// e2eExists reports whether name (written with forward slashes) is in the repository's working
// tree.
func e2eExists(t *testing.T, repo *gittest.Repo, name string) bool {
	t.Helper()
	_, err := os.Stat(repo.Path(name))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return err == nil
}

func TestE2EClean(t *testing.T) {
	t.Parallel()
	all := []string{"new.txt", "dir/inner.txt", "debug.log"}
	tests := []struct {
		name        string
		args        []string
		input       string
		wants       []string
		unwanted    []string
		wantRemoved []string
		wantKept    []string
	}{
		{
			name: "yes", input: "y\n",
			wants:       []string{"Git proposes to permanently remove:", "new.txt", "dir/", "Untracked paths cleaned successfully."},
			unwanted:    []string{"debug.log"},
			wantRemoved: []string{"new.txt", "dir"},
			wantKept:    []string{"a.txt", ".gitignore", "debug.log"},
		},
		{name: "no", input: "n\n", wants: []string{"Git proposes to permanently remove:", "Quit."}, wantKept: all},
		{name: "blank", input: "\n", wants: []string{"Git proposes to permanently remove:", "Quit."}, wantKept: all},
		{name: "end of input", input: "", wants: []string{"Git proposes to permanently remove:", "Quit."}, wantKept: all},
		{
			name: "ignored files too", args: []string{"--include-ignored"}, input: "clean ignored\n",
			wants: []string{
				"Warning: ignored files are included.",
				"Git proposes to permanently remove:", "new.txt", "dir/", "debug.log",
				"Untracked paths cleaned successfully.",
			},
			wantRemoved: all,
			wantKept:    []string{"a.txt", ".gitignore"},
		},
		{
			name: "ignored files need the exact words", args: []string{"--include-ignored"}, input: "y\n",
			wants:    []string{"Warning: ignored files are included.", "Confirmation failed. Aborting."},
			wantKept: all,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := e2eCleanRepo(t)
			out, code := runEzgit(t, repo, tc.input, append([]string{"clean"}, tc.args...)...)
			ezgitCheck(t, out, code, 0, tc.wants...)
			ezgitCheckAbsent(t, out, tc.unwanted...)
			for _, name := range tc.wantRemoved {
				if e2eExists(t, repo, name) {
					t.Errorf("%s should have been removed, but is still there", name)
				}
			}
			for _, name := range tc.wantKept {
				if !e2eExists(t, repo, name) {
					t.Errorf("%s should have been kept, but was removed", name)
				}
			}
		})
	}
}

// TestE2ECleanNothingToClean checks that ignored files alone don't count as something to clean,
// unless --include-ignored is given.
func TestE2ECleanNothingToClean(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	repo.WriteFile(".gitignore", "*.log\n")
	repo.CommitAll("ignore logs")
	repo.WriteFile("debug.log", "log\n")
	out, code := runEzgit(t, repo, "", "clean")
	ezgitCheck(t, out, code, 0, "No untracked paths are available to clean.")
	ezgitCheckAbsent(t, out, "Git proposes to permanently remove:")
	if !e2eExists(t, repo, "debug.log") {
		t.Error("debug.log should have been kept, but was removed")
	}
}
