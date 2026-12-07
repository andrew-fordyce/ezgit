package git

import (
	"slices"
	"testing"
)

func TestNonEmptyLines(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{"a\r\n\r\n  \nb\n", []string{"a", "b"}},
		{"  indented\n", []string{"  indented"}},
		{"", nil},
	}
	for _, tc := range tests {
		if got := NonEmptyLines(tc.in); !slices.Equal(got, tc.want) {
			t.Errorf("NonEmptyLines(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
