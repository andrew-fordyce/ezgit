package commands

import (
	"slices"
	"testing"
)

func TestTagRequestArgs(t *testing.T) {
	tests := []struct {
		name string
		req  tagRequest
		want []string
	}{
		{"lightweight, on the current commit", tagRequest{name: "v1.0"}, []string{"tag", "--", "v1.0"}},
		{
			"lightweight, on another commit",
			tagRequest{name: "v1.0", commit: "1a2b3c4"},
			[]string{"tag", "--", "v1.0", "1a2b3c4"},
		},
		{
			"annotated, on the current commit",
			tagRequest{name: "v1.0", message: "First release"},
			[]string{"tag", "-a", "-m", "First release", "--", "v1.0"},
		},
		{
			"annotated, on another commit",
			tagRequest{name: "v1.0", commit: "1a2b3c4", message: "First release"},
			[]string{"tag", "-a", "-m", "First release", "--", "v1.0", "1a2b3c4"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.req.args(); !slices.Equal(got, tt.want) {
				t.Errorf("args() = %q, want %q", got, tt.want)
			}
		})
	}
}
