package git

import (
	"reflect"
	"slices"
	"testing"
)

func TestParseGitRemotes(t *testing.T) {
	raw := "origin\thttps://example.com/r.git (fetch)\r\n" +
		"origin\thttps://example.com/r.git (push)\r\n" +
		"upstream\tgit@host:u/r.git (fetch) [blob:none]\n" + // a partial clone adds its filter
		"upstream\tgit@host:u/r-push.git (push)\n" +
		"\n"
	want := []RemoteInfo{
		{Name: "origin", FetchURL: "https://example.com/r.git", PushURL: "https://example.com/r.git"},
		{Name: "upstream", FetchURL: "git@host:u/r.git", PushURL: "git@host:u/r-push.git"},
	}
	got := parseGitRemotes(raw)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseGitRemotes() =\n%+v\nwant\n%+v", got, want)
	}
	if names := RemoteNames(got); !slices.Equal(names, []string{"origin", "upstream"}) {
		t.Errorf("RemoteNames() = %v", names)
	}
	if got := parseGitRemotes(""); got != nil {
		t.Errorf("parseGitRemotes(\"\") = %+v, want nil", got)
	}
}

func TestPickDefaultRemote(t *testing.T) {
	tests := []struct {
		name    string
		remotes []string
		want    string
	}{
		{"none", nil, "origin"},
		{"only one", []string{"upstream"}, "upstream"},
		{"origin among several, any case", []string{"fork", "Origin"}, "Origin"},
		{"several, none called origin", []string{"fork", "upstream"}, "origin"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var remotes []RemoteInfo
			for _, name := range tc.remotes {
				remotes = append(remotes, RemoteInfo{Name: name})
			}
			if got := PickDefaultRemote(remotes); got != tc.want {
				t.Errorf("PickDefaultRemote(%v) = %q, want %q", tc.remotes, got, tc.want)
			}
		})
	}
}
