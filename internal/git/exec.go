package git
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
	if root != "" {
		args = append([]string{"-C", root}, args...)
	}
	out, err := exec.Command("git", args...).Output()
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

// runGit runs a git command inside `root` and lets its output go straight to the terminal (use
// this when the person should see what git says, e.g. for `git add` or `git commit`). Git also
// inherits our keyboard, so anything that needs an editor can open one.
func runGit(root string, args ...string) bool {
	return runGitEnv(root, nil, args...)
}

// runGitQuiet is runGit with git's normal output thrown away (error messages are still shown).
func runGitQuiet(root string, args ...string) bool {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Stdin, cmd.Stderr = os.Stdin, os.Stderr
	return cmd.Run() == nil
}

// runGitEnv is runGit with extra environment variables (KEY=value) set for that one command.
func runGitEnv(root string, extraEnv []string, args ...string) bool {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...) // for duplicate names, the last one wins
	}
	return cmd.Run() == nil
}

// displayCommand renders a git command the way it is shown to the person: arguments containing
// whitespace are wrapped in single quotes (PowerShell style) so it can be copied and re-run.
func displayCommand(args []string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		if strings.ContainsAny(a, " \t\r\n") {
			a = "'" + strings.ReplaceAll(a, "'", "''") + "'"
		}
		parts[i] = a
	}
	return "git " + strings.Join(parts, " ")
}

// preflight checks git is installed and we're inside a working tree, and returns the repo root.
func preflight() string {
	if _, err := exec.LookPath("git"); err != nil {
		fail("Error: 'git' command not found in this session PATH. Aborting.",
			"Install Git and/or restart your terminal so 'git' is available, then try again.")
	}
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
