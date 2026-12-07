package commands

import "testing"

// TestE2ESwitchTrimsCliFilter checks that a filter given on the command line is trimmed before
// use, the same as one typed interactively: leading/trailing spaces shouldn't stop it matching.
func TestE2ESwitchTrimsCliFilter(t *testing.T) {
	t.Parallel()
	repo := e2eFeatureRepo(t, true)
	out, code := runEzgit(t, repo, "\n", "switch", "  feature  ")
	ezgitCheck(t, out, code, 0,
		"matching text filter: 'feature':",
		"feature",
	)
	ezgitCheckAbsent(t, out, "'  feature  '")
	if got := e2eGit(repo, "branch", "--show-current"); got != "feature" {
		t.Errorf("current branch = %q, want feature", got)
	}
}
