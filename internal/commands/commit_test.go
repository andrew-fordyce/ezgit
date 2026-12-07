package commands

import "testing"

func TestSplitEditor(t *testing.T) {
	tests := []struct {
		name     string
		spec     string
		wantName string
		wantRest string
	}{
		{"program only", "vim", "vim", ""},
		{"program and option", "nano -w", "nano", "-w"},
		{"several options", "code --wait --new-window", "code", "--wait --new-window"},
		{"surrounding spaces", "  vim  ", "vim", ""},
		{
			"quoted path with options",
			`"C:\Program Files\Notepad++\notepad++.exe" -multiInst -nosession`,
			`C:\Program Files\Notepad++\notepad++.exe`, "-multiInst -nosession",
		},
		{
			"quoted path only",
			`"C:\Program Files\Microsoft VS Code\Code.exe"`,
			`C:\Program Files\Microsoft VS Code\Code.exe`, "",
		},
		{"empty", "", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			name, rest := splitEditor(tc.spec)
			if name != tc.wantName || rest != tc.wantRest {
				t.Errorf("splitEditor(%q) = %q, %q, want %q, %q", tc.spec, name, rest, tc.wantName, tc.wantRest)
			}
		})
	}
}

func TestQuoteForDisplay(t *testing.T) {
	tests := []struct {
		name string
		arg  string
		want string
	}{
		{"plain", "--amend", "--amend"},
		{"message with spaces", "Fix the login page", `"Fix the login page"`},
		{"multi-line message", "Subject\n\nBody", "\"Subject\n\nBody\""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := quoteForDisplay(tc.arg); got != tc.want {
				t.Errorf("quoteForDisplay(%q) = %q, want %q", tc.arg, got, tc.want)
			}
		})
	}
}
