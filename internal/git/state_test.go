package git

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestParseLeftRightCounts(t *testing.T) {
	tests := []struct {
		out         string
		left, right int
		ok          bool
	}{
		{"3\t5\n", 3, 5, true},
		{"0\t0\n", 0, 0, true},
		{"", 0, 0, false},
		{"7\n", 0, 0, false},
		{"x\t1\n", 0, 1, false},
	}
	for _, tc := range tests {
		left, right, ok := ParseLeftRightCounts(tc.out)
		if left != tc.left || right != tc.right || ok != tc.ok {
			t.Errorf("ParseLeftRightCounts(%q) = %d, %d, %t; want %d, %d, %t",
				tc.out, left, right, ok, tc.left, tc.right, tc.ok)
		}
	}
}

func TestTrackingInfoRemote(t *testing.T) {
	tests := []struct{ upstream, want string }{
		{"origin/main", "origin"},
		{"upstream/feature/x", "upstream"},
		{"", ""},
	}
	for _, tc := range tests {
		if got := (TrackingInfo{Upstream: tc.upstream}).Remote(); got != tc.want {
			t.Errorf("TrackingInfo{Upstream: %q}.Remote() = %q, want %q", tc.upstream, got, tc.want)
		}
	}
}

func TestOperationArgs(t *testing.T) {
	tests := []struct {
		op   Operation
		step Step
		want []string
	}{
		{OpMerge, StepContinue, []string{"commit", "--no-edit"}},
		{OpRebase, StepSkip, []string{"rebase", "--skip"}},
		{OpBisect, StepAbort, []string{"bisect", "reset"}},
		{OpMerge, StepSkip, nil},
		{OpBisect, StepContinue, nil},
		{OpNone, StepAbort, nil},
	}
	for _, tc := range tests {
		if got := tc.op.Args(tc.step); !slices.Equal(got, tc.want) {
			t.Errorf("%q.Args(%d) = %q, want %q", tc.op, tc.step, got, tc.want)
		}
	}
}

func TestRepoStateOperation(t *testing.T) {
	tests := []struct {
		name  string
		state repoState
		want  Operation
	}{
		{"nothing in progress", repoState{}, OpNone},
		{"merge", repoState{Merging: true}, OpMerge},
		{"cherry-pick", repoState{cherryPicking: true}, OpCherryPick},
		{"revert", repoState{reverting: true}, OpRevert},
		{"bisect", repoState{bisecting: true}, OpBisect},
		{"several reverts, between commits", repoState{sequence: &sequenceProgress{op: OpRevert}}, OpRevert},
		{"a rebase outranks what it is doing", repoState{rebase: &rebaseProgress{}, Merging: true, cherryPicking: true}, OpRebase},
		{"a merge outranks a cherry-pick", repoState{Merging: true, cherryPicking: true}, OpMerge},
		{"a stopped cherry-pick outranks bisect", repoState{cherryPicking: true, bisecting: true}, OpCherryPick},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.state.Operation(); got != tc.want {
				t.Errorf("Operation() = %q, want %q", got, tc.want)
			}
		})
	}
}

// writeStateFiles creates Git bookkeeping files (path -> content) under gitDir.
func writeStateFiles(t *testing.T, gitDir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(gitDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReadRebaseProgress(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  *rebaseProgress
	}{
		{"no rebase", nil, nil},
		{
			name: "merge backend",
			files: map[string]string{
				"REBASE_HEAD":              "def5678\n",
				"rebase-merge/interactive": "",
				"rebase-merge/onto":        "abc1234\n",
				"rebase-merge/head-name":   "refs/heads/feature/x\n",
				"rebase-merge/msgnum":      "3\n",
				"rebase-merge/end":         "7\n",
			},
			want: &rebaseProgress{interactive: true, onto: "abc1234", headName: "feature/x", step: 3, total: 7, current: "def5678"},
		},
		{
			name: "apply backend",
			files: map[string]string{
				"rebase-apply/onto":      "abc1234\n",
				"rebase-apply/head-name": "refs/heads/main\n",
				"rebase-apply/next":      "2\n",
				"rebase-apply/last":      "4\n",
			},
			want: &rebaseProgress{onto: "abc1234", headName: "main", step: 2, total: 4},
		},
		{
			name:  "git am is not a rebase",
			files: map[string]string{"rebase-apply/applying": "", "rebase-apply/next": "1\n"},
			want:  nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gitDir := t.TempDir()
			writeStateFiles(t, gitDir, tc.files)
			got := readRebaseProgress(gitDir)
			if (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
				t.Errorf("readRebaseProgress() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestReadSequenceProgress(t *testing.T) {
	tests := []struct {
		name          string
		files         map[string]string
		wantNil       bool
		wantOp        Operation
		wantRemaining int
	}{
		{name: "no sequencer", wantNil: true},
		{name: "cherry-picks", files: map[string]string{"sequencer/todo": "pick abc1234 One\npick def5678 Two\n"}, wantOp: OpCherryPick, wantRemaining: 2},
		{name: "reverts", files: map[string]string{"sequencer/todo": "revert abc1234 One\n"}, wantOp: OpRevert, wantRemaining: 1},
		{name: "nothing left to do", files: map[string]string{"sequencer/head": "abc1234\n"}, wantOp: OpCherryPick},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gitDir := t.TempDir()
			writeStateFiles(t, gitDir, tc.files)
			got := readSequenceProgress(gitDir)
			if tc.wantNil {
				if got != nil {
					t.Errorf("readSequenceProgress() = %+v, want nil", got)
				}
				return
			}
			if got == nil || got.op != tc.wantOp || len(got.remaining) != tc.wantRemaining {
				t.Errorf("readSequenceProgress() = %+v, want op %q with %d remaining", got, tc.wantOp, tc.wantRemaining)
			}
		})
	}
}

func TestParseUpstreamTrack(t *testing.T) {
	tests := []struct {
		name       string
		track      string
		wantAhead  int
		wantBehind int
		wantGone   bool
	}{
		{"up to date or not tracking", "", 0, 0, false},
		{"ahead", "[ahead 2]", 2, 0, false},
		{"behind", "[behind 3]", 0, 3, false},
		{"ahead and behind", "[ahead 12, behind 104]", 12, 104, false},
		{"upstream deleted", "[gone]", 0, 0, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ahead, behind, gone := ParseUpstreamTrack(tc.track)
			if ahead != tc.wantAhead || behind != tc.wantBehind || gone != tc.wantGone {
				t.Errorf("ParseUpstreamTrack(%q) = %d, %d, %t; want %d, %d, %t",
					tc.track, ahead, behind, gone, tc.wantAhead, tc.wantBehind, tc.wantGone)
			}
		})
	}
}

func TestParseRebaseTodo(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want []RebaseTodoItem
	}{
		{
			name: "pick",
			raw:  "pick abc1234 Fix typo",
			want: []RebaseTodoItem{{Action: "pick", Hash: "abc1234", Subject: "Fix typo"}},
		},
		{
			name: "one-letter action is expanded",
			raw:  "s abc1234 Fix typo",
			want: []RebaseTodoItem{{Action: "squash", Hash: "abc1234", Subject: "Fix typo"}},
		},
		{
			name: "leading # on the subject is dropped",
			raw:  "pick abc1234 # Fix typo",
			want: []RebaseTodoItem{{Action: "pick", Hash: "abc1234", Subject: "Fix typo"}},
		},
		{
			name: "fixup keeps its -C option",
			raw:  "fixup -C abc1234 Fix typo",
			want: []RebaseTodoItem{{Action: "fixup", option: "-C", Hash: "abc1234", Subject: "Fix typo"}},
		},
		{
			name: "other actions keep their text in Arg",
			raw:  "exec go test ./...",
			want: []RebaseTodoItem{{Action: "exec", Arg: "go test ./..."}},
		},
		{
			name: "comments and blank lines are skipped, CRLF is handled",
			raw:  "# Rebase 1111111..abc1234 onto 1111111\r\n\r\npick abc1234 Fix typo\r\nbreak\r\n",
			want: []RebaseTodoItem{
				{Action: "pick", Hash: "abc1234", Subject: "Fix typo"},
				{Action: "break"},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseRebaseTodo(tc.raw); !slices.Equal(got, tc.want) {
				t.Errorf("parseRebaseTodo(%q) =\n%+v\nwant\n%+v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestFormatRebaseTodo(t *testing.T) {
	items := []RebaseTodoItem{
		{Action: "pick", Hash: "abc1234", Subject: "Fix typo"},
		{Action: "fixup", option: "-C", Hash: "def5678", Subject: "Better wording"},
		{Action: "exec", Arg: "go test ./..."},
		{Action: "break"},
	}
	want := "pick abc1234 Fix typo\n" +
		"fixup -C def5678 Better wording\n" +
		"exec go test ./...\n" +
		"break\n"

	got := FormatRebaseTodo(items)
	if got != want {
		t.Errorf("FormatRebaseTodo() = %q, want %q", got, want)
	}
	// What ezgit writes into the todo file must read back unchanged.
	if back := parseRebaseTodo(got); !slices.Equal(back, items) {
		t.Errorf("parseRebaseTodo(FormatRebaseTodo()) =\n%+v\nwant\n%+v", back, items)
	}
}
