package git

import (
	"errors"
	"os"
	"os/exec"
	"strings"
)

// ---------- running git ----------

// gitCommand creates an exec.Cmd for Git, optionally rooted at a repository.
// Keeping this setup in one place prevents captured and interactive commands
// from gradually handling the -C argument differently.
func gitCommand(root string, args ...string) *exec.Cmd {
	if root != "" {
		args = append([]string{"-C", root}, args...)
	}
	return exec.Command("git", args...)
}

// gitCode runs a git command, inside repo `root` when given, and returns its captured output and
// its exit code (-1 if git could not be run at all). Some git commands use the exit code to say
// something meaningful (for example merge-base --is-ancestor: 0 = yes, 1 = no, other = error).
func GitCode(root string, args ...string) (string, int) {
	return GitCodeEnv(root, nil, args...)
}

// GitCodeEnv is GitCode with extra environment variables (KEY=value) set for that one command;
// use it when the command's output is parsed and must not be affected by the user's locale
// (e.g. forcing "LANGUAGE=en_US.UTF-8" so Git's translated messages don't break parsing).
func GitCodeEnv(root string, extraEnv []string, args ...string) (string, int) {
	if root != "" {
		args = append([]string{"-C", root}, args...)
	}
	cmd := exec.Command("git", args...)
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...) // for duplicate names, the last one wins
	}
	out, err := cmd.Output()
	if err == nil {
		return string(out), 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return string(out), exitErr.ExitCode()
	}
	return string(out), -1
}

// git runs a git command, inside repo `root` when given, and returns its captured output and
// whether it exited successfully. Errors are values in Go: we check the second result instead of
// $LASTEXITCODE. Note the output is returned even when git exits non-zero.
func Git(root string, args ...string) (string, bool) {
	out, code := GitCode(root, args...)
	return out, code == 0
}

// GitEnv is Git with extra environment variables (KEY=value) set for that one command.
func GitEnv(root string, extraEnv []string, args ...string) (string, bool) {
	out, code := GitCodeEnv(root, extraEnv, args...)
	return out, code == 0
}

// runGit runs a git command inside `root` and lets its output go straight to the terminal (use
// this when the person should see what git says, e.g. for `git add` or `git commit`). Git also
// inherits our keyboard, so anything that needs an editor can open one.
func RunGit(root string, args ...string) bool {
	return RunGitEnv(root, nil, args...)
}

// runGitQuiet is runGit with git's normal output thrown away (error messages are still shown).
func RunGitQuiet(root string, args ...string) bool {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Stdin, cmd.Stderr = os.Stdin, os.Stderr
	return cmd.Run() == nil
}

// runGitEnv is runGit with extra environment variables (KEY=value) set for that one command.
func RunGitEnv(root string, extraEnv []string, args ...string) bool {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...) // for duplicate names, the last one wins
	}
	return cmd.Run() == nil
}

// errors returned by RepoRoot so the caller can explain the actual error
var (
	ErrGitNotFound   = errors.New("git not found on PATH")
	ErrNotInWorkTree = errors.New("not inside a Git working tree")
	ErrNoRepoRoot    = errors.New("could not resolve the repository root")
)

// RepoRoot checks git is installed and we're inside a working tree, and returns the repo root.
func RepoRoot() (string, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return "", ErrGitNotFound
	}
	if out, ok := Git("", "rev-parse", "--is-inside-work-tree"); !ok || strings.TrimSpace(out) != "true" {
		return "", ErrNotInWorkTree
	}
	rootOut, ok := Git("", "rev-parse", "--show-toplevel")
	root := strings.TrimSpace(rootOut)
	if !ok || root == "" {
		return "", ErrNoRepoRoot
	}
	return root, nil
}

// gitInput runs a git command that reads from standard input, such as `git apply -` ("-" means
// "read the patch from standard input"), and feeds it input. It returns everything git printed
// (normal output and error messages together, so a failure can be explained) and whether it worked.
func GitInput(root, input string, args ...string) (string, bool) {
	cmd := gitCommand(root, args...)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

// nonEmptyLines splits git output into lines and drops any blank lines
func NonEmptyLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimRight(l, "\r"); strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}
