package commands

import (
	gitpkg "ezgit/internal/git"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestStepHint(t *testing.T) {
	tests := []struct {
		name string
		op   gitpkg.Operation
		step gitpkg.Step
		want string
	}{
		{"ezgit's own command", gitpkg.OpRebase, gitpkg.StepContinue, "ezgit rebase --continue"},
		{"ezgit's own skip", gitpkg.OpCherryPick, gitpkg.StepSkip, "ezgit cherry-pick --skip"},
		{"falls back to the git command", gitpkg.OpRevert, gitpkg.StepContinue, "git revert --no-edit --continue"},
		{"git command for bisect", gitpkg.OpBisect, gitpkg.StepAbort, "git bisect reset"},
		{"a merge can't skip", gitpkg.OpMerge, gitpkg.StepSkip, ""},
		{"a bisect can't continue", gitpkg.OpBisect, gitpkg.StepContinue, ""},
		{"no operation", gitpkg.OpNone, gitpkg.StepAbort, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := stepHint(tc.op, tc.step); got != tc.want {
				t.Errorf("stepHint(%q, %d) = %q, want %q", tc.op, tc.step, got, tc.want)
			}
		})
	}
}

func TestConflictAdvice(t *testing.T) {
	paths := []string{"a.txt", "dir/b.go"}
	incoming := "1a2b3c4 (Add a feature)"
	tests := []struct {
		name         string
		op           gitpkg.Operation
		wantContinue string
		wantSkip     string
		wantAbort    string
		wantNote     bool
	}{
		{
			// a squash merge has nothing to continue or abort
			name:         "squash merge",
			op:           gitpkg.OpNone,
			wantContinue: "ezgit commit",
			wantAbort:    "git reset --merge",
		},
		{
			name:         "merge",
			op:           gitpkg.OpMerge,
			wantContinue: "ezgit merge --continue",
			wantAbort:    "ezgit merge --abort",
		},
		{
			name:         "rebase",
			op:           gitpkg.OpRebase,
			wantContinue: "ezgit rebase --continue",
			wantSkip:     "ezgit rebase --skip",
			wantAbort:    "ezgit rebase --abort",
			wantNote:     true,
		},
		{
			name:         "cherry-pick",
			op:           gitpkg.OpCherryPick,
			wantContinue: "ezgit cherry-pick --continue",
			wantSkip:     "ezgit cherry-pick --skip",
			wantAbort:    "ezgit cherry-pick --abort",
			wantNote:     true,
		},
		{
			name:         "revert",
			op:           gitpkg.OpRevert,
			wantContinue: "git revert --no-edit --continue",
			wantSkip:     "git revert --skip",
			wantAbort:    "git revert --abort",
			wantNote:     true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := conflictAdvice(tc.op, paths, incoming)
			if got.ContinueHint != tc.wantContinue || got.SkipHint != tc.wantSkip || got.AbortHint != tc.wantAbort {
				t.Errorf("conflictAdvice(%q) hints = %q, %q, %q, want %q, %q, %q", tc.op,
					got.ContinueHint, got.SkipHint, got.AbortHint, tc.wantContinue, tc.wantSkip, tc.wantAbort)
			}
			if (got.SkipLead != "") != (got.SkipHint != "") {
				t.Errorf("conflictAdvice(%q) SkipLead = %q with SkipHint %q", tc.op, got.SkipLead, got.SkipHint)
			}
			if (got.ContinueNote != "") != tc.wantNote {
				t.Errorf("conflictAdvice(%q) ContinueNote = %q, want a note: %v", tc.op, got.ContinueNote, tc.wantNote)
			}
			if !slices.Equal(got.Paths, paths) || got.IncomingLabel != incoming {
				t.Errorf("conflictAdvice(%q) Paths, IncomingLabel = %q, %q, want %q, %q",
					tc.op, got.Paths, got.IncomingLabel, paths, incoming)
			}
		})
	}
}

func TestFilesWithConflictMarkers(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"clean.txt":          "no markers here, not even this <<<<<<< one\n",
		"dir/conflicted.txt": "<<<<<<< HEAD\nours\n=======\ntheirs\n>>>>>>> feature\n",
		"left.txt":           "fixed by hand\n>>>>>>> feature\n",
	}
	for name, content := range files {
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name  string
		paths []string
		want  []string
	}{
		{
			"only files with markers, missing files skipped",
			[]string{"clean.txt", "dir/conflicted.txt", "gone.txt", "left.txt"},
			[]string{"dir/conflicted.txt", "left.txt"},
		},
		{"no markers", []string{"clean.txt"}, nil},
		{"no paths", nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := filesWithConflictMarkers(root, tc.paths); !slices.Equal(got, tc.want) {
				t.Errorf("filesWithConflictMarkers(%q) = %q, want %q", tc.paths, got, tc.want)
			}
		})
	}
}
