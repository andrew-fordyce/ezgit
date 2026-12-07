package commands

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// rmCaptureStdout runs f and returns everything it printed.
func rmCaptureStdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = original }()

	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	w.Close()
	out := <-done
	r.Close()
	return out
}

func TestRmRequestArgs(t *testing.T) {
	base := []string{"--literal-pathspecs", "rm", "--pathspec-from-file=-", "--pathspec-file-nul"}
	tests := []struct {
		name   string
		r      rmRequest
		dryRun bool
		extra  []string
	}{
		{"remove", rmRequest{}, false, nil},
		{"dry run", rmRequest{}, true, []string{"-n"}},
		{"forced dry run of --cached", rmRequest{cached: true, force: true}, true, []string{"-n", "--cached", "-f"}},
		// every file is listed on its own, so folders don't need -r
		{"folders need no -r", rmRequest{recursive: true}, false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := slices.Concat(base, tt.extra)
			if got := tt.r.args(tt.dryRun); !slices.Equal(got, want) {
				t.Errorf("args(%v) = %q, want %q", tt.dryRun, got, want)
			}
		})
	}
}

func TestRmRequestInput(t *testing.T) {
	tests := []struct {
		name  string
		files []string
		want  string
	}{
		{"one file", []string{"old.txt"}, "old.txt\x00"},
		{"awkward names", []string{"a.txt", "docs/my notes.txt", "a[1].txt"}, "a.txt\x00docs/my notes.txt\x00a[1].txt\x00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := rmRequest{files: tt.files}
			if got := r.input(); got != tt.want {
				t.Errorf("input() with files %q = %q, want %q", tt.files, got, tt.want)
			}
		})
	}
}

func TestRmRequestShownCommand(t *testing.T) {
	tests := []struct {
		name   string
		r      rmRequest
		dryRun bool
		want   string
	}{
		{"one file", rmRequest{typed: []string{"old.txt"}}, false, "git rm -- old.txt"},
		{"dry run of a folder", rmRequest{typed: []string{"docs"}, recursive: true}, true, "git rm -n -r -- docs"},
		{"cached and forced", rmRequest{typed: []string{".env"}, cached: true, force: true}, false, "git rm --cached -f -- .env"},
		{"paths as typed", rmRequest{paths: []string{"sub/a b.txt"}, typed: []string{"a b.txt"}}, false, "git rm -- 'a b.txt'"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.r.shownCommand(tt.dryRun); got != tt.want {
				t.Errorf("shownCommand(%v) = %q, want %q", tt.dryRun, got, tt.want)
			}
		})
	}
}

func TestExplainRmRefusal(t *testing.T) {
	// each gitSaid is what a real `git rm -n` printed when it refused
	tests := []struct {
		name    string
		typed   []string
		cached  bool
		gitSaid string
		want    []string
		notWant []string
	}{
		{
			name:  "uncommitted changes",
			typed: []string{"mod.txt"},
			gitSaid: "error: the following file has local modifications:\n    mod.txt\n" +
				"(use --cached to keep the file, or -f to force removal)\n",
			want: []string{
				"Error: Git refused to remove these files. Nothing was changed.",
				"  error: the following file has local modifications:",
				"ezgit rm --cached mod.txt",
				"ezgit rm --force mod.txt",
			},
			notWant: []string{"ezgit unstage", "Read Git's message above"},
		},
		{
			name:  "changes staged in the index",
			typed: []string{"mod.txt"},
			gitSaid: "error: the following file has changes staged in the index:\n    mod.txt\n" +
				"(use --cached to keep the file, or -f to force removal)\n",
			want: []string{
				"ezgit rm --cached mod.txt",
				"ezgit rm --force mod.txt",
			},
			notWant: []string{"ezgit unstage", "Read Git's message above"},
		},
		{
			name:  "paths are quoted for copying",
			typed: []string{"a.txt", "docs/my notes.txt"},
			gitSaid: "error: the following files have local modifications:\n    a.txt\n    docs/my notes.txt\n" +
				"(use --cached to keep the file, or -f to force removal)\n",
			want: []string{
				"ezgit rm --cached a.txt 'docs/my notes.txt'",
				"ezgit rm --force a.txt 'docs/my notes.txt'",
			},
		},
		{
			name:  "staged changes that match neither side",
			typed: []string{"both.txt"},
			gitSaid: "error: the following file has staged content different from both the\nfile and the HEAD:\n" +
				"    both.txt\n(use -f to force removal)\n",
			want:    []string{"ezgit unstage", "ezgit rm --force both.txt"},
			notWant: []string{"ezgit rm --cached", "Read Git's message above"},
		},
		{
			name:    "anything else",
			typed:   []string{"missing.txt"},
			gitSaid: "fatal: pathspec 'missing.txt' did not match any files\n",
			want: []string{
				"  fatal: pathspec 'missing.txt' did not match any files",
				"Read Git's message above for the reason.",
			},
			notWant: []string{"ezgit rm --force", "ezgit rm --cached"},
		},
		{
			// a --cached run that still refuses must suggest --cached --force, not bare --force:
			// --force alone deletes the file from disk too, which --cached was meant to avoid
			name:   "already --cached: the force suggestion keeps --cached",
			typed:  []string{"mod.txt"},
			cached: true,
			gitSaid: "error: the following file has local modifications:\n    mod.txt\n" +
				"(use --cached to keep the file, or -f to force removal)\n",
			want:    []string{"ezgit rm --cached --force mod.txt"},
			notWant: []string{"ezgit rm --force mod.txt"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var code int
			out := rmCaptureStdout(t, func() { code = explainRmRefusal(rmRequest{typed: tt.typed, cached: tt.cached}, tt.gitSaid) })
			if code != 1 {
				t.Errorf("explainRmRefusal(%q) = %d, want 1", tt.gitSaid, code)
			}
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("explainRmRefusal(%q) printed:\n%s\nwant it to include %q", tt.gitSaid, out, w)
				}
			}
			for _, w := range tt.notWant {
				if strings.Contains(out, w) {
					t.Errorf("explainRmRefusal(%q) printed:\n%s\nwant it not to include %q", tt.gitSaid, out, w)
				}
			}
		})
	}
}

func TestGitignoreEntry(t *testing.T) {
	tests := []struct {
		name     string
		repoPath string
		dir      bool
		exact    bool
		want     string
	}{
		{"file", "notes.txt", false, true, "/notes.txt"},
		{"folder", "build", true, true, "/build/"},
		{"nested file", "config/local.env", false, true, "/config/local.env"},
		{"brackets are escaped", "a[1].txt", false, true, `/a\[1].txt`},
		{"wildcards are escaped", "we*ird?.txt", false, true, `/we\*ird\?.txt`},
		{"backslash is escaped", `back\slash.txt`, false, true, `/back\\slash.txt`},
		{"leading # needs no escape", "#notes.txt", false, true, "/#notes.txt"},
		{"typed pattern with a folder is kept anchored", "logs/*.log", false, false, "/logs/*.log"},
		{"a bare typed pattern is left unanchored, so it still matches in every subfolder",
			"*.log", false, false, "*.log"},
		{"a trailing space is escaped so Git doesn't trim it", "trailer ", false, true, `/trailer\ `},
		{"several trailing spaces are each escaped", "trailer  ", false, true, `/trailer\ \ `},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := gitignoreEntry(tt.repoPath, tt.dir, tt.exact); got != tt.want {
				t.Errorf("gitignoreEntry(%q, %v, %v) = %q, want %q", tt.repoPath, tt.dir, tt.exact, got, tt.want)
			}
		})
	}
}

func TestAppendGitignore(t *testing.T) {
	lines := []string{"/.env", "/build/"}
	tests := []struct {
		name     string
		exists   bool
		existing string
		want     string
	}{
		{"creates the file", false, "", "/.env\n/build/\n"},
		{"empty file", true, "", "/.env\n/build/\n"},
		{"after a finished line", true, "node_modules/\n", "node_modules/\n/.env\n/build/\n"},
		{"finishes the last line first", true, "node_modules/", "node_modules/\n/.env\n/build/\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			file := filepath.Join(root, ".gitignore")
			if tt.exists {
				if err := os.WriteFile(file, []byte(tt.existing), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := appendGitignore(root, lines); err != nil {
				t.Fatalf("appendGitignore(%q) = %v, want nil", lines, err)
			}
			got, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("appendGitignore(%q) to %q gave %q, want %q", lines, tt.existing, got, tt.want)
			}
		})
	}

	t.Run("missing folder", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "missing")
		if err := appendGitignore(root, lines); err == nil {
			t.Errorf("appendGitignore in %q = nil, want an error", root)
		}
	})
}
