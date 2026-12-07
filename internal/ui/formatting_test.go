package ui

import (
	"runtime"
	"testing"
	"time"
)

func TestDescribe(t *testing.T) {
	tests := []struct {
		name      string
		code      string
		wantLabel string
		wantColor string
	}{
		{"staged", "M ", "Staged", "Green"},
		{"untracked", "??", "Untracked", "Green"},
		{"changed but not staged", " M", "Modified", "Yellow"},
		{"staged then changed again", "MM", "Modified*", "Yellow"},
		{"added then changed again", "AM", "Added*", "Yellow"},
		{"deleted and staged", "D ", "Deleted", "Red"},
		{"deleted but not staged", " D", "Deleted", "Red"},
		{"added then deleted", "AD", "Deleted", "Red"},
		{"both changed", "UU", "CONFLICT", "Magenta"},
		{"deleted by them", "UD", "CONFLICT", "Magenta"},
		{"ignored", "!!", "Ignored", "Gray"},
		{"unrecognised", "XY", "Changed", "Gray"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			label, color := Describe(tc.code)
			if label != tc.wantLabel || color != tc.wantColor {
				t.Errorf("Describe(%q) = %q, %q; want %q, %q", tc.code, label, color, tc.wantLabel, tc.wantColor)
			}
		})
	}
}

func TestElapsed(t *testing.T) {
	tests := []struct {
		ago  time.Duration
		want string
	}{
		{30 * time.Second, "just now"},
		{90 * time.Second, "1 minute(s) ago"},
		{59 * time.Minute, "59 minute(s) ago"},
		{2 * time.Hour, "2 hour(s) ago"},
		{23 * time.Hour, "23 hour(s) ago"},
		{25 * time.Hour, "1 day(s) ago"},
		{72 * time.Hour, "3 day(s) ago"},
	}
	for _, tc := range tests {
		t.Run(tc.ago.String(), func(t *testing.T) {
			if got := Elapsed(time.Now().Add(-tc.ago)); got != tc.want {
				t.Errorf("Elapsed(now - %v) = %q, want %q", tc.ago, got, tc.want)
			}
		})
	}
}

func TestNorm(t *testing.T) {
	onWindows := runtime.GOOS == "windows"
	tests := []struct {
		name        string
		path        string
		want        string
		wantWindows string
	}{
		{"trailing slash removed", "src/ui/", "src/ui", "src/ui"},
		{"case kept except on Windows", "Src/Main.go", "Src/Main.go", "src/main.go"},
		{"backslashes are separators only on Windows", `Src\UI\`, `Src\UI\`, "src/ui"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			want := tc.want
			if onWindows {
				want = tc.wantWindows
			}
			if got := Norm(tc.path); got != want {
				t.Errorf("Norm(%q) = %q, want %q", tc.path, got, want)
			}
		})
	}
}
