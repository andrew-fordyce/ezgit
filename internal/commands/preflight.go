package commands

import (
	"errors"
	"ezgit/internal/git"
	"ezgit/internal/ui"
)

// preflight checks git is installed and that you're in a git working tree, and returns the repo
// root, when a check fails it explains why and stops with exit code 1
func preflight() string {
	root, err := git.RepoRoot()
	switch {
	case errors.Is(err, git.ErrGitNotFound):
		ui.Fail("Error: git not found in PATH. Aborting")
	case errors.Is(err, git.ErrNotInWorkTree):
		ui.Fail("Error: not inside a Git working tree. Aborting")
	case err != nil:
		ui.Fail("Error: could not resolve the repository root. Aborting")
	}
	return root
}
