package commands

import (
	"slices"
	"testing"
)

func TestNormalizedBranchName(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"already valid", "feature/login", "feature/login"},
		{"spaces become hyphens", "fix broken thing", "fix-broken-thing"},
		{"a run of whitespace becomes one hyphen", "fix \t\n broken", "fix-broken"},
		{"whitespace at the ends is trimmed", "  ticket 42\r\n", "ticket-42"},
		{"only whitespace", " \t ", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizedBranchName(tt.raw); got != tt.want {
				t.Errorf("normalizedBranchName(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

func TestOnlyOnBranchArgs(t *testing.T) {
	want := []string{"refs/heads/feature/x", "--not", "--exclude=feature/x", "--branches", "--remotes", "--tags"}
	if got := onlyOnBranchArgs("feature/x"); !slices.Equal(got, want) {
		t.Errorf("onlyOnBranchArgs(%q) = %q, want %q", "feature/x", got, want)
	}
}
