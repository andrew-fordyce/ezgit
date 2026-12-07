package commands

import (
	"ezgit/internal/git"
	"slices"
	"strings"
	"testing"
)

func TestRemoteAddRequestArgs(t *testing.T) {
	req := remoteAddRequest{name: "origin", url: "https://github.com/you/project.git"}
	want := []string{"remote", "add", "--", "origin", "https://github.com/you/project.git"}
	if got := req.args(); !slices.Equal(got, want) {
		t.Errorf("args() = %q, want %q", got, want)
	}
}

func TestFindRemote(t *testing.T) {
	remotes := []git.RemoteInfo{
		{Name: "origin", FetchURL: "https://example.com/r.git", PushURL: "https://example.com/r.git"},
		{Name: "upstream", FetchURL: "git@example.com:u/r.git", PushURL: "git@example.com:u/r.git"},
	}
	tests := []struct {
		name      string
		remotes   []git.RemoteInfo
		find      string
		want      git.RemoteInfo
		wantFound bool
	}{
		{"a configured remote", remotes, "upstream", remotes[1], true},
		{"names are case-sensitive, as in Git", remotes, "Origin", git.RemoteInfo{}, false},
		{"a remote that isn't configured", remotes, "fork", git.RemoteInfo{}, false},
		{"no remotes", nil, "origin", git.RemoteInfo{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found := findRemote(tt.remotes, tt.find)
			if got != tt.want || found != tt.wantFound {
				t.Errorf("findRemote(%q) = %+v, %v; want %+v, %v", tt.find, got, found, tt.want, tt.wantFound)
			}
		})
	}
}

func TestParseWouldPrune(t *testing.T) {
	// Real `git remote prune --dry-run -- origin` output (Git 2.56) after two branches were deleted
	// on the server. The last line warns that origin/HEAD pointed at one of them.
	out := "Pruning origin\n" +
		"URL: ../server.git\n" +
		" * [would prune] origin/feature/gone-two\n" +
		" * [would prune] origin/gone-one\n" +
		" refs/remotes/origin/HEAD will become dangling after refs/remotes/origin/gone-one is deleted\n"
	stale := []string{"origin/feature/gone-two", "origin/gone-one"}
	tests := []struct {
		name string
		raw  string
		want []string
	}{
		{"stale branches", out, stale},
		{"Windows line endings", strings.ReplaceAll(out, "\n", "\r\n"), stale},
		{"nothing to prune prints nothing", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseWouldPrune(tt.raw); !slices.Equal(got, tt.want) {
				t.Errorf("parseWouldPrune() = %q, want %q", got, tt.want)
			}
		})
	}
}
