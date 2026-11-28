package main

import (
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// isolateGlobalConfig points Git's "global" settings at an empty temp file for this test (and turns
// off the system file), so the tests never read or change the real settings in your home folder.
func isolateGlobalConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "global.gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", path)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return path
}

// configValue reads one setting from a given scope ("--global" or "--local"); "" if it isn't set.
func configValue(t *testing.T, dir, scope, key string) string {
	t.Helper()
	out, _ := exec.Command("git", "-C", dir, "config", scope, "--get", key).Output()
	return strings.TrimSpace(string(out))
}

func runConfigTest(t *testing.T, input string, args ...string) (string, int) {
	t.Helper()
	code, out := runQuiet(t, input, runConfigCommand, args...)
	return out, code
}

func TestRunConfigSavesGloballyAndWarnsWhenTheRepoOverrides(t *testing.T) {
	dir := initTempRepo(t) // sets a local user.name of "Test User"
	isolateGlobalConfig(t)

	out, code := runConfigTest(t, "", "user.name", "Ada Lovelace")
	if code != 0 || configValue(t, dir, "--global", "user.name") != "Ada Lovelace" {
		t.Fatalf("config user.name = %d, global = %q\n%s", code, configValue(t, dir, "--global", "user.name"), out)
	}
	if !strings.Contains(out, "'Test User' for this repository, and that one still wins here") {
		t.Fatalf("expected a warning that the local value still wins:\n%s", out)
	}
}

func TestRunConfigPicksByIDAndBlankTakesTheSuggestion(t *testing.T) {
	dir := initTempRepo(t)
	isolateGlobalConfig(t)
	id := -1
	for i, s := range commonConfigSettings() {
		if s.key == "push.autoSetupRemote" {
			id = i + 1
		}
	}

	out, code := runConfigTest(t, strconv.Itoa(id)+"\n\n")
	if code != 0 || configValue(t, dir, "--global", "push.autoSetupRemote") != "true" {
		t.Fatalf("picking push.autoSetupRemote = %d\n%s", code, out)
	}
	if !strings.Contains(out, "Common Git settings") || !strings.Contains(out, "Choices: true, false") {
		t.Fatalf("expected the settings table and the choices:\n%s", out)
	}
}

func TestRunConfigChecksValuesAndLocal(t *testing.T) {
	dir := initTempRepo(t)
	isolateGlobalConfig(t)

	if out, code := runConfigTest(t, "", "user.email", "not-an-email"); code != 1 || configValue(t, dir, "--global", "user.email") != "" {
		t.Fatalf("a bad email should be refused = %d\n%s", code, out)
	}
	if out, code := runConfigTest(t, "", "pull.rebase", "maybe"); code != 1 || !strings.Contains(out, "true, false") {
		t.Fatalf("a value outside the choices should be refused = %d\n%s", code, out)
	}
	// choices ignore case, and the listed spelling is what gets saved
	if out, code := runConfigTest(t, "", "pull.rebase", "TRUE"); code != 0 || configValue(t, dir, "--global", "pull.rebase") != "true" {
		t.Fatalf("pull.rebase TRUE = %d\n%s", code, out)
	}
	// --local goes into this repository only
	if out, code := runConfigTest(t, "", "--local", "init.defaultBranch", "trunk"); code != 0 ||
		configValue(t, dir, "--local", "init.defaultBranch") != "trunk" || configValue(t, dir, "--global", "init.defaultBranch") != "" {
		t.Fatalf("--local init.defaultBranch = %d\n%s", code, out)
	}
	if _, code := runConfigTest(t, "", "notakey", "x"); code != 2 {
		t.Fatalf("a name without a dot should be a usage error, got %d", code)
	}
}

func TestParseConfigListReadsScopesAndValuelessKeys(t *testing.T) {
	raw := "global\x00user.name\nAda Lovelace\x00local\x00core.bare\x00local\x00remote.Origin.url\nhttps://x\ny\x00"
	got := parseConfigList(raw)
	if len(got) != 3 || got[0] != (configEntry{"global", "user.name", "Ada Lovelace"}) ||
		got[1] != (configEntry{"local", "core.bare", "true"}) || got[2].value != "https://x\ny" {
		t.Fatalf("parseConfigList = %#v", got)
	}
	if e, ok := currentConfig(got, "REMOTE.Origin.URL"); !ok || e.scope != "local" {
		t.Fatalf("currentConfig should ignore case in the section and name only, got %#v %v", e, ok)
	}
}
