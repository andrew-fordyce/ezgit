// Package gittest makes throwaway Git repositories for tests. Git runs with the machine's and the
// person's own settings (autocrlf, hooks, commit signing, the default branch name, ...) kept out
// and a fixed author, so tests behave the same on every computer.
package gittest

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Repo is a throwaway repository in a temporary folder.
type Repo struct {
	t    testing.TB
	vars []string // the KEY=value settings that keep Git isolated

	Root string   // the working tree (or, for a bare repository, the repository itself)
	Env  []string // the environment Git runs with; pass it to any program the test starts
}

// Env returns the environment Git should run with in a test that doesn't need a repository: this
// process's own, plus settings that keep the machine's and the person's Git configuration out and
// fix the author. Like NewRepo, it skips the test under `go test -short` or without git.
func Env(t testing.TB) []string {
	t.Helper()
	return environ(isolatedVars(t))
}

func isolatedVars(t testing.TB) []string {
	t.Helper()
	if testing.Short() {
		t.Skip("runs git; skipped with -short")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	return []string{
		"GIT_CONFIG_NOSYSTEM=1",
		// a file that doesn't exist, so there are no global settings at all
		"GIT_CONFIG_GLOBAL=" + filepath.Join(t.TempDir(), "no-gitconfig"),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_TERMINAL_PROMPT=0",
		// git's messages in English, whatever language the machine uses
		"LC_ALL=C",
	}
}

// environ is this process's environment plus vars. It is clipped, so appending to it always makes
// a copy rather than two callers sharing (and overwriting) one array.
func environ(vars []string) []string {
	return slices.Clip(slices.Concat(os.Environ(), vars))
}

// NewRepo creates an empty repository on branch main. The test is skipped when run with
// `go test -short` or when git isn't installed.
func NewRepo(t testing.TB) *Repo {
	t.Helper()
	return initRepo(t)
}

// NewBareRepo creates an empty bare repository on branch main, to use as a remote.
func NewBareRepo(t testing.TB) *Repo {
	t.Helper()
	return initRepo(t, "--bare")
}

func initRepo(t testing.TB, flags ...string) *Repo {
	t.Helper()
	vars := isolatedVars(t)
	r := &Repo{t: t, vars: vars, Root: t.TempDir(), Env: environ(vars)}
	r.Git(slices.Concat([]string{"init", "-q", "-b", "main"}, flags)...)
	return r
}

// Setenv gives the test's own process the same isolated settings, for tests whose code under test
// runs git itself. Like t.Setenv, it can't be used in parallel tests.
func (r *Repo) Setenv() {
	r.t.Helper()
	for _, v := range r.vars {
		name, value, _ := strings.Cut(v, "=")
		r.t.Setenv(name, value)
	}
}

// TryGit runs git in the repository and returns everything it printed and whether it succeeded,
// for commands that may fail (such as a merge that stops on a conflict).
func (r *Repo) TryGit(args ...string) (string, bool) {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.Root}, args...)...)
	cmd.Env = r.Env
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

// Git runs git in the repository and returns everything it printed. The test fails, showing git's
// messages, if it doesn't succeed.
func (r *Repo) Git(args ...string) string {
	r.t.Helper()
	out, ok := r.TryGit(args...)
	if !ok {
		r.t.Fatalf("git %s failed:\n%s", strings.Join(args, " "), out)
	}
	return out
}

// Path is the full path of name (written with forward slashes) inside the working tree.
func (r *Repo) Path(name string) string {
	return filepath.Join(r.Root, filepath.FromSlash(name))
}

// WriteFile writes content to name inside the working tree, creating any folders it needs.
func (r *Repo) WriteFile(name, content string) {
	r.t.Helper()
	path := r.Path(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// ReadFile returns the contents of name inside the working tree.
func (r *Repo) ReadFile(name string) string {
	r.t.Helper()
	data, err := os.ReadFile(r.Path(name))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(data)
}

// CommitAll stages everything and commits it with message.
func (r *Repo) CommitAll(message string) {
	r.t.Helper()
	r.Git("add", "-A")
	r.Git("commit", "-q", "-m", message)
}

// ConflictingBranches makes branches main and other change the one line of a.txt ("base")
// differently: "ours" on main and "theirs" on other. It leaves other checked out, so merging main
// into it, rebasing it onto main, or cherry-picking from main stops on a conflict in a.txt.
func (r *Repo) ConflictingBranches() {
	r.t.Helper()
	r.WriteFile("a.txt", "base\n")
	r.CommitAll("base")
	r.Git("switch", "-q", "-c", "other")
	r.WriteFile("a.txt", "theirs\n")
	r.CommitAll("theirs")
	r.Git("switch", "-q", "main")
	r.WriteFile("a.txt", "ours\n")
	r.CommitAll("ours")
	r.Git("switch", "-q", "other")
}
