package commands

import (
	"ezgit/internal/git"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// rebasePlanRows builds a plan with one row per action: row n is commit "cn" with subject "Commit n".
func rebasePlanRows(actions ...string) []planRow {
	rows := make([]planRow, len(actions))
	for i, action := range actions {
		short := fmt.Sprintf("c%d", i+1)
		rows[i] = planRow{hash: short + "-full-hash", short: short, subject: fmt.Sprintf("Commit %d", i+1), action: action}
	}
	return rows
}

// rebasePlanSummary describes a plan on one line, e.g. "c1 pick, c2 reword (New words), c3 fixup".
func rebasePlanSummary(rows []planRow) string {
	parts := make([]string, len(rows))
	for i, r := range rows {
		parts[i] = r.short + " " + r.action
		if r.message != "" {
			parts[i] += " (" + r.message + ")"
		}
	}
	return strings.Join(parts, ", ")
}

func TestRebaseRequestArgs(t *testing.T) {
	tests := []struct {
		name string
		req  rebaseRequest
		want []string
	}{
		{"plain", rebaseRequest{upstream: "main"}, []string{"rebase", "main"}},
		{
			"options come before the upstream",
			rebaseRequest{upstream: "abc1234~1", onto: "main", interactive: true, autosquash: true, autostash: true},
			[]string{"rebase", "--interactive", "--autosquash", "--autostash", "--onto", "main", "abc1234~1"},
		},
		{
			"root replaces the upstream",
			rebaseRequest{upstream: "main", root: true, interactive: true},
			[]string{"rebase", "--interactive", "--root"},
		},
		{"root onto a branch", rebaseRequest{onto: "main", root: true}, []string{"rebase", "--onto", "main", "--root"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.req.args(); !slices.Equal(got, tc.want) {
				t.Errorf("%+v.args() = %q, want %q", tc.req, got, tc.want)
			}
		})
	}
}

func TestRewriteRange(t *testing.T) {
	tests := []struct {
		name string
		req  rebaseRequest
		want []string
	}{
		{"commits after the upstream", rebaseRequest{upstream: "abc1234~1"}, []string{"abc1234~1..HEAD"}},
		{"root covers all of HEAD", rebaseRequest{upstream: "main", root: true}, []string{"HEAD"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := rewriteRange(tc.req); !slices.Equal(got, tc.want) {
				t.Errorf("rewriteRange(%+v) = %q, want %q", tc.req, got, tc.want)
			}
		})
	}
}

func TestParsePlanCommand(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantVerb string
		wantIDs  []int
		wantTo   int
	}{
		{"go", "g", "g", nil, 0},
		{"quit, in capitals", "Q", "q", nil, 0},
		{"fold one", "f 2", "f", []int{2}, 0},
		{"fold a range", "f 2-4", "f", []int{2, 3, 4}, 0},
		{"drop several, sorted", "d 4 1", "d", []int{1, 4}, 0},
		{"keep a range except one", "p 1-5 ^3", "p", []int{1, 2, 4, 5}, 0},
		{"fold everything except one, exclude only", "f ^3", "f", []int{1, 2, 4, 5}, 0},
		{"extra spaces and capitals", "  F   2  ", "f", []int{2}, 0},
		{"reword the last commit", "r 5", "r", []int{5}, 0},
		{"move up", "m 4 1", "m", []int{4}, 1},
		{"move down", "M 1 5", "m", []int{1}, 5},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cmd, problem := parsePlanCommand(tc.input, 5)
			if problem != "" {
				t.Fatalf("parsePlanCommand(%q, 5) problem = %q, want none", tc.input, problem)
			}
			if cmd.verb != tc.wantVerb || !slices.Equal(cmd.ids, tc.wantIDs) || cmd.to != tc.wantTo {
				t.Errorf("parsePlanCommand(%q, 5) = %+v, want verb %q, ids %v, to %d",
					tc.input, cmd, tc.wantVerb, tc.wantIDs, tc.wantTo)
			}
		})
	}
}

func TestParsePlanCommandProblems(t *testing.T) {
	const (
		rewordProblem = "reword one commit at a time, e.g. 'r 2' (IDs go from 1 to 5)."
		moveProblem   = "move one commit at a time, e.g. 'm 4 1' moves commit 4 to position 1."
		rangeProblem  = "'m' needs a commit ID and a position, both from 1 to 5."
	)
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"nothing typed", "  ", "type an instruction, such as 'f 2', or 'g' to go."},
		{"go takes nothing after it", "g 2", "'g' doesn't take anything after it."},
		{"fold needs an ID", "f", "say which commit(s), e.g. 'f 2' or 'f 2-4'."},
		{"not an ID", "d x", "'x' is not a valid ID or range."},
		{"ID out of range", "p 2 6", "ID(s) 6 are out of range (1-5)."},
		{"excluding every commit leaves nothing to apply it to", "d ^1-5", "that excludes every commit, so there's nothing left to apply it to."},
		{"reword needs an ID", "r", rewordProblem},
		{"reword two at once", "r 2 3", rewordProblem},
		{"reword out of range", "r 6", rewordProblem},
		{"move needs a position", "m 4", moveProblem},
		{"move with too many numbers", "m 4 1 2", moveProblem},
		{"move past the end", "m 4 6", rangeProblem},
		{"move a word", "m x 1", rangeProblem},
		{"unknown instruction, as typed", "Fold 2", "'Fold' isn't an instruction. Use f, d, p, r, m, g or q."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, problem := parsePlanCommand(tc.input, 5); problem != tc.want {
				t.Errorf("parsePlanCommand(%q, 5) problem = %q, want %q", tc.input, problem, tc.want)
			}
		})
	}
}

func TestApplyPlanCommand(t *testing.T) {
	const before = "c1 pick, c2 reword (New words), c3 pick, c4 pick"
	tests := []struct {
		name string
		verb string
		ids  []int
		to   int
		want string
	}{
		{"fold two", "f", []int{3, 4}, 0, "c1 pick, c2 reword (New words), c3 fixup, c4 fixup"},
		{"drop", "d", []int{1}, 0, "c1 drop, c2 reword (New words), c3 pick, c4 pick"},
		{"keep undoes a reword", "p", []int{2}, 0, "c1 pick, c2 pick, c3 pick, c4 pick"},
		{"fold a reworded commit", "f", []int{2}, 0, "c1 pick, c2 fixup, c3 pick, c4 pick"},
		{"move to the top", "m", []int{4}, 1, "c4 pick, c1 pick, c2 reword (New words), c3 pick"},
		{"move to the bottom", "m", []int{1}, 4, "c2 reword (New words), c3 pick, c4 pick, c1 pick"},
		{"move down one", "m", []int{2}, 3, "c1 pick, c3 pick, c2 reword (New words), c4 pick"},
		{"move to where it already is", "m", []int{3}, 3, before},
		{"reword is left to the caller", "r", []int{1}, 0, before},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rows := rebasePlanRows("pick", "reword", "pick", "pick")
			rows[1].message = "New words"
			cmd := planCommand{verb: tc.verb, ids: tc.ids, to: tc.to}
			if got := rebasePlanSummary(applyPlanCommand(rows, cmd)); got != tc.want {
				t.Errorf("applyPlanCommand(%q, %+v) = %q, want %q", before, cmd, got, tc.want)
			}
			if got := rebasePlanSummary(rows); got != before {
				t.Errorf("applyPlanCommand(%+v) changed the rows it was given to %q", cmd, got)
			}
		})
	}
}

func TestFoldTarget(t *testing.T) {
	tests := []struct {
		name    string
		actions []string
		i       int
		want    int
	}{
		{"the commit above", []string{"pick", "fixup"}, 1, 0},
		{"only the nearest commit above", []string{"pick", "pick", "fixup"}, 2, 1},
		{"a reworded commit", []string{"reword", "fixup"}, 1, 0},
		{"dropped commits are passed over", []string{"pick", "drop", "drop", "fixup"}, 3, 0},
		{"same target as the fold above", []string{"pick", "fixup", "drop", "fixup"}, 3, 0},
		{"first row", []string{"fixup", "pick"}, 0, -1},
		{"only a dropped commit above", []string{"drop", "fixup"}, 1, -1},
		{"the fold above has no target either", []string{"drop", "fixup", "fixup"}, 2, -1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := foldTarget(rebasePlanRows(tc.actions...), tc.i); got != tc.want {
				t.Errorf("foldTarget(%q, %d) = %d, want %d", tc.actions, tc.i, got, tc.want)
			}
		})
	}
}

func TestRebasePlanProblem(t *testing.T) {
	tests := []struct {
		name    string
		actions []string
		want    string
	}{
		{"fold, drop and reword", []string{"pick", "fixup", "drop", "reword"}, ""},
		{"one kept commit is enough", []string{"drop", "reword"}, ""},
		{
			"fold with nothing above it",
			[]string{"fixup", "pick"},
			"commit 1 (c1) is set to fold into the commit above it, but there's no kept commit above it. Move it down, or keep it ('p 1').",
		},
		{
			"fold with only a dropped commit above it",
			[]string{"drop", "fixup", "pick"},
			"commit 2 (c2) is set to fold into the commit above it, but there's no kept commit above it. Move it down, or keep it ('p 2').",
		},
		{
			"everything dropped",
			[]string{"drop", "drop"},
			"every commit would be dropped. Keep at least one, or use ezgit undo to remove commits.",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := rebasePlanProblem(rebasePlanRows(tc.actions...)); got != tc.want {
				t.Errorf("rebasePlanProblem(%q) = %q, want %q", tc.actions, got, tc.want)
			}
		})
	}
}

func TestRebasePlanChanged(t *testing.T) {
	original := rebasePlanRows("pick", "pick", "pick")
	withAction := func(i int, action string) []planRow {
		rows := slices.Clone(original)
		rows[i].action = action
		return rows
	}
	tests := []struct {
		name string
		rows []planRow
		want bool
	}{
		{"left as it is", slices.Clone(original), false},
		{"a fold", withAction(2, "fixup"), true},
		{"a drop", withAction(0, "drop"), true},
		{"a reword", withAction(1, "reword"), true},
		{"reordered", []planRow{original[1], original[0], original[2]}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := rebasePlanChanged(original, tc.rows); got != tc.want {
				t.Errorf("rebasePlanChanged(%q) = %t, want %t", rebasePlanSummary(tc.rows), got, tc.want)
			}
		})
	}
}

func TestShellQuote(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"plain", "plain", "'plain'"},
		{"spaces", "two words", "'two words'"},
		{"single quote", "it's", `'it'\''s'`},
		{"empty", "", "''"},
		{"other special characters are left alone", "$HOME and `pwd`", "'$HOME and `pwd`'"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := shellQuote(tc.in); got != tc.want {
				t.Errorf("shellQuote(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestBuildRebaseTodo(t *testing.T) {
	rows := rebasePlanRows("pick", "fixup", "drop", "reword", "pick")
	messageFile := func(i int) string {
		return filepath.Join("Ann's repo", ".git", "ezgit-rebase", fmt.Sprintf("message-%d.txt", i+1))
	}
	want := []git.RebaseTodoItem{
		{Action: "pick", Hash: rows[0].hash, Subject: "Commit 1"},
		{Action: "fixup", Hash: rows[1].hash, Subject: "Commit 2"},
		{Action: "drop", Hash: rows[2].hash, Subject: "Commit 3"},
		// a reword is a pick, then an exec that amends the message from its file; the path uses
		// forward slashes on every OS and is quoted for sh
		{Action: "pick", Hash: rows[3].hash, Subject: "Commit 4"},
		{Action: "exec", Arg: "git commit --amend --allow-empty --no-verify --quiet -F " +
			`'Ann'\''s repo/.git/ezgit-rebase/message-4.txt'`},
		{Action: "pick", Hash: rows[4].hash, Subject: "Commit 5"},
	}
	if got := buildRebaseTodo(rows, messageFile); !slices.Equal(got, want) {
		t.Errorf("buildRebaseTodo() =\n%+v\nwant\n%+v", got, want)
	}
}
