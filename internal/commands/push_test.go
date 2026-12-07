package commands

import (
	"slices"
	"testing"
)

func TestPushRequestArgs(t *testing.T) {
	tests := []struct {
		name string
		p    pushRequest
		want []string
	}{
		{
			name: "current branch to a remote",
			p:    pushRequest{remote: "origin", refspecs: []string{"HEAD"}},
			want: []string{"push", "origin", "HEAD"},
		},
		{
			name: "new branch sets its upstream",
			p:    pushRequest{remote: "origin", refspecs: []string{"HEAD"}, setUpstream: true},
			want: []string{"push", "-u", "origin", "HEAD"},
		},
		{
			name: "options come before the remote",
			p: pushRequest{
				remote:         "upstream",
				refspecs:       []string{"HEAD"},
				setUpstream:    true,
				forceWithLease: true,
				tags:           true,
				quiet:          true,
			},
			want: []string{"push", "-u", "--force-with-lease", "--tags", "--quiet", "upstream", "HEAD"},
		},
		{
			// `git push HEAD` would take HEAD for a remote's name
			name: "refspecs are left out without a remote",
			p:    pushRequest{refspecs: []string{"HEAD"}, tags: true},
			want: []string{"push", "--tags"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.p.args(); !slices.Equal(got, tt.want) {
				t.Errorf("%+v.args() = %q, want %q", tt.p, got, tt.want)
			}
		})
	}
}
