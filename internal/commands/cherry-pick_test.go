package commands

import (
	"slices"
	"testing"
)

func TestCherryPickRequestProblem(t *testing.T) {
	tests := []struct {
		name string
		req  cherryPickRequest
		want string
	}{
		{"one commit", cherryPickRequest{commits: []string{"1a2b3c4"}}, ""},
		{"a merge commit with its mainline", cherryPickRequest{commits: []string{"1a2b3c4"}, mainline: 1}, ""},
		{"no commits", cherryPickRequest{mainline: 1}, "choose at least one commit to cherry-pick"},
		{
			"negative mainline",
			cherryPickRequest{commits: []string{"1a2b3c4"}, mainline: -1},
			"the mainline parent number must be 1 or more",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.req.problem(); got != tc.want {
				t.Errorf("%+v.problem() = %q, want %q", tc.req, got, tc.want)
			}
		})
	}
}

func TestCherryPickRequestArgs(t *testing.T) {
	tests := []struct {
		name string
		req  cherryPickRequest
		want []string
	}{
		{
			"commits in the order given",
			cherryPickRequest{commits: []string{"5d6e7f8", "1a2b3c4"}},
			[]string{"cherry-pick", "5d6e7f8", "1a2b3c4"},
		},
		{
			"options come before the commits",
			cherryPickRequest{commits: []string{"main..feature"}, noCommit: true, mainline: 2, recordOrigin: true},
			[]string{"cherry-pick", "-x", "--no-commit", "-m", "2", "main..feature"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.req.args(); !slices.Equal(got, tc.want) {
				t.Errorf("%+v.args() = %q, want %q", tc.req, got, tc.want)
			}
		})
	}
}

func TestParseGitCherry(t *testing.T) {
	// Real `git cherry -v` output (Git 2.56): "+" is a commit still to copy, "-" one whose change
	// is already upstream. A commit with an empty subject leaves a trailing space after its hash.
	gitOutput := "+ d095d1d1b097a943c13be492a428b10079a2b62d Add two\n" +
		"- 13cdc64abcae3411f0c6efd3e60cc5d459847944 Add b\n" +
		"+ 3c13f6605cc4d1102f8b526af6c925d9079f6532 Fix  spacing   inside\n" +
		"+ a95e995e0d1de0c0d1ff4505d7e013b556fc79ee \n"
	tests := []struct {
		name string
		raw  string
		want []cherryCommit
	}{
		{
			name: "new and already applied commits",
			raw:  gitOutput,
			want: []cherryCommit{
				{hash: "d095d1d1b097a943c13be492a428b10079a2b62d", subject: "Add two"},
				{hash: "13cdc64abcae3411f0c6efd3e60cc5d459847944", subject: "Add b", applied: true},
				{hash: "3c13f6605cc4d1102f8b526af6c925d9079f6532", subject: "Fix  spacing   inside"},
				{hash: "a95e995e0d1de0c0d1ff4505d7e013b556fc79ee", subject: ""},
			},
		},
		{
			name: "Windows line endings",
			raw:  "+ 1a2b3c4 Add two\r\n- 5d6e7f8 Add b\r\n",
			want: []cherryCommit{{hash: "1a2b3c4", subject: "Add two"}, {hash: "5d6e7f8", subject: "Add b", applied: true}},
		},
		{
			name: "lines in any other shape are skipped",
			raw:  "\n* 1a2b3c4 Not a cherry line\n+\n+1a2b3c4 No space after the sign\n",
			want: nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseGitCherry(tc.raw); !slices.Equal(got, tc.want) {
				t.Errorf("parseGitCherry(%q) =\n%+v\nwant\n%+v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestParseRevListParents(t *testing.T) {
	// Real `git rev-list --parents --no-walk=unsorted` output (Git 2.56) for a merge commit, the
	// first commit (no parents) and an ordinary commit, in the order they were named.
	gitOutput := "d7333e19fa3bf8ff1f0cd3e75f87f86aeb30e40b a95e995e0d1de0c0d1ff4505d7e013b556fc79ee ea5d8f45e022e601dba308349efa182f33d20a6d\n" +
		"d05c350578bf7416cc4219d612a218d8597a3d7c\n" +
		"e9e9ffff3413636ded981bff1a094d87bb9fe454 d7333e19fa3bf8ff1f0cd3e75f87f86aeb30e40b\n"
	tests := []struct {
		name string
		raw  string
		want []pickTarget
	}{
		{
			name: "merge, first and ordinary commits",
			raw:  gitOutput,
			want: []pickTarget{
				{hash: "d7333e19fa3bf8ff1f0cd3e75f87f86aeb30e40b", parents: 2},
				{hash: "d05c350578bf7416cc4219d612a218d8597a3d7c", parents: 0},
				{hash: "e9e9ffff3413636ded981bff1a094d87bb9fe454", parents: 1},
			},
		},
		{
			name: "Windows line endings and a blank line",
			raw:  "1a2b3c4 5d6e7f8\r\n\r\n",
			want: []pickTarget{{hash: "1a2b3c4", parents: 1}},
		},
		{name: "no output", raw: "", want: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseRevListParents(tc.raw); !slices.Equal(got, tc.want) {
				t.Errorf("parseRevListParents(%q) = %+v, want %+v", tc.raw, got, tc.want)
			}
		})
	}
}
