// config.go - `ezgit config`: see and change the Git settings people most often need, such as the
// name and email written into every commit.
//
//	ezgit config                          table of common settings: pick one by ID and type a new value
//	ezgit config user.email               show that setting and ask for a new value
//	ezgit config user.email you@work.com  set it straight away
//	ezgit config --local user.email x@y   set it for this repository only
//
// Git reads settings from several places and the most specific one wins: the whole computer
// ("system"), then you ("global", in your home folder), then the repository ("local"). ezgit saves
// to "global" unless you pass --local, so a setting follows you into every repository.
package main

import (
	"fmt"
	"runtime"
	"strings"
)

// ---------- reading settings ----------

// configEntry is one setting as `git config --list` reports it: where it was set (its scope), the
// setting's name, and its value.
type configEntry struct {
	scope, key, value string
}

// configListArgs lists every setting Git can see from here, with where each one came from. -z
// separates records with NUL bytes, so values containing spaces or newlines can't confuse us.
func configListArgs() []string {
	return []string{"config", "--show-scope", "--list", "-z"}
}

// parseConfigList reads `git config --show-scope --list -z` output. Each setting is two
// NUL-terminated fields: its scope, then "key\nvalue". A key with no "\n" was written with no value
// at all ("[core] bare" style), which Git treats as true.
func parseConfigList(raw string) []configEntry {
	fields := strings.Split(raw, "\x00")
	var out []configEntry
	// step two fields at a time; the guard skips the empty piece after the final NUL
	for i := 0; i+1 < len(fields); i += 2 {
		key, value, hasValue := strings.Cut(fields[i+1], "\n")
		if key == "" {
			continue
		}
		if !hasValue {
			value = "true"
		}
		out = append(out, configEntry{scope: fields[i], key: key, value: value})
	}
	return out
}

// normalConfigKey puts a setting name into the form Git compares: the first part (section) and the
// last part (variable) ignore case, but a middle part (like the 'origin' in remote.origin.url)
// doesn't. So User.Email and user.email are the same setting.
func normalConfigKey(key string) string {
	first, last := strings.Index(key, "."), strings.LastIndex(key, ".")
	if first < 0 {
		return strings.ToLower(key)
	}
	return strings.ToLower(key[:first]) + key[first:last] + strings.ToLower(key[last:])
}

// configScopeRank orders the scopes from weakest to strongest. Git reads them in this order and a
// later one replaces an earlier one, which is why "the most specific wins".
var configScopeRank = map[string]int{"system": 1, "global": 2, "local": 3, "worktree": 4, "command": 5}

// configValuesFor returns every entry for one setting, weakest first.
func configValuesFor(entries []configEntry, key string) []configEntry {
	want := normalConfigKey(key)
	var out []configEntry
	for _, e := range entries {
		if normalConfigKey(e.key) == want {
			out = append(out, e)
		}
	}
	return out
}

// currentConfig returns the value Git actually uses for a setting: the last (strongest) one listed.
func currentConfig(entries []configEntry, key string) (configEntry, bool) {
	all := configValuesFor(entries, key)
	if len(all) == 0 {
		return configEntry{}, false
	}
	return all[len(all)-1], true
}

// configOverrides returns the values of a setting that come from a stronger scope than the one we
// are saving to. They'd still win in this folder, so the person needs to know about them.
func configOverrides(entries []configEntry, key, savedScope string) []configEntry {
	var out []configEntry
	for _, e := range configValuesFor(entries, key) {
		if configScopeRank[e.scope] > configScopeRank[savedScope] {
			out = append(out, e)
		}
	}
	return out
}

// configScopeLabel says in plain words who a scope applies to.
func configScopeLabel(scope string) string {
	switch scope {
	case "system":
		return "everyone on this computer"
	case "global":
		return "you, in every repository"
	case "local":
		return "this repository"
	case "worktree":
		return "this worktree"
	case "command":
		return "this terminal session only"
	}
	return scope
}

// ---------- the common settings ----------

// configSetting describes one setting ezgit knows about and can explain.
type configSetting struct {
	key     string
	what    string   // what it does, in a sentence
	choices []string // the only values it accepts (nil = any text)
	suggest string   // the value we'd recommend, offered as the [blank] answer ("" = no recommendation)
}

// commonConfigSettings is the list shown by `ezgit config`. Some suggestions depend on the
// operating system, which runtime.GOOS tells us ("windows", "darwin" for macOS, "linux", ...).
func commonConfigSettings() []configSetting {
	autocrlf, helper := "input", "cache"
	switch runtime.GOOS {
	case "windows":
		autocrlf, helper = "true", "manager"
	case "darwin":
		helper = "osxkeychain"
	}
	yesNo := []string{"true", "false"}
	return []configSetting{
		{key: "user.name", what: "Your name, written into every commit you make (needed to commit)"},
		{key: "user.email", what: "Your email, written into every commit; use the one your GitHub/GitLab account knows (needed to commit)"},
		{key: "init.defaultBranch", what: "The name of the first branch in new repositories", suggest: "main"},
		{key: "pull.rebase", what: "How pull joins your commits with new ones: false = a merge commit, true = rebase into a straight line", choices: yesNo, suggest: "false"},
		{key: "push.autoSetupRemote", what: "true = the first push of a new branch creates it on the remote, no --set-upstream needed", choices: yesNo, suggest: "true"},
		{key: "fetch.prune", what: "true = fetch also removes your copies of branches that were deleted on the remote", choices: yesNo, suggest: "true"},
		{key: "core.editor", what: "The program Git opens for commit messages, e.g. code --wait, notepad or nano"},
		{key: "core.autocrlf", what: "Line-ending conversion: true on Windows, input on Mac/Linux, so everyone commits the same endings", choices: []string{"true", "input", "false"}, suggest: autocrlf},
		{key: "merge.conflictStyle", what: "How conflicts are written into files; zdiff3 also shows the original text (after |||||||)", choices: []string{"merge", "diff3", "zdiff3"}, suggest: "zdiff3"},
		{key: "rerere.enabled", what: "true = Git remembers how you resolved a conflict and reuses it if the same one comes back", choices: yesNo, suggest: "true"},
		{key: "credential.helper", what: "Where Git keeps your passwords/tokens so you aren't asked every time", suggest: helper},
		{key: "color.ui", what: "Colours in Git's own output: auto = only when printing to a terminal", choices: []string{"auto", "always", "false"}, suggest: "auto"},
		{key: "diff.colorMoved", what: "Colour lines that were moved (rather than changed) differently in diffs", choices: []string{"default", "zebra", "plain", "no"}, suggest: "default"},
	}
}

// findConfigSetting looks a name up in the common settings (ignoring case where Git does).
func findConfigSetting(settings []configSetting, key string) (configSetting, bool) {
	for _, s := range settings {
		if normalConfigKey(s.key) == normalConfigKey(key) {
			return s, true
		}
	}
	return configSetting{}, false
}

// checkConfigKey explains what's wrong with a setting name typed on the command line, or returns "".
// Git names are always section.variable (with an optional middle part), never just one word.
func checkConfigKey(key string) string {
	if strings.HasPrefix(key, "-") || strings.ContainsAny(key, " \t\r\n=") ||
		!strings.Contains(key, ".") || strings.HasPrefix(key, ".") || strings.HasSuffix(key, ".") {
		return fmt.Sprintf("'%s' isn't a setting name: names look like section.name, e.g. user.email or pull.rebase", key)
	}
	return ""
}

// checkConfigValue tidies a new value and explains what's wrong with it ("" when it's fine). For a
// setting with fixed choices, the answer is matched ignoring case and replaced by the listed form.
func checkConfigValue(s configSetting, value string) (string, string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", "the new value is empty"
	}
	if strings.ContainsAny(value, "\r\n") {
		return "", "the value has to fit on one line"
	}
	if len(s.choices) > 0 {
		for _, c := range s.choices {
			if strings.EqualFold(c, value) {
				return c, ""
			}
		}
		return "", fmt.Sprintf("'%s' isn't one of the choices for %s: %s", value, s.key, strings.Join(s.choices, ", "))
	}
	// only a loose check: something@something with no spaces. Real addresses vary too much for more.
	if normalConfigKey(s.key) == "user.email" {
		at := strings.Index(value, "@")
		if at <= 0 || at == len(value)-1 || strings.ContainsAny(value, " \t") {
			return "", fmt.Sprintf("'%s' doesn't look like an email address (something like you@example.com)", value)
		}
	}
	return value, ""
}

// ---------- changing a setting ----------

// configSetRequest is one `git config --global|--local -- <key> <value>`.
type configSetRequest struct {
	key, value string
	local      bool // true = this repository only, false = global (you, everywhere)
}

// scope is where the request saves to, in Git's own words.
func (r configSetRequest) scope() string {
	if r.local {
		return "local"
	}
	return "global"
}

// args turns the request into git arguments. "--" stops a value starting with "-" (rare, but
// possible in a name) from being read as an option.
func (r configSetRequest) args() []string {
	return []string{"config", "--" + r.scope(), "--", r.key, r.value}
}

// optionalRepoRoot returns the repository root, or "" when we are not inside one. Unlike
// preflight, being outside a repository is fine here: personal settings work from anywhere.
func optionalRepoRoot() string {
	out, code := gitCode("", "rev-parse", "--show-toplevel")
	if code < 0 {
		fail("Error: 'git' command not found in this session PATH. Aborting.",
			"Install Git and/or restart your terminal so 'git' is available, then try again.")
	}
	if code != 0 {
		return ""
	}
	return strings.TrimSpace(out)
}

// configValueCell shows a setting's current value, coloured green when it matches our suggestion
// and yellow when a setting needed for committing is missing.
func configValueCell(s configSetting, e configEntry, set bool) cell {
	if !set {
		if strings.Contains(s.what, "needed to commit") {
			return cell{"(not set)", "Yellow"}
		}
		return cell{"(not set)", "DarkGray"}
	}
	if s.suggest != "" && strings.EqualFold(e.value, s.suggest) {
		return cell{e.value, "Green"}
	}
	return cell{e.value, ""}
}

// showConfigTable prints the common settings with their current values and where they were set.
func showConfigTable(settings []configSetting, entries []configEntry) {
	rows := make([][]cell, len(settings))
	for i, s := range settings {
		e, set := currentConfig(entries, s.key)
		where := ""
		if set {
			where = configScopeLabel(e.scope)
		}
		rows[i] = []cell{{s.key, "Cyan"}, configValueCell(s, e, set), {where, "DarkGray"}, {s.suggest, ""}, {s.what, ""}}
	}
	table("Common Git settings:", []string{"Setting", "Value", "Set for", "Suggested", "What it's for"}, rows, true)
}

// pickConfigSetting asks for the ID of a setting to change. ok is false when the person quits.
func pickConfigSetting(settings []configSetting) (configSetting, bool) {
	line, got := prompt("Input the ID of a setting to change, or 'q' (or blank) to quit, and press enter")
	fmt.Println()
	if !got || strings.TrimSpace(line) == "" {
		return configSetting{}, false
	}
	i, reason, ok := parsePickerIndex(line, -1, len(settings))
	if !ok {
		if reason != "" {
			errBlock("Error: " + reason + ".")
		}
		return configSetting{}, false
	}
	return settings[i], true
}

// showConfigNow explains a setting and every place it is currently set.
func showConfigNow(s configSetting, entries []configEntry) {
	fmt.Println()
	say("Cyan", s.key)
	if s.what != "" {
		fmt.Println(s.what)
	}
	all := configValuesFor(entries, s.key)
	if len(all) == 0 {
		say("DarkGray", "It isn't set anywhere yet, so Git uses its built-in default.")
	}
	for i, e := range all {
		line := fmt.Sprintf("Set to '%s' for %s", e.value, configScopeLabel(e.scope))
		if i == len(all)-1 {
			say("Green", line+" (this is the one Git uses here)")
		} else {
			say("DarkGray", line+" (replaced by the one below)")
		}
	}
	fmt.Println()
}

// askConfigValue asks for the new value. Blank takes the suggestion when there is one, otherwise
// it (like 'q') quits.
func askConfigValue(s configSetting) (string, bool) {
	if len(s.choices) > 0 {
		fmt.Println("Choices: " + strings.Join(s.choices, ", "))
	}
	text := "Input the new value for " + s.key
	if s.suggest != "" {
		text += fmt.Sprintf(", [blank] = %s", s.suggest)
	}
	line, got := prompt(text + ", or 'q' to quit, and press enter")
	fmt.Println()
	answer := strings.TrimSpace(line)
	if !got || strings.EqualFold(answer, "q") || (answer == "" && s.suggest == "") {
		return "", false
	}
	if answer == "" {
		answer = s.suggest
	}
	return answer, true
}

// ---------- the command ----------

// runConfigCommand is `ezgit config [--local] [setting [value]]`. Returns the exit code.
func runConfigCommand(args []string) int {
	fs, o := flagsFor("config", "[setting [value]]")
	local := fs.Bool("local", false, "save the setting for this repository only (default: for you, in every repository)")
	pos, code, ok := logParseArgs(fs, args, 2)
	if !ok {
		return code
	}

	root := optionalRepoRoot()
	if *local && root == "" {
		errBlock("Error: --local saves a setting into the current repository, but you are not inside one. Aborting.")
		return 1
	}
	showTip(*o, "Git settings control things like the name and email on your commits and how pull and push behave.\n"+
		"Each one can be set for everyone on the computer, for you (global), or for one repository (local);\n"+
		"the most specific one wins. ezgit saves for you unless you pass --local.")

	say("DarkGray", "Reading your settings: "+displayCommand(configListArgs()))
	raw, ok := git(root, configListArgs()...)
	if !ok {
		errBlock("Error: could not read the Git settings. Aborting.")
		return 1
	}
	entries := parseConfigList(raw)
	settings := commonConfigSettings()

	// 1. which setting: named on the command line, or picked from the table
	var s configSetting
	if len(pos) > 0 {
		key := strings.TrimSpace(pos[0])
		found := false
		if s, found = findConfigSetting(settings, key); !found {
			if problem := checkConfigKey(key); problem != "" {
				return usageError(problem)
			}
			s = configSetting{key: key}
		}
	} else {
		fmt.Println()
		showConfigTable(settings, entries)
		fmt.Println("Any other setting works too: ezgit config <name> [value], e.g. ezgit config core.pager less")
		fmt.Println()
		if s, ok = pickConfigSetting(settings); !ok {
			fmt.Println("Quit.")
			return 0
		}
	}
	showConfigNow(s, entries)

	// 2. the new value: given on the command line, or asked for
	value := ""
	if len(pos) > 1 {
		value = pos[1]
	} else if value, ok = askConfigValue(s); !ok {
		fmt.Println("Quit.")
		return 0
	}
	value, problem := checkConfigValue(s, value)
	if problem != "" {
		errBlock("Error: " + problem + ". Nothing was changed.")
		return 1
	}

	// 3. save it, then warn if a more specific value will still win here
	req := configSetRequest{key: s.key, value: value, local: *local}
	say("DarkGray", "Saving the setting: "+displayCommand(req.args()))
	if !runGit(root, req.args()...) {
		errBlock(fmt.Sprintf("Error: Git could not save %s. Aborting.", s.key))
		return 1
	}
	say("Green", fmt.Sprintf("%s is now '%s' for %s.", s.key, value, configScopeLabel(req.scope())))
	for _, e := range configOverrides(entries, s.key, req.scope()) {
		say("Yellow", fmt.Sprintf("Note: %s is also set to '%s' for %s, and that one still wins here.", s.key, e.value, configScopeLabel(e.scope)))
		if e.scope == "local" {
			fmt.Println("To change that one, run:")
			say("Magenta", fmt.Sprintf("ezgit config --local %s", s.key))
		}
	}
	return 0
}
