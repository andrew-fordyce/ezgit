package commands

import (
	"slices"
	"testing"
	"time"
)

func TestPsWildcard(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		branch  string
		want    bool
	}{
		{"plain text matches the whole name", "main", "main", true},
		{"no wildcards are implied", "feat", "feature", false},
		{"case is ignored", "Feature/LOGIN", "feature/login", true},
		{"* matches anything, slashes included", "feature/*", "feature/ui/login", true},
		{"* can match nothing", "fix*", "fix", true},
		{"? matches one character", "v?", "v1", true},
		{"? doesn't match two characters", "v?", "v10", false},
		{"? doesn't match nothing", "v?", "v", false},
		{"? matches one accented character", "caf?", "café", true},
		{"a set", "[abc]-fix", "b-fix", true},
		{"a character not in the set", "[abc]-fix", "d-fix", false},
		{"a range", "v[1-3]", "v2", true},
		{"a range ignores case", "[A-C]*", "beta", true},
		{"[! negates a set", "[!ab]*", "cut", true},
		{"a negated set excludes its characters", "[!ab]*", "about", false},
		{"a negated set ignores case", "[!ab]*", "About", false},
		{"an unclosed [ is literal", "fix[1", "fix[1", true},
		{"an empty set is literal, not an invalid regex", "fix[]1", "fix[]1", true},
		{"a fully negated (empty) set is literal", "fix[!]1", "fix[!]1", true},
		{"literal non-ASCII characters in the pattern", "café", "café", true},
		{"non-ASCII with a wildcard", "caf*", "café", true},
		{"a dot isn't any character", "v1.0", "v1x0", false},
		{"+ isn't a repeat", "a+b", "aab", false},
		{"| isn't alternation", "a|b", "a", false},
		{"parentheses aren't a group", "(fix)", "fix", false},
		{"regexp symbols match themselves", `^(a+b)|${c}.d\e]`, `^(a+b)|${c}.d\e]`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := psWildcard(tt.pattern).MatchString(tt.branch); got != tt.want {
				t.Errorf("psWildcard(%q).MatchString(%q) = %v, want %v", tt.pattern, tt.branch, got, tt.want)
			}
		})
	}
}

func TestMatchesFilter(t *testing.T) {
	tests := []struct {
		name   string
		branch string
		filter string
		want   bool
	}{
		{"no filter matches everything", "main", "", true},
		{"a blank filter matches everything", "main", "  ", true},
		{"text matches anywhere in the name", "feature/TAXI-2917-login", "2917", true},
		{"text ignores case", "feature/TAXI-2917-login", "taxi", true},
		{"text that isn't in the name", "feature/login", "taxi", false},
		{"a set without * or ? still matches anywhere", "fix-b2", "[ab]2", true},
		{"a wildcard filter", "feature/login", "feature/*", true},
		{"* makes the filter match the whole name", "feature/login", "login*", false},
		{"? makes the filter match the whole name", "v10", "v?", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := matchesFilter(tt.branch, tt.filter); got != tt.want {
				t.Errorf("matchesFilter(%q, %q) = %v, want %v", tt.branch, tt.filter, got, tt.want)
			}
		})
	}
}

func TestArrange(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	branches := []branchRef{
		{"old", day(1), "Local"},
		{"tie-first", day(5), "Local"},
		{"newest", day(9), "Remote"},
		{"tie-second", day(5), "Remote"},
	}
	all := []string{"newest", "tie-first", "tie-second", "old"}
	tests := []struct {
		name      string
		searching bool
		limit     int
		want      []string
	}{
		{"newest first, ties keep their order", false, 4, all},
		{"listing keeps only the newest", false, 2, []string{"newest", "tie-first"}},
		{"searching shows every match", true, 2, all},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			arranged, latest := arrange(branches, tt.searching, tt.limit)
			var got []string
			for _, b := range arranged {
				got = append(got, b.name)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("arrange(searching %v, limit %d) = %q, want %q", tt.searching, tt.limit, got, tt.want)
			}
			if !latest.Equal(day(9)) {
				t.Errorf("arrange(searching %v, limit %d) latest = %v, want %v", tt.searching, tt.limit, latest, day(9))
			}
		})
	}
}

func TestFirstWithDate(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	branches := []branchRef{
		{"a", day(5), "Local"},
		{"b", day(9), "Local"},
		{"c", day(9), "Remote"},
	}
	tests := []struct {
		name     string
		branches []branchRef
		latest   time.Time
		want     int
	}{
		{"first branch with that date", branches, day(9), 1},
		{"no branch with that date", branches, day(1), 0},
		{"no branches", nil, day(9), 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := firstWithDate(tt.branches, tt.latest); got != tt.want {
				t.Errorf("firstWithDate(%v) = %d, want %d", tt.latest, got, tt.want)
			}
		})
	}
}

func TestStripRemote(t *testing.T) {
	tests := []struct {
		name   string
		branch string
		remote string
		want   string
	}{
		{"remote branch", "origin/feature/x", "origin", "feature/x"},
		{"remote name in another case", "Origin/main", "origin", "main"},
		{"another remote's branch", "upstream/main", "origin", "upstream/main"},
		{"name that only starts with the remote's name", "originals/main", "origin", "originals/main"},
		{"local branch", "main", "origin", "main"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := stripRemote(tt.branch, tt.remote); got != tt.want {
				t.Errorf("stripRemote(%q, %q) = %q, want %q", tt.branch, tt.remote, got, tt.want)
			}
		})
	}
}

func TestAddNewRemoteBranches(t *testing.T) {
	tests := []struct {
		name       string
		branches   []branchRef
		remoteRefs []branchRef
		remote     string
		want       []string // names, in order
	}{
		{
			"a genuinely new remote branch is added",
			[]branchRef{{name: "main"}},
			[]branchRef{{name: "origin/feature"}},
			"origin",
			[]string{"main", "origin/feature"},
		},
		{
			"a remote branch already shown locally is skipped",
			[]branchRef{{name: "feature"}},
			[]branchRef{{name: "origin/feature"}},
			"origin",
			[]string{"feature"},
		},
		{
			"branch names are case-sensitive, so a differently-cased remote branch is kept",
			[]branchRef{{name: "Fix"}},
			[]branchRef{{name: "origin/fix"}},
			"origin",
			[]string{"Fix", "origin/fix"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := addNewRemoteBranches(tt.branches, tt.remoteRefs, tt.remote)
			names := make([]string, len(got))
			for i, b := range got {
				names[i] = b.name
			}
			if !slices.Equal(names, tt.want) {
				t.Errorf("addNewRemoteBranches() names = %q, want %q", names, tt.want)
			}
		})
	}
}

func TestQuoteName(t *testing.T) {
	tests := []struct {
		name   string
		branch string
		want   string
	}{
		{"plain name", "feature/x", "'feature/x'"},
		{"every single quote is doubled", "a'b'c", "'a''b''c'"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := quoteName(tt.branch); got != tt.want {
				t.Errorf("quoteName(%q) = %q, want %q", tt.branch, got, tt.want)
			}
		})
	}
}
