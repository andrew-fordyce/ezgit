package commands

import (
	"ezgit/internal/gittest"
	"testing"
)

// TestE2EPushNewBranchListsCommits checks that pushing a brand-new branch prints the commits that
// will be sent: ezgit used to fetch them with git.RecentCommits and then discard the result
// without ever showing them.
func TestE2EPushNewBranchListsCommits(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	remote := gittest.NewBareRepo(t)
	repo.Git("remote", "add", "origin", remote.Root)

	out, code := runEzgit(t, repo, "y\n", "push", "origin")
	ezgitCheck(t, out, code, 0,
		"Commits that will be pushed (1):", "base",
		"'main' isn't on origin yet.",
		"Pushed 'main' to 'origin/main'.",
	)
}

// TestE2EPushAheadListsCommits checks that pushing commits that are ahead of an existing remote
// branch prints them, for the same reason as above.
func TestE2EPushAheadListsCommits(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	remote := gittest.NewBareRepo(t)
	repo.Git("remote", "add", "origin", remote.Root)
	repo.Git("push", "-q", "-u", "origin", "main")
	repo.WriteFile("b.txt", "more\n")
	repo.CommitAll("more work")

	out, code := runEzgit(t, repo, "y\n", "push", "origin")
	ezgitCheck(t, out, code, 0,
		"Commits that will be pushed (1):", "more work",
		"Pushed 'main' to 'origin/main'.",
	)
}
