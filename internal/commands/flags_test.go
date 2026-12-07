package commands

import (
	"io"
	"slices"
	"strings"
	"testing"
)

func TestFlagsForUsage(t *testing.T) {
	// flags are listed in name order, single-letter ones with one dash
	optionLines := "options:\n" +
		"  -b                 branch to check out\n" +
		"  --bare             make a bare repository\n" +
		"  --no-tip           hide the explanatory tip\n"
	tests := []struct {
		name      string
		command   string
		usageArgs []string
		want      string
	}{
		{"no usage arguments", "init", nil, "usage: ezgit init [options]\n\n" + optionLines},
		{
			"usage arguments", "clone", []string{"[url]", "[folder]"},
			"usage: ezgit clone [url] [folder] [options]\n\n" + optionLines,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fs, _ := flagsFor(tc.command, tc.usageArgs...)
			fs.String("b", "", "branch to check out")
			fs.Bool("bare", false, "make a bare repository")
			var out strings.Builder
			fs.SetOutput(&out)
			fs.Usage()
			if got := out.String(); got != tc.want {
				t.Errorf("usage of flagsFor(%q, %q) =\n%s\nwant\n%s", tc.command, tc.usageArgs, got, tc.want)
			}
		})
	}
}

func TestFlagsForNoTip(t *testing.T) {
	tests := []struct {
		name string
		env  string
		args []string
		want bool
	}{
		{"tips shown by default", "", nil, false},
		{"hidden by the flag", "", []string{"--no-tip"}, true},
		{"hidden by the environment", "1", nil, true},
		{"the flag overrides the environment", "1", []string{"--no-tip=false"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("NONSENSE_NO_TIPS", tc.env)
			fs, o := flagsFor("status")
			fs.SetOutput(io.Discard)
			if _, ok := parseFlags(fs, tc.args); !ok {
				t.Fatalf("parseFlags(%q) failed", tc.args)
			}
			if o.noTip != tc.want {
				t.Errorf("NONSENSE_NO_TIPS=%q, args %q: noTip = %v, want %v", tc.env, tc.args, o.noTip, tc.want)
			}
		})
	}
}

func TestParseFlags(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantOK   bool
	}{
		{"no arguments", nil, 0, true},
		{"known flag", []string{"--no-tip"}, 0, true},
		{"help", []string{"-h"}, 0, false},
		{"long help", []string{"--help"}, 0, false},
		{"unknown flag", []string{"--bogus"}, 2, false},
		{"unexpected argument", []string{"extra"}, 2, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fs, _ := flagsFor("status")
			fs.SetOutput(io.Discard)
			code, ok := parseFlags(fs, tc.args)
			if code != tc.wantCode || ok != tc.wantOK {
				t.Errorf("parseFlags(%q) = %d, %v, want %d, %v", tc.args, code, ok, tc.wantCode, tc.wantOK)
			}
		})
	}
}

func TestParseFlagsPos(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		maxPos   int
		wantPos  []string
		wantCode int
		wantOK   bool
	}{
		{"no arguments", nil, 1, nil, 0, true},
		{"flag then positionals", []string{"--no-tip", "a", "b"}, 2, []string{"a", "b"}, 0, true},
		{"fewer positionals than allowed", []string{"a"}, 2, []string{"a"}, 0, true},
		{"too many positionals", []string{"a", "b"}, 1, nil, 2, false},
		{"positional when none allowed", []string{"a"}, 0, nil, 2, false},
		{"help", []string{"-h"}, 1, nil, 0, false},
		{"unknown flag", []string{"--bogus", "a"}, 1, nil, 2, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fs, _ := flagsFor("switch", "[filter]")
			fs.SetOutput(io.Discard)
			pos, code, ok := parseFlagsPos(fs, tc.args, tc.maxPos)
			if !slices.Equal(pos, tc.wantPos) || code != tc.wantCode || ok != tc.wantOK {
				t.Errorf("parseFlagsPos(%q, %d) = %q, %d, %v, want %q, %d, %v",
					tc.args, tc.maxPos, pos, code, ok, tc.wantPos, tc.wantCode, tc.wantOK)
			}
		})
	}
}

func TestQuoteArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"plain arguments", []string{"log", "--oneline", "-n", "5"}, "log --oneline -n 5"},
		{"argument with a space", []string{"init", "my project"}, "init 'my project'"},
		{"single quote inside quotes is doubled", []string{"add", "Bob's files"}, "add 'Bob''s files'"},
		{"tab and newline", []string{"a\tb", "c\nd"}, "'a\tb' 'c\nd'"},
		{"no arguments", nil, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := quoteArgs(tc.args); got != tc.want {
				t.Errorf("quoteArgs(%q) = %q, want %q", tc.args, got, tc.want)
			}
		})
	}
}

func TestExpandAllSelection(t *testing.T) {
	tests := []struct {
		name  string
		input string
		limit int
		want  string
	}{
		{"a selects everything", "a", 5, "1-5"},
		{"any case and spacing", " A ", 12, "1-12"},
		{"other selections unchanged", "1-3 ^2", 5, "1-3 ^2"},
		{"only the single letter", "all", 5, "all"},
		{"empty", "", 5, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := expandAllSelection(tc.input, tc.limit); got != tc.want {
				t.Errorf("expandAllSelection(%q, %d) = %q, want %q", tc.input, tc.limit, got, tc.want)
			}
		})
	}
}
