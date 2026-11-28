// common.go - helpers shared by every ezgit command: coloured output, running git, parsing
// `git status`, the table renderer, and the interactive prompt / ID-selection grammar.
//
// All files in this folder are one Go package ("main"), so anything defined here can be used from
// status.go and add.go without importing it.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ---------- output helpers ----------

var useColor bool

// PowerShell's console colour names mapped to ANSI codes. As in PowerShell, plain names like
// "Red" are the bright variants and "Gray"/"DarkGray" are the two greys.
var ansi = map[string]string{
	"Gray": "37", "DarkGray": "90", "Red": "91", "Green": "92",
	"Yellow": "93", "Blue": "94", "Magenta": "95", "Cyan": "96",
}

// paint wraps text in an ANSI colour sequence when colour output is enabled.
func paint(color, s string) string {
	code, ok := ansi[color]
	if !useColor || !ok {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

// say prints one coloured line.
func say(color, s string)       { fmt.Println(paint(color, s)) }

// sayInline prints coloured text without adding a newline.
func sayInline(color, s string) { fmt.Print(paint(color, s)) }

// pad right-pads s with spaces to the given width, counting characters rather than bytes.
func pad(s string, width int) string {
	if n := utf8.RuneCountInString(s); n < width {
		return s + strings.Repeat(" ", width-n)
	}
	return s
}

// fail prints the standard red error (plus any guidance lines) and stops with exit code 1.
func fail(msg string, guidance ...string) {
	fmt.Println()
	say("Red", msg)
	for _, line := range guidance {
		fmt.Println(line)
	}
	fmt.Println()
	os.Exit(1)
}

// ---------- running git ----------

// gitCommand creates an exec.Cmd for Git, optionally rooted at a repository.
// Keeping this setup in one place prevents captured and interactive commands
// from gradually handling the -C argument differently.
func gitCommand(root string, args ...string) *exec.Cmd {
	if root != "" {
		args = append([]string{"-C", root}, args...)
	}
	return exec.Command("git", args...)
}

// gitCode runs a git command, inside repo `root` when given, and returns its captured output and
// its exit code (-1 if git could not be run at all). Some git commands use the exit code to say
// something meaningful (for example merge-base --is-ancestor: 0 = yes, 1 = no, other = error).
func gitCode(root string, args ...string) (string, int) {
	out, err := gitCommand(root, args...).Output()
	if err == nil {
		return string(out), 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return string(out), exitErr.ExitCode()
	}
	return string(out), -1
}

// git runs a git command, inside repo `root` when given, and returns its captured output and
// whether it exited successfully. Errors are values in Go: we check the second result instead of
// $LASTEXITCODE. Note the output is returned even when git exits non-zero.
func git(root string, args ...string) (string, bool) {
	out, code := gitCode(root, args...)
	return out, code == 0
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

// runGit runs a git command inside `root` and lets its output go straight to the terminal (use
// this when the person should see what git says, e.g. for `git add` or `git commit`). Git also
// inherits our keyboard, so anything that needs an editor can open one.
func runGit(root string, args ...string) bool {
	return runGitEnv(root, nil, args...)
}

// runGitQuiet is runGit with git's normal output thrown away (error messages are still shown).
func runGitQuiet(root string, args ...string) bool {
	// Keep stderr visible so a failed command still explains what went wrong.
	cmd := gitCommand(root, args...)
	cmd.Stdin, cmd.Stderr = os.Stdin, os.Stderr
	return cmd.Run() == nil
}

// runGitEnv is runGit with extra environment variables (KEY=value) set for that one command.
func runGitEnv(root string, extraEnv []string, args ...string) bool {
	cmd := gitCommand(root, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...) // for duplicate names, the last one wins
	}
	return cmd.Run() == nil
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

// displayCommand renders a git command the way it is shown to the person (see quoteArgs).
func displayCommand(args []string) string {
	return "git " + quoteArgs(args)
}

// requireGit stops with an explanation when git isn't installed (or isn't on the PATH).
func requireGit() {
	if _, err := exec.LookPath("git"); err != nil {
		fail("Error: 'git' command not found in this session PATH. Aborting.",
			"Install Git and/or restart your terminal so 'git' is available, then try again.")
	}
}

// preflight checks git is installed and we're inside a working tree, and returns the repo root.
func preflight() string {
	requireGit()
	if out, ok := git("", "rev-parse", "--is-inside-work-tree"); !ok || strings.TrimSpace(out) != "true" {
		fail("Error: you are not inside a Git working tree. Aborting.")
	}
	rootOut, ok := git("", "rev-parse", "--show-toplevel")
	root := strings.TrimSpace(rootOut)
	if !ok || root == "" {
		fail("Error: could not resolve the repository root. Aborting.")
	}
	return root
}

// ---------- git status parsing ----------

// parseStatus reads `git status --porcelain=v1 -z` output: NUL-separated "XY path" records. A
// rename or copy is followed by an extra field holding the original path, which we skip.
func parseStatus(raw string) []entry {
	var out []entry
	for _, record := range parseGitStatusZ(raw) {
		out = append(out, entry{record.code, record.path})
	}
	return out
}

// readStatus runs `git status --porcelain=v1 -z` and parses it: every file with uncommitted
// changes (staged, unstaged or untracked). ok is false when git could not read the status.
func readStatus(root string) (entries []entry, ok bool) {
	raw, ok := git(root, "status", "--porcelain=v1", "-z")
	if !ok {
		return nil, false
	}
	return parseStatus(raw), true
}

// describe maps a two-character status code to a human label and a display colour.
func describe(code string) (label, color string) {
	// The first status column describes the index; the second describes the work tree.
	switch code {
	case "M ":
		return "Staged", "Green"
	case "A ":
		return "Added", "Green"
	case "R ":
		return "Renamed", "Green"
	case "C ":
		return "Copied", "Green"
	case "T ":
		return "TypeChange", "Green"
	case "??":
		return "Untracked", "Green"
	case " M":
		return "Modified", "Yellow"
	case " T":
		return "TypeChange", "Yellow"
	case "MM":
		return "Modified*", "Yellow"
	case "AM":
		return "Added*", "Yellow"
	case "RM":
		return "Renamed*", "Yellow"
	case "CM":
		return "Copied*", "Yellow"
	case "TM":
		return "TypeChange*", "Yellow"
	case "D ", " D", "MD", "AD", "RD", "CD", "TD":
		return "Deleted", "Red"
	case "UU", "AA", "DD", "UA", "AU", "UD", "DU":
		return "CONFLICT", "Magenta"
	case "!!":
		return "Ignored", "Gray"
	}
	return "Changed", "Gray"
}

// elapsed formats the time since t using a friendly whole-unit description.
func elapsed(t time.Time) string {
	// Use the largest useful whole unit, matching the friendly CLI wording.
	d := time.Since(t)
	switch {
	case d.Minutes() < 1:
		return "just now"
	case d.Hours() < 1:
		return fmt.Sprintf("%d minute(s) ago", int(d.Minutes()))
	case d.Hours() < 24:
		return fmt.Sprintf("%d hour(s) ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d day(s) ago", int(d.Hours()/24))
}

// norm makes two paths comparable: git prints forward slashes even on Windows, and Windows
// paths are case-insensitive.
func norm(p string) string {
	p = strings.TrimRight(filepath.ToSlash(p), "/")
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// ---------- table ----------

// A cell is one piece of text in a table, with an optional colour name ("" = default colour).
type cell struct{ text, color string }

// tableModel contains the content and display options for one table.
// Commands construct this model; renderTable is responsible only for layout
// and terminal output.
type tableModel struct {
	title     string
	headers   []string
	rows      [][]cell
	withIndex bool
}

// makeTable keeps table construction consistent at call sites while allowing
// the renderer to evolve independently from command workflows.
func makeTable(title string, headers []string, rows [][]cell, withIndex bool) tableModel {
	return tableModel{title: title, headers: headers, rows: rows, withIndex: withIndex}
}

// table preserves the existing simple table API for commands that do not need
// to keep a table model around.
func table(title string, headers []string, rows [][]cell, withIndex bool) {
	renderTable(makeTable(title, headers, rows, withIndex))
}

// renderTable prints a table with dynamically sized columns, like
// Show-DynamicTable. Each row is a slice of cells, one per header. With
// withIndex, a 1-based "ID" column is added on the left.
func renderTable(model tableModel) {
	if len(model.rows) == 0 {
		return
	}
	// Add the visible IDs before measuring widths, so every displayed cell fits.
	headers := model.headers
	rows := model.rows
	if model.withIndex {
		headers = append([]string{"ID"}, headers...)
		indexed := make([][]cell, len(rows))
		for i, r := range rows {
			indexed[i] = append([]cell{{text: strconv.Itoa(i + 1)}}, r...)
		}
		rows = indexed
	}

	widths := make([]int, len(headers))
	for c, h := range headers {
		widths[c] = utf8.RuneCountInString(h)
	}
	for _, r := range rows {
		for c, ce := range r {
			widths[c] = max(widths[c], utf8.RuneCountInString(ce.text))
		}
	}
	total := 2 * (len(headers) - 1) // two spaces between columns
	for _, w := range widths {
		total += w
	}
	sep := strings.Repeat("-", total)
	last := len(headers) - 1

	// every column except the last is padded to its width plus a 2-space gap
	fit := func(text string, c int) string {
		if c == last {
			return text
		}
		return pad(text, widths[c]) + "  "
	}

	if model.title != "" {
		fmt.Println()
		say("Gray", model.title)
	}
	say("DarkGray", sep)
	for c, h := range headers {
		sayInline("DarkGray", fit(h, c))
	}
	fmt.Println()
	say("DarkGray", sep)
	for _, r := range rows {
		for c, ce := range r {
			sayInline(ce.color, fit(ce.text, c))
		}
		fmt.Println()
	}
	say("DarkGray", sep)
}

// ---------- interactive input ----------

var stdin = bufio.NewReader(os.Stdin)

// stdinIsTerminal is true when a person is typing (as opposed to input coming from a pipe or file).
var stdinIsTerminal = func() bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}()

// prompt shows text followed by ": " (like PowerShell's Read-Host) and reads one line. ok is false
// if input ended before anything was typed (Ctrl-D, or a closed pipe), so callers can quit safely
// instead of treating "no input at all" as an empty answer.
func prompt(text string) (line string, ok bool) {
	fmt.Print(text + ": ")
	line, err := stdin.ReadString('\n')
	if err != nil && line == "" {
		fmt.Println()
		return "", false
	}
	line = strings.TrimRight(line, "\r\n")
	if !stdinIsTerminal {
		// a terminal echoes what you type; piped input doesn't, so echo it to keep logs readable
		fmt.Println(line)
	}
	return line, true
}

// confirmYes asks a y/q question and reports whether the answer was yes. Anything else (including
// no input at all) counts as no, which is the safe choice before changing something.
func confirmYes(question string) bool {
	line, got := prompt(question + " Input 'y' for yes or 'q' to quit, and press enter")
	fmt.Println()
	return got && strings.EqualFold(strings.TrimSpace(line), "y")
}

var (
	rangeToken  = regexp.MustCompile(`^(\d+)[.\-]{1,2}(\d+)$`) // 1-3, 1..3, 1.3
	numberToken = regexp.MustCompile(`^\d+$`)
)

// A range wider than this is rejected as invalid instead of being expanded into millions of IDs.
const maxRangeSpan = 1_000_000

// At most this many out-of-range IDs are listed in the error message.
const maxListedIDs = 20

// resolveSelection turns text like "1-3 5 ^2" into a sorted, de-duplicated list of IDs, where a
// leading ^ excludes an ID or range. limit is the highest valid ID. On bad input it returns a
// plain-English reason instead (the whole input is rejected; nothing is acted on partially).
func resolveSelection(input string, limit int) (ids []int, reason string) {
	include := map[int]bool{}
	exclude := map[int]bool{}

	// Parse all tokens before validating the final set, so a bad token cannot cause
	// an earlier selection to be acted on.
	for _, token := range strings.Fields(input) {
		invalid := fmt.Sprintf("'%s' is not a valid ID or range.", token)
		core := strings.TrimPrefix(token, "^")
		target := include
		if strings.HasPrefix(token, "^") {
			target = exclude
		}

		if m := rangeToken.FindStringSubmatch(core); m != nil {
			start, err1 := strconv.Atoi(m[1])
			finish, err2 := strconv.Atoi(m[2])
			if err1 != nil || err2 != nil {
				return nil, invalid
			}
			if start > finish {
				start, finish = finish, start
			}
			if finish-start > maxRangeSpan {
				return nil, invalid
			}
			for i := start; i <= finish; i++ {
				target[i] = true
			}
		} else if numberToken.MatchString(core) {
			n, err := strconv.Atoi(core)
			if err != nil {
				return nil, invalid
			}
			target[n] = true
		} else {
			return nil, invalid
		}
	}

	// report every out-of-range ID together, so all the bad ones can be fixed at once
	var bad []int
	for _, set := range []map[int]bool{include, exclude} {
		for id := range set {
			if id < 1 || id > limit {
				bad = append(bad, id)
			}
		}
	}
	if len(bad) > 0 {
		sort.Ints(bad)
		var names []string
		for i, id := range bad {
			if i == 0 || id != bad[i-1] {
				names = append(names, strconv.Itoa(id))
			}
		}
		shown := strings.Join(names, ", ")
		if len(names) > maxListedIDs {
			shown = strings.Join(names[:maxListedIDs], ", ") + fmt.Sprintf(", ... (%d more)", len(names)-maxListedIDs)
		}
		return nil, fmt.Sprintf("ID(s) %s are out of range (1-%d).", shown, limit)
	}

	for id := range include {
		if !exclude[id] {
			ids = append(ids, id)
		}
	}
	sort.Ints(ids)
	return ids, ""
}

// expandAllSelection turns the friendly "a" shortcut into the full valid ID range.
func expandAllSelection(input string, limit int) string {
	if strings.EqualFold(strings.TrimSpace(input), "a") {
		return fmt.Sprintf("1-%d", limit)
	}
	return input
}

// ---------- small text helpers ----------

// nonEmptyLines splits text into lines and drops blank ones.
func nonEmptyLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimRight(l, "\r"); strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}

// truncate shortens text to at most `limit` characters, ending in "..." (like a table MaxWidth).
func truncate(s string, limit int) string {
	r := []rune(s)
	switch {
	case len(r) <= limit:
		return s
	case limit == 0:
		return ""
	case limit < 4:
		return string(r[:limit])
	}
	return string(r[:limit-3]) + "..."
}

// hasPrefixFold reports whether s starts with prefix, ignoring case (like PowerShell's -like).
func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// nameStatus maps a `git diff --name-status` code (A, M, D, R100, ...) to a label and colour.
// Unlike the two-letter status code, this describes a diff, so colour shows the kind of change.
func nameStatus(code string) (label, color string) {
	if code == "" {
		return "Changed", "Gray"
	}
	switch code[0] {
	case 'A':
		return "Added", "Green"
	case 'M':
		return "Modified", "Yellow"
	case 'D':
		return "Deleted", "Red"
	case 'R':
		return "Renamed", "Green"
	case 'C':
		return "Copied", "Green"
	case 'T':
		return "TypeChange", "Yellow"
	}
	return "Changed", "Gray"
}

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

// splitShortFlags lets Git-style bundled short flags work. Go's flag package reads "-am" as one flag
// called "am", so each listed bundle (e.g. "am") is split into its single-letter flags ("-a", "-m")
// before parsing. Only the listed bundles are split, and nothing after "--" is touched.
func splitShortFlags(args []string, bundles ...string) []string {
	out := make([]string, 0, len(args))
	for i, a := range args {
		if a == "--" {
			return append(out, args[i:]...)
		}
		split := false
		for _, b := range bundles {
			if a == "-"+b {
				for _, letter := range b {
					out = append(out, "-"+string(letter))
				}
				split = true
				break
			}
		}
		if !split {
			out = append(out, a)
		}
	}
	return out
}

// parseFlagsPos parses flags plus up to max positional arguments (a negative max means no limit).
func parseFlagsPos(fs *flag.FlagSet, args []string, max int) (pos []string, code int, ok bool) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, 0, false
		}
		return nil, 2, false
	}
	if max >= 0 && fs.NArg() > max {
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
		say("Blue", text)
	}
}
