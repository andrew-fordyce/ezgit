package ui

import (
	"io"
	"os"
	"testing"
)

// captureStdout runs f and returns everything it printed.
func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = original }()

	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	w.Close()
	out := <-done
	r.Close()
	return out
}

// setUseColor sets UseColor for one test and restores it afterwards.
func setUseColor(t *testing.T, on bool) {
	t.Helper()
	original := UseColor
	UseColor = on
	t.Cleanup(func() { UseColor = original })
}

func TestPaint(t *testing.T) {
	tests := []struct {
		name     string
		useColor bool
		color    string
		want     string
	}{
		{"colour off", false, "Red", "hi"},
		{"known colour", true, "Red", "\x1b[91mhi\x1b[0m"},
		{"unknown colour", true, "Purple", "hi"},
		{"default colour", true, "", "hi"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setUseColor(t, tc.useColor)
			if got := Paint(tc.color, "hi"); got != tc.want {
				t.Errorf("Paint(%q, \"hi\") = %q, want %q", tc.color, got, tc.want)
			}
		})
	}
}

func TestPad(t *testing.T) {
	tests := []struct {
		name  string
		s     string
		width int
		want  string
	}{
		{"shorter is padded", "ab", 5, "ab   "},
		{"exact width is unchanged", "abcde", 5, "abcde"},
		{"longer is not cut", "abcdef", 5, "abcdef"},
		{"counts characters, not bytes", "é", 3, "é  "},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Pad(tc.s, tc.width); got != tc.want {
				t.Errorf("Pad(%q, %d) = %q, want %q", tc.s, tc.width, got, tc.want)
			}
		})
	}
}

func TestDisplayCommand(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "plain arguments are not quoted",
			args: []string{"rebase", "--continue"},
			want: "git rebase --continue",
		},
		{
			name: "argument with a space is quoted",
			args: []string{"commit", "-m", "Fix typo"},
			want: "git commit -m 'Fix typo'",
		},
		{
			name: "quote inside a quoted argument is doubled",
			args: []string{"commit", "-m", "Don't panic"},
			want: "git commit -m 'Don''t panic'",
		},
		{
			name: "argument with a newline is quoted",
			args: []string{"commit", "-m", "Title\n\nBody"},
			want: "git commit -m 'Title\n\nBody'",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := DisplayCommand(tc.args); got != tc.want {
				t.Errorf("DisplayCommand(%q) = %q, want %q", tc.args, got, tc.want)
			}
		})
	}
}
