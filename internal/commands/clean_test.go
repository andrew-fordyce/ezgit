package commands

import "testing"

func TestCleanCommand(t *testing.T) {
	tests := []struct {
		name string
		root string
		arg  string
		want string
	}{
		{"plain path", "/home/ann/repo", "-nd", "git -C '/home/ann/repo' clean -nd"},
		{"path with spaces", `C:\My Repos\app`, "-fd", `git -C 'C:\My Repos\app' clean -fd`},
		{"single quote is doubled", `C:\Users\O'Brien\repo`, "-ndx", `git -C 'C:\Users\O''Brien\repo' clean -ndx`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := cleanCommand(tc.root, tc.arg); got != tc.want {
				t.Errorf("cleanCommand(%q, %q) = %q, want %q", tc.root, tc.arg, got, tc.want)
			}
		})
	}
}
