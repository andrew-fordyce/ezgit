package ui

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestShowConflicts(t *testing.T) {
	setUseColor(t, false)
	advice := ConflictAdvice{
		Paths:         []string{"src/app.go"},
		Headline:      "The rebase stopped on a conflict.",
		IncomingLabel: "abc1234 (Fix typo)",
		ContinueLead:  "Then continue:",
		ContinueHint:  "ezgit rebase --continue",
		AbortLead:     "Or cancel:",
		AbortHint:     "ezgit rebase --abort",
	}
	full := advice
	full.Progress = "Step 2 of 3"
	full.ContinueNote = "Git may open an editor."
	full.SkipLead = "Or skip this commit:"
	full.SkipHint = "ezgit rebase --skip"

	optional := []string{"Step 2 of 3", "Git may open an editor.", "Or skip this commit:", "ezgit rebase --skip"}
	always := []string{
		"The rebase stopped on a conflict.",
		" - " + filepath.FromSlash("src/app.go"),
		">>>>>>> abc1234 (Fix typo)",
		"ezgit rebase --continue",
		"ezgit rebase --abort",
	}

	t.Run("optional sections shown when set", func(t *testing.T) {
		out := captureStdout(t, func() { ShowConflicts(full) })
		for _, s := range append(always, optional...) {
			if !strings.Contains(out, s) {
				t.Errorf("ShowConflicts() output is missing %q", s)
			}
		}
	})
	t.Run("optional sections left out when empty", func(t *testing.T) {
		out := captureStdout(t, func() { ShowConflicts(advice) })
		for _, s := range always {
			if !strings.Contains(out, s) {
				t.Errorf("ShowConflicts() output is missing %q", s)
			}
		}
		for _, s := range optional {
			if strings.Contains(out, s) {
				t.Errorf("ShowConflicts() output has %q, which wasn't set", s)
			}
		}
	})
}
