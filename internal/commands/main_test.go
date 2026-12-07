package commands

import (
	"context"
	"errors"
	"ezgit/internal/gittest"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The end-to-end tests (the *_e2e_test.go files) run ezgit the way a person does: as its own
// program, inside a real repository, typing answers into its prompts. The test binary stands in
// for ezgit: it starts itself again with EZGIT_TEST_COMMAND naming a command, and TestMain runs
// that command instead of the tests. Every run gets its own folder, environment and input, and a
// command that stops with os.Exit (as ui.Fail does) only ends its own run. Like the git package's
// integration tests, they need git and are skipped with `go test -short`.

// ezgitTestCommand names the environment variable that makes the test binary act as ezgit.
const ezgitTestCommand = "EZGIT_TEST_COMMAND"

// ezgitTestCommands mirrors the command list in main.go.
var ezgitTestCommands = map[string]func([]string) int{
	"status":      RunStatus,
	"switch":      RunSwitch,
	"add":         RunAdd,
	"commit":      RunCommit,
	"merge":       RunMerge,
	"fetch":       RunFetchCommand,
	"pull":        RunPullCommand,
	"push":        RunPushCommand,
	"branch":      RunBranch,
	"rename":      RunRename,
	"prune":       RunPrune,
	"diff":        RunDiff,
	"log":         RunLog,
	"unstage":     RunUnstage,
	"show":        RunShow,
	"stash":       RunStash,
	"blame":       RunBlame,
	"clean":       RunClean,
	"mv":          RunMv,
	"rm":          RunRm,
	"undo":        RunUndo,
	"init":        RunInit,
	"clone":       RunClone,
	"remote":      RunRemote,
	"tag":         RunTag,
	"rebase":      RunRebase,
	"cherry-pick": RunCherryPick,
	"reflog":      RunReflog,
}

// TestMain runs the tests, unless EZGIT_TEST_COMMAND is set: then the test binary is standing in
// for ezgit, so it runs that command with its arguments and exits with the command's exit code.
func TestMain(m *testing.M) {
	if name := os.Getenv(ezgitTestCommand); name != "" {
		run, ok := ezgitTestCommands[name]
		if !ok {
			fmt.Fprintf(os.Stderr, "ezgit: unknown command %q\n", name)
			os.Exit(2)
		}
		os.Exit(run(os.Args[1:]))
	}
	os.Exit(m.Run())
}

// runEzgitIn runs `ezgit args...` in dir with the environment env, and returns everything it
// printed (output and errors together) and its exit code. input is what the person types: each
// line answers one prompt, and once it runs out a prompt reads the end of the input, as if the
// person pressed Ctrl+D.
func runEzgitIn(t *testing.T, dir string, env []string, input string, args ...string) (string, int) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("finding the test binary: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args[1:]...)
	cmd.Dir = dir
	// where a name is set twice the later value wins. ":" tells git not to open an editor at all.
	cmd.Env = slices.Concat(env, []string{ezgitTestCommand + "=" + args[0], "NONSENSE_NO_TIPS=1", "GIT_EDITOR=:"})
	cmd.Stdin = strings.NewReader(input)
	// stop waiting for output this long after ezgit ends, in case a git it started is still running
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	shown := "ezgit " + strings.Join(args, " ")
	if ctx.Err() != nil {
		t.Fatalf("%s didn't finish within 2 minutes; is it waiting for input? It printed:\n%s", shown, out)
	}
	if err == nil {
		return string(out), 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return string(out), exitErr.ExitCode()
	}
	t.Fatalf("running %s: %v\nIt printed:\n%s", shown, err, out)
	return "", 0
}

// runEzgit runs `ezgit args...` in the repository's working tree, typing input; see runEzgitIn.
func runEzgit(t *testing.T, repo *gittest.Repo, input string, args ...string) (string, int) {
	t.Helper()
	return runEzgitIn(t, repo.Root, repo.Env, input, args...)
}

// e2eRepo returns a new repository on main with one commit, "base", which adds a.txt containing
// "base".
func e2eRepo(t *testing.T) *gittest.Repo {
	t.Helper()
	repo := gittest.NewRepo(t)
	repo.WriteFile("a.txt", "base\n")
	repo.CommitAll("base")
	return repo
}

// e2eFeatureRepo returns an e2eRepo with a branch called feature, one commit ("feature work",
// which adds b.txt) ahead of main, and main checked out. With mainMoved, main has also moved on
// with a commit of its own ("main work", which adds c.txt), so the two branches have split.
func e2eFeatureRepo(t *testing.T, mainMoved bool) *gittest.Repo {
	t.Helper()
	repo := e2eRepo(t)
	repo.Git("switch", "-q", "-c", "feature")
	repo.WriteFile("b.txt", "feature\n")
	repo.CommitAll("feature work")
	repo.Git("switch", "-q", "main")
	if mainMoved {
		repo.WriteFile("c.txt", "main\n")
		repo.CommitAll("main work")
	}
	return repo
}

// e2eOutsideRepo returns an empty folder that isn't inside any repository, and the environment to
// run ezgit there with. Git is stopped from looking in the folders above for a repository, in case
// the temporary folder is itself inside one.
func e2eOutsideRepo(t *testing.T) (dir string, env []string) {
	t.Helper()
	dir = t.TempDir()
	return dir, slices.Concat(gittest.Env(t), []string{"GIT_CEILING_DIRECTORIES=" + filepath.Dir(dir)})
}

// e2eGit runs git in the repository and returns what it printed, trimmed. The test fails if git
// does.
func e2eGit(repo *gittest.Repo, args ...string) string {
	return strings.TrimSpace(repo.Git(args...))
}

// ezgitCheck fails the test unless ezgit exited with wantCode and printed each of wants, and then
// shows everything it printed.
func ezgitCheck(t *testing.T, out string, code, wantCode int, wants ...string) {
	t.Helper()
	failed := false
	if code != wantCode {
		t.Errorf("exit code %d, want %d", code, wantCode)
		failed = true
	}
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("output is missing %q", want)
			failed = true
		}
	}
	if failed {
		t.Logf("ezgit printed:\n%s", out)
	}
}

// ezgitCheckAbsent fails the test if ezgit printed any of unwanted.
func ezgitCheckAbsent(t *testing.T, out string, unwanted ...string) {
	t.Helper()
	for _, u := range unwanted {
		if strings.Contains(out, u) {
			t.Errorf("output contains %q, but shouldn't. ezgit printed:\n%s", u, out)
		}
	}
}
