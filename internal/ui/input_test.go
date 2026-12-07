package ui

import (
	"bufio"
	"slices"
	"strings"
	"testing"
)

// withStdin makes Prompt read input instead of the real stdin for one test, as if it were piped.
func withStdin(t *testing.T, input string) {
	t.Helper()
	originalReader, originalTerminal := stdin, stdinIsTerminal
	stdin, stdinIsTerminal = bufio.NewReader(strings.NewReader(input)), false
	t.Cleanup(func() { stdin, stdinIsTerminal = originalReader, originalTerminal })
}

func TestPrompt(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantOK  bool
		wantOut string
	}{
		{"line ending is removed", "yes\r\n", "yes", true, "Continue: yes\n"},
		{"blank line is an empty answer", "\n", "", true, "Continue: \n"},
		{"last line without a newline", "yes", "yes", true, "Continue: yes\n"},
		{"no input at all", "", "", false, "Continue: \n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			withStdin(t, tc.input)
			var got string
			var ok bool
			out := captureStdout(t, func() { got, ok = Prompt("Continue") })
			if got != tc.want || ok != tc.wantOK {
				t.Errorf("Prompt() = %q, %t; want %q, %t", got, ok, tc.want, tc.wantOK)
			}
			if out != tc.wantOut {
				t.Errorf("Prompt() printed %q, want %q", out, tc.wantOut)
			}
		})
	}
}

func TestPromptReadsOneLineAtATime(t *testing.T) {
	withStdin(t, "first\nsecond\n")
	var first, second string
	captureStdout(t, func() {
		first, _ = Prompt("One")
		second, _ = Prompt("Two")
	})
	if first != "first" || second != "second" {
		t.Errorf("Prompt() twice = %q, %q; want \"first\", \"second\"", first, second)
	}
}

func TestResolveSelection(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		limit      int
		want       []int
		wantReason string
	}{
		{"single IDs", "3 1", 5, []int{1, 3}, ""},
		{"dash range", "2-4", 5, []int{2, 3, 4}, ""},
		{"dot-dot range", "2..4", 5, []int{2, 3, 4}, ""},
		{"single-dot range", "2.4", 5, []int{2, 3, 4}, ""},
		{"backwards range", "4-2", 5, []int{2, 3, 4}, ""},
		{"duplicates are removed", "2 2 1-2", 5, []int{1, 2}, ""},
		{"exclude an ID", "1-5 ^2", 5, []int{1, 3, 4, 5}, ""},
		{"exclude a range", "1-5 ^2-4", 5, []int{1, 5}, ""},
		{"exclude only means everything except that", "^2", 5, []int{1, 3, 4, 5}, ""},
		{"exclude-only range means everything except that range", "^2-4", 5, []int{1, 5}, ""},
		{"excluding everything leaves nothing, with no error", "^1-5", 5, nil, ""},
		{"empty input selects nothing", "  ", 5, nil, ""},
		{"word", "abc", 5, nil, "'abc' is not a valid ID or range."},
		{"one bad token rejects everything", "1 2x", 5, nil, "'2x' is not a valid ID or range."},
		{"negative number", "-1", 5, nil, "'-1' is not a valid ID or range."},
		{"open-ended range", "1-", 5, nil, "'1-' is not a valid ID or range."},
		{"range too wide to expand", "1-2000000", 5, nil, "'1-2000000' is not a valid ID or range."},
		{"out of range IDs are all reported", "7 0 2", 5, nil, "ID(s) 0, 7 are out of range (1-5)."},
		{"out of range exclude", "1 ^9", 5, nil, "ID(s) 9 are out of range (1-5)."},
		{"exclude-only out of range is still rejected", "^9", 5, nil, "ID(s) 9 are out of range (1-5)."},
		{"out of range ID reported once", "7 ^7", 5, nil, "ID(s) 7 are out of range (1-5)."},
		{
			"long list of out of range IDs is shortened", "30-60", 5, nil,
			"ID(s) 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46, 47, 48, 49, ... (11 more) are out of range (1-5).",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := ResolveSelection(tc.input, tc.limit)
			if !slices.Equal(got, tc.want) || reason != tc.wantReason {
				t.Errorf("ResolveSelection(%q, %d) = %v, %q; want %v, %q", tc.input, tc.limit, got, reason, tc.want, tc.wantReason)
			}
		})
	}
}
