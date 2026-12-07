package commands

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestReflogArgs(t *testing.T) {
	want := []string{"log", "-g", "--no-color", "--date=unix", "--format=%H%x00%gd%x00%gs%x00%s", "-n", "5", "feature/login", "--"}
	if got := reflogArgs("feature/login", 5); !slices.Equal(got, want) {
		t.Errorf("reflogArgs(%q, %d) = %q, want %q", "feature/login", 5, got, want)
	}
}

func TestParseReflog(t *testing.T) {
	const (
		first = "f0a738bdef468dc2872670338b86ec1fc3c1e492"
		fix   = "d76677087015e4e46e522d110a25d8a0cfede750"
	)
	// real output of reflogArgs("HEAD", 30) after a first commit, a second commit, and
	// `git reset --hard HEAD~1`
	const headLog = first + "\x00HEAD@{1700000300}\x00reset: moving to HEAD~1\x00first\n" +
		fix + "\x00HEAD@{1700000240}\x00commit: fix: typo in a: b\x00fix: typo in a: b\n" +
		first + "\x00HEAD@{1700000180}\x00commit (initial): first\x00first\n"
	headEntries := []reflogEntry{
		{hash: first, selector: "HEAD@{0}", when: time.Unix(1700000300, 0), action: "reset", detail: "moving to HEAD~1", subject: "first"},
		{hash: fix, selector: "HEAD@{1}", when: time.Unix(1700000240, 0), action: "commit", detail: "fix: typo in a: b", subject: "fix: typo in a: b"},
		{hash: first, selector: "HEAD@{2}", when: time.Unix(1700000180, 0), action: "commit (initial)", detail: "first", subject: "first"},
	}
	tests := []struct {
		name string
		raw  string
		ref  string
		want []reflogEntry
	}{
		{"HEAD reflog", headLog, "HEAD", headEntries},
		{"branch reflog", first + "\x00main@{1700000300}\x00reset: moving to HEAD~1\x00first\n", "main", []reflogEntry{
			{hash: first, selector: "main@{0}", when: time.Unix(1700000300, 0), action: "reset", detail: "moving to HEAD~1", subject: "first"},
		}},
		{"message without a colon", first + "\x00origin/main@{1700000400}\x00update by push\x00first\n", "origin/main", []reflogEntry{
			{hash: first, selector: "origin/main@{0}", when: time.Unix(1700000400, 0), action: "update by push", subject: "first"},
		}},
		{"Windows line endings", strings.ReplaceAll(headLog, "\n", "\r\n"), "HEAD", headEntries},
		{"incomplete line is skipped", headLog + first + "\x00HEAD@{1700000120}\n", "HEAD", headEntries},
		{"empty reflog", "", "HEAD", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseReflog(tt.raw, tt.ref)
			if len(got) != len(tt.want) {
				t.Fatalf("parseReflog(%q, %q) = %+v, want %+v", tt.raw, tt.ref, got, tt.want)
			}
			for i, w := range tt.want {
				g := got[i]
				if g.hash != w.hash || g.selector != w.selector || !g.when.Equal(w.when) ||
					g.action != w.action || g.detail != w.detail || g.subject != w.subject {
					t.Errorf("parseReflog(%q, %q)[%d] = %+v, want %+v", tt.raw, tt.ref, i, g, w)
				}
			}
		})
	}
}

func TestReflogEntryDescribe(t *testing.T) {
	// actions and details as parseReflog splits real reflog messages
	tests := []struct {
		name   string
		action string
		detail string
		want   string
	}{
		{"commit", "commit", "second", "Committed"},
		{"first commit", "commit (initial)", "first", "Made the first commit"},
		{"amend", "commit (amend)", "second, amended", "Amended (replaced) the last commit"},
		{"merge commit", "commit (merge)", "Merge branch 'clash'", "Committed a merge"},
		{"switch", "checkout", "moving from main to feature", "Switched from main to feature"},
		{
			"switch with a long from branch keeps the destination visible", "checkout",
			"moving from feature/a-really-quite-long-branch-name-for-testing to main",
			"Switched from feature/a-really-qui... to main",
		},
		{"reset", "reset", "moving to HEAD~1", "Reset to HEAD~1"},
		{"merge", "merge feature", "Merge made by the 'ort' strategy.", "Merged feature"},
		{"pull", "pull -q --no-rebase", "Fast-forward", "Pulled"},
		{"rebase start", "rebase (start)", "checkout main", "Started a rebase"},
		{"rebase step", "rebase (pick)", "more feature work", "Rebase replayed a commit"},
		{"rebase finish", "rebase (finish)", "returning to refs/heads/feature", "Finished a rebase"},
		{"rebase abort", "rebase (abort)", "returning to refs/heads/clash", "Cancelled a rebase"},
		{"cherry-pick", "cherry-pick", "feature work", "Cherry-picked a commit"},
		{"revert", "revert", `Revert "feature work"`, "Reverted a commit"},
		{"new branch", "branch", "Created from main", "Created the branch"},
		{"clone", "clone", "from https://example.com/team/repo.git", "Cloned the repository"},
		{"unknown action without detail", "update by push", "", "update by push"},
		{"unknown action", "Branch", "renamed refs/heads/main to refs/heads/trunk", "Branch: renamed refs/heads/main to refs/heads/trunk"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := reflogEntry{action: tt.action, detail: tt.detail}
			if got := e.describe(); got != tt.want {
				t.Errorf("describe() of %q: %q = %q, want %q", tt.action, tt.detail, got, tt.want)
			}
		})
	}
}

// TestCheckoutDescription checks that a switch message never gets cut off before "to <branch>":
// that part is what tells you where you actually ended up.
func TestCheckoutDescription(t *testing.T) {
	tests := []struct {
		name     string
		from, to string
		want     string
	}{
		{"short names fit as-is", "main", "feature", "Switched from main to feature"},
		{
			"a long from branch is truncated, the destination stays whole",
			"feature/a-really-quite-long-branch-name-for-testing", "main",
			"Switched from feature/a-really-qui... to main",
		},
		{
			"a from and to both long still keep as much of the destination as fits",
			"main", "a-really-extremely-ridiculously-long-destination-branch-name",
			"Switched from main to a-really-extremely-r...",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := checkoutDescription(tt. from, tt.to)
			if got := checkoutDescription(tt.from, tt.to); got != tt.want {
				t.Errorf("checkoutDescription(%q, %q) = %q, want %q", tt.from, tt.to, got, tt.want)
			}
			if n := len([]rune(got)); n > reflogWhatHappenedWidth {
				t.Errorf("checkoutDescription(%q, %q) is %d runes, want at most %d", tt.from, tt.to, n, reflogWhatHappenedWidth)
			}
		})
	}
}
