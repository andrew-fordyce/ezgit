package ui

import (
	"fmt"
	"strings"
	"flag"
	"errors"
	"os"
	"ezgit/internal/git"
	
)

// ---------- commands ----------

// options are the settings every command shares.
type options struct{ noTip bool }

// flagsFor starts a flag set for a command. Every command understands --no-tip; a command adds its
// own flags to the returned set before calling parseFlags.
func flagsFor(name string, usageArgs ...string) (*flag.FlagSet, *options) {
	o := &options{noTip: os.Getenv("NONSENSE_NO_TIPS") != ""}
	commandName := "ezgit " + name
	if len(usageArgs) > 0 {
		commandName += " " + strings.Join(usageArgs, " ")
	}
	fs := flag.NewFlagSet(commandName, flag.ContinueOnError)
	fs.BoolVar(&o.noTip, "no-tip", o.noTip, "hide the explanatory tip")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "usage: %s [options]\n\noptions:\n", fs.Name())
		fs.VisitAll(func(f *flag.Flag) {
			flagText := "--" + f.Name
			if len(f.Name) == 1 {
				flagText = "-" + f.Name
			}
			fmt.Fprintf(fs.Output(), "  %-18s %s\n", flagText, f.Usage)
		})
	}
	return fs, o
}

// parseFlags parses a command's arguments. ok is false when the program should stop now with the
// returned exit code (the person asked for --help, or typed something we don't understand).
func parseFlags(fs *flag.FlagSet, args []string) (code int, ok bool) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0, false
		}
		return 2, false
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "%s: unexpected argument %q\n", fs.Name(), fs.Arg(0))
		return 2, false
	}
	return 0, true
}

// parseFlagsPos parses flags plus up to max positional arguments.
func parseFlagsPos(fs *flag.FlagSet, args []string, max int) (pos []string, code int, ok bool) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, 0, false
		}
		return nil, 2, false
	}
	if fs.NArg() > max {
		fmt.Fprintf(os.Stderr, "%s: unexpected argument %q\n", fs.Name(), fs.Arg(max))
		return nil, 2, false
	}
	pos = append(pos, fs.Args()...)
	return pos, 0, true
}

// showTip prints an explanatory tip unless tips are switched off (--no-tip or NONSENSE_NO_TIPS).
// The PowerShell version shows each tip once per session; a standalone program has no session,
// so here it shows every time unless disabled.
func showTip(o options, text string) {
	if !o.noTip {
		Say("Blue", text)
	}
}

// quoteArgs joins arguments with spaces the way they are shown to the person: arguments containing
// whitespace are wrapped in single quotes (PowerShell style) so the line can be copied and re-run.
func quoteArgs(args []string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		if strings.ContainsAny(a, " \t\r\n") {
			a = "'" + strings.ReplaceAll(a, "'", "''") + "'"
		}
		parts[i] = a
	}
	return strings.Join(parts, " ")
}

// gitInput runs a git command that reads from standard input, such as `git apply -` ("-" means
// "read the patch from standard input"), and feeds it input. It returns everything git printed
// (normal output and error messages together, so a failure can be explained) and whether it worked.
func gitInput(root, input string, args ...string) (string, bool) {
	cmd := gitCommand(root, args...)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

// expandAllSelection turns the friendly "a" shortcut into the full valid ID range.
func expandAllSelection(input string, limit int) string {
	if strings.EqualFold(strings.TrimSpace(input), "a") {
		return fmt.Sprintf("1-%d", limit)
	}
	return input
}
