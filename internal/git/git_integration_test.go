package git

import (
	"errors"
	"ezgit/internal/gittest"
	"slices"
	"strings"
	"testing"
)

// The tests in this file run the real git in a temporary repository, to check that ezgit's
// commands and parsers agree with what Git actually does. They are skipped when git isn't
// installed, or with `go test -short`.

// newTestRepo creates an empty repository on branch main. The code under test runs git itself, so
// the test's own environment gets the repository's isolated Git settings too.
func newTestRepo(t *testing.T) *gittest.Repo {
	t.Helper()
	repo := gittest.NewRepo(t)
	repo.Setenv()
	return repo
}

func numberedLines(n int) []string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = "line " + string(rune('a'+i))
	}
	return lines
}

func TestApplyHunkChoicesStagesAndUnstagesChosenHunks(t *testing.T) {
	repo := newTestRepo(t)
	root := repo.Root
	lines := numberedLines(12)
	repo.WriteFile("a.txt", strings.Join(lines, "\n")+"\n")
	repo.CommitAll("first")

	// two hunks: a line inserted near the top, and a line changed near the bottom
	changed := slices.Insert(slices.Clone(lines), 2, "inserted")
	changed[11] = "changed"
	repo.WriteFile("a.txt", strings.Join(changed, "\n")+"\n")

	files, ok := fileHunks(root, []string{"a.txt"}, false)
	if !ok || len(files) != 1 || len(files[0].Hunks) != 2 {
		t.Fatalf("fileHunks() = %+v, %t; want a.txt with two hunks", files, ok)
	}

	var events []ApplyEvent
	done, err := ApplyHunkChoices(root, []HunkChoice{{File: files[0], Hunks: []int{1}}}, false, nil,
		func(ev ApplyEvent) { events = append(events, ev) })
	if done != 1 || err != nil {
		t.Fatalf("ApplyHunkChoices() = %d, %v; want 1, nil", done, err)
	}
	if len(events) != 1 || events[0].Path != "a.txt" || events[0].Hunks != 1 || events[0].Whole ||
		!slices.Equal(events[0].Command, applyPatchArgs(false)) {
		t.Errorf("events = %+v", events)
	}

	// only the second hunk is staged, and only the first is left unstaged
	staged, _ := fileHunks(root, []string{"a.txt"}, true)
	if len(staged) != 1 || len(staged[0].Hunks) != 1 || !hunkAdds(staged[0].Hunks[0], "changed") {
		t.Fatalf("staged = %+v, want just the hunk adding %q", staged, "changed")
	}
	unstaged, _ := fileHunks(root, []string{"a.txt"}, false)
	if len(unstaged) != 1 || len(unstaged[0].Hunks) != 1 || !hunkAdds(unstaged[0].Hunks[0], "inserted") {
		t.Fatalf("unstaged = %+v, want just the hunk adding %q", unstaged, "inserted")
	}

	// unstaging it again leaves nothing staged
	if done, err := ApplyHunkChoices(root, []HunkChoice{{File: staged[0], Hunks: []int{0}}}, true, nil, nil); done != 1 || err != nil {
		t.Fatalf("ApplyHunkChoices(reverse) = %d, %v; want 1, nil", done, err)
	}
	if staged, _ := fileHunks(root, []string{"a.txt"}, true); len(staged) != 0 {
		t.Errorf("staged after unstaging = %+v, want nothing", staged)
	}
}

func hunkAdds(h DiffHunk, text string) bool {
	return slices.ContainsFunc(h.Lines, func(l DiffLine) bool { return l.Kind == LineAdded && l.Text == text })
}

func TestApplyHunkChoicesStopsAtTheFirstFailure(t *testing.T) {
	repo := newTestRepo(t)
	root := repo.Root
	repo.WriteFile("a.txt", "a\n")
	repo.WriteFile("b.txt", "b\n")
	wholeFile := func(f FilePatch) []string { return []string{"add", "--", f.Path} }
	choices := []HunkChoice{
		{File: FilePatch{GitPath: GitPath{Path: "a.txt"}}, Whole: true},
		{File: FilePatch{GitPath: GitPath{Path: "b.txt"}}}, // no hunks: can't be staged in parts
		{File: FilePatch{GitPath: GitPath{Path: "b.txt"}}, Whole: true},
	}

	done, err := ApplyHunkChoices(root, choices, false, wholeFile, nil)
	var applyErr *ApplyError
	if done != 1 || !errors.As(err, &applyErr) || applyErr.Err == nil || applyErr.Event.Step != 2 {
		t.Fatalf("ApplyHunkChoices() = %d, %v; want 1 and an ApplyError for step 2", done, err)
	}
	if paths, _ := StagedPaths(root); !slices.Equal(paths, []string{"a.txt"}) {
		t.Errorf("StagedPaths() = %q, want just a.txt", paths)
	}
}

func TestParseGitStatusZWithRealRename(t *testing.T) {
	repo := newTestRepo(t)
	repo.WriteFile("old name.txt", "content\n")
	repo.CommitAll("first")
	repo.Git("mv", "old name.txt", "new name.txt")

	raw, _ := Git(repo.Root, "status", "--porcelain=v1", "-z")
	want := []statusRecord{{Code: "R ", Path: "new name.txt", Orig: "old name.txt"}}
	if got := ParseGitStatusZ(raw); !slices.Equal(got, want) {
		t.Errorf("ParseGitStatusZ(%q) = %+v, want %+v", raw, got, want)
	}
}

func TestGitEnvPassesExtraEnvironment(t *testing.T) {
	repo := newTestRepo(t)
	// GIT_AUTHOR_NAME/EMAIL only take effect through the environment, not a flag, so this proves
	// GitEnv's extra variables really reach the git process.
	out, ok := GitEnv(repo.Root, []string{"GIT_AUTHOR_NAME=Custom Name", "GIT_AUTHOR_EMAIL=custom@example.com"}, "var", "GIT_AUTHOR_IDENT")
	if !ok {
		t.Fatalf("GitEnv() ok = false, out = %q", out)
	}
	if !strings.Contains(out, "Custom Name") || !strings.Contains(out, "custom@example.com") {
		t.Errorf("GitEnv() = %q, want it to reflect the extra environment", out)
	}
}

func TestListRefsWithRemoteBranch(t *testing.T) {
	repo := newTestRepo(t)
	repo.WriteFile("a.txt", "a\n")
	repo.CommitAll("first")
	repo.Git("update-ref", "refs/remotes/origin/feature/x", "HEAD")

	refs, ok := ListRefs(repo.Root, "refs/remotes")
	if !ok || len(refs) != 1 {
		t.Fatalf("ListRefs() = %+v, %t; want one remote branch", refs, ok)
	}
	if item := refs[0].ToBranchItem(); refs[0].Remote != "origin" || item.Name != "feature/x" || item.Ref != "origin/feature/x" {
		t.Errorf("remote branch = %+v, branch item %+v", refs[0], item)
	}
}

func TestReadRepoStateDuringMergeConflict(t *testing.T) {
	repo := newTestRepo(t)
	repo.ConflictingBranches()
	root := repo.Root
	if _, ok := Git(root, "merge", "main"); ok {
		t.Fatal("git merge succeeded; the test needs a conflict")
	}

	state, ok := ReadRepoState(root)
	if !ok || state.Operation() != OpMerge {
		t.Fatalf("ReadRepoState() = %+v, %t; want a merge in progress", state, ok)
	}
	if paths, _ := UnmergedPaths(root); !slices.Equal(paths, []string{"a.txt"}) {
		t.Errorf("UnmergedPaths() = %q, want a.txt", paths)
	}
	if marked, err := FileHasConflictMarkers(root, "a.txt"); !marked || err != nil {
		t.Errorf("FileHasConflictMarkers() = %t, %v; want true", marked, err)
	}

	repo.Git("merge", "--abort")
	if state, _ := ReadRepoState(root); state.Operation() != OpNone {
		t.Errorf("Operation() after abort = %q, want none", state.Operation())
	}
}

func TestReadRepoStateDuringRebaseConflict(t *testing.T) {
	repo := newTestRepo(t)
	repo.ConflictingBranches()
	root := repo.Root
	if _, ok := Git(root, "rebase", "main"); ok {
		t.Fatal("git rebase succeeded; the test needs a conflict")
	}

	state, ok := ReadRepoState(root)
	if !ok || state.Operation() != OpRebase {
		t.Fatalf("ReadRepoState() = %+v, %t; want a rebase in progress", state, ok)
	}
	if state.rebase.headName != "other" || state.rebase.current == "" {
		t.Errorf("rebase = %+v, want branch other and the stopped commit", *state.rebase)
	}
	if step, total := RebaseProgress(root); step != 1 || total != 1 {
		t.Errorf("RebaseProgress() = %d, %d; want 1, 1", step, total)
	}
}
