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
func gitCode(root string, args ...string) (string, int) {
	if root != "" {
		args = append([]string{"-C", root}, args...)
	}
	out, err := exec.Command("git", args...).Output()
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
func git(root string, args ...string) (string, bool) {
	out, code := gitCode(root, args...)
	return out, code == 0
}

// Output runs git and returns its captured standard output and success state.
func Output(root string, args ...string) (string, bool) {
	return git(root, args...)
}

// ExitCode runs git and returns its captured standard output and exit code.
func ExitCode(root string, args ...string) (string, int) {
	return gitCode(root, args...)
}

// runGit runs a git command inside `root` and lets its output go straight to the terminal (use
// this when the person should see what git says, e.g. for `git add` or `git commit`). Git also
// inherits our keyboard, so anything that needs an editor can open one.
func runGit(root string, args ...string) bool {
	return runGitEnv(root, nil, args...)
}

// Run runs git with its output connected to the terminal.
func Run(root string, args ...string) bool {
	return runGit(root, args...)
}

// runGitQuiet is runGit with git's normal output thrown away (error messages are still shown).
func runGitQuiet(root string, args ...string) bool {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Stdin, cmd.Stderr = os.Stdin, os.Stderr
	return cmd.Run() == nil
}

// RunQuiet runs git while suppressing standard output.
func RunQuiet(root string, args ...string) bool {
	return runGitQuiet(root, args...)
}

// runGitEnv is runGit with extra environment variables (KEY=value) set for that one command.
func runGitEnv(root string, extraEnv []string, args ...string) bool {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...) // for duplicate names, the last one wins
	}
	return cmd.Run() == nil
}

// RunEnv runs git with extra environment variables and terminal I/O.
func RunEnv(root string, extraEnv []string, args ...string) bool {
	return runGitEnv(root, extraEnv, args...)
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
	if out, ok := git("", "rev-parse", "--is-inside-work-tree"); !ok || strings.TrimSpace(out) != "true" {
		return "", ErrNotInWorkTree
	}
	rootOut, ok := git("", "rev-parse", "--show-toplevel")
	root := strings.TrimSpace(rootOut)
	if !ok || root == "" {
		return "", ErrNoRepoRoot
	}
	return root, nil
}

// gitInput runs a git command that reads from standard input, such as `git apply -` ("-" means
// "read the patch from standard input"), and feeds it input. It returns everything git printed
// (normal output and error messages together, so a failure can be explained) and whether it worked.
func gitInput(root, input string, args ...string) (string, bool) {
	cmd := gitCommand(root, args...)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

// Input runs git with input supplied on standard input.
func Input(root, input string, args ...string) (string, bool) {
	return gitInput(root, input, args...)
}

// Combined runs git and returns standard output and standard error together.
func Combined(root string, args ...string) (string, int) {
	cmd := gitCommand(root, args...)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return string(out), exitErr.ExitCode()
	}
	return string(out), -1
}

// nonEmptyLines splits git output into lines and drops any blank lines
func nonEmptyLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimRight(l, "\r"); strings.TrimSpace(l) != "" {
			out = append(out, l)
		}

		// NonEmptyLines splits git output into non-blank lines.
		func NonEmptyLines(s string) []string {
			return nonEmptyLines(s)
		}
	}
	return out
}
