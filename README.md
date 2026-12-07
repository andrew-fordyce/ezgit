# ezgit
Friendly, interactive wrappers around everyday Git commands.

Early draft: ezgit is still evolving. Review the proposed action before confirming commands that change files, branches, or history.

## Install
#### Download a release
Prebuilt Linux and Windows amd64 binaries are attached to the
GitHub releases. Download
the binary for your platform, rename it to `ezgit` (or keep the `.exe`
extension on Windows), and put it somewhere on your `PATH`.
#### Build from source
Requires Go 1.22 or newer and Git.
```text
git clone https://github.com/andrew-fordyce/ezgit.git
cd ezgit
go build -trimpath -ldflags="-s -w" -o ezgit .
```
On Windows, build `ezgit.exe` instead:
```text
go build -trimpath -ldflags="-s -w" -o ezgit.exe .
```
## Usage
Run ezgit from a Git working tree:
```text
ezgit <command> [options]
```
Use `ezgit --help` for the complete command list, or
`ezgit <command> --help` for command-specific options. Most commands also
provide an explanatory tip; suppress it for one invocation with `--no-tip`.

## Commands
| Command | What it does |
| --- | --- |
| `status` | Show the current branch, remote comparison, changed files, and next steps |
| `switch` | Interactively switch to a local or remote branch |
| `add` | Choose changed files to stage by ID; `-p` picks individual hunks |
| `commit` | Create, amend, or fix up a commit |
| `merge` | Check for remote drift, then preview and merge a branch |
| `branch` | Create and switch to a branch, or delete one with `-d`/`-D` |
| `rename` | Rename a local branch |
| `prune` | Remove selected local branches already merged into trunk |
| `fetch` | Download remote updates without changing local branches or files |
| `pull` | Fetch and bring upstream changes into the current branch |
| `push` | Upload the current branch's commits to a remote |
| `diff` | Select files and inspect patches, staged changes, or a commit range |
| `log` | Browse commit history, including `--on`, `-G`, and other filters |
| `unstage` | Choose staged files to remove from the index; `-p` picks hunks |
| `show` | Display one commit, including its files and changes |
| `stash` | Create, inspect, apply, pop, and delete stashes |
| `blame` | View who last changed each line of a file |
| `clean` | Preview and remove untracked files |
| `mv` | Rename or move a tracked file or folder and stage the change |
| `rm` | Delete tracked files, or stop tracking them with `--cached` |
| `undo` | Restore files, roll back a file, or undo a commit |
| `init` | Safely create a repository in a new folder |
| `clone` | Clone a repository into a new folder |
| `remote` | List or add remotes |
| `tag` | List or create tags |
| `rebase` | Rebase interactively, or continue, skip, or abort an in-progress rebase |
| `cherry-pick` | Copy selected commits, or continue, skip, or abort |
| `reflog` | Browse and recover previous `HEAD` or branch positions |

## Examples:
```text
ezgit status
ezgit add
ezgit commit -m "Describe the change"
ezgit diff --staged
ezgit log --on main
ezgit branch
ezgit rebase -i
```
The commands use Git underneath and preserve Git's repository and history
semantics. ezgit does not replace Git; use `git <command> --help` when you
need Git's full, lower-level interface.

## Configuration

    `NO_COLOR` disables coloured output.
    `NONSENSE_NO_TIPS` disables explanatory tips for every command.
    `--no-tip` disables the tip for one command.

## Development
Build and run a local copy:
```text
go build -o ezgit .
cd path\to\a\git-repository
path\to\ezgit\ezgit status
```
Run the test suite, static checks, and formatting check:
```text
go test ./...
go vet ./...
gofmt -l .
```
The continuous integration workflow runs the tests and builds Linux and
Windows amd64 binaries. Pushing a `v` tag runs the tests and publishes
release binaries for both platforms.

## Project structure
`main.go` lists the commands, selects the one requested, and prints
top-level usage. Everything else lives under `internal/`, split by
responsibility:

 -  `internal/git` runs Git and makes sense of its output: starting
    processes, reading status, branches, commits, remotes, patches, and
    the state of an in-progress rebase, merge, cherry-pick, or revert.
    Nothing here prints anything or knows about any particular ezgit
    command.
 -  `internal/ui` is how things are shown to and asked of the person
    running ezgit: coloured output, tables, pickers, prompts, and
    rendering a Git command for display. Nothing here runs Git.
 -  `internal/commands` is one file per command (`status.go`, `add.go`,
    and so on; related commands can share a file, as `branch`, `rename`,
    and `prune` do in `branch.go`), each exporting a `RunSomething(args
    []string) int`. These wire the other two packages together: reading
    state and running Git via `internal/git`, then showing the result and
    asking questions via `internal/ui`. `flags.go` and `preflight.go` hold
    shared flag and safety-check handling; `conflicts.go` holds the advice
    shown when an operation stops on a conflict.

Tests sit beside the code they cover (`text_test.go` next to `text.go`),
in the same package, and are table-driven using only the standard
`testing` package. Tests that run the real `git` use `internal/gittest`,
which makes throwaway repositories with the machine's and the person's
Git settings kept out: `internal/git/git_integration_test.go`, and the
end-to-end tests in `internal/commands` (`*_e2e_test.go`). Those run
ezgit as its own program in a temporary repository, typing answers into
its prompts: the test binary starts itself again with
`EZGIT_TEST_COMMAND` naming a command, and `TestMain` runs that command
instead of the tests. Tests that need Git are skipped when it is not
installed, or with `go test -short ./...`. Tests for known bugs (see
To do) are skipped until the bug is fixed.

To add a command, implement `RunSomething(args []string) int` in
`internal/commands` (usually in its own file) and add its name, summary,
and runner to the `ezgitCommands` list in `main.go`, and to
`ezgitTestCommands` in `internal/commands/main_test.go` so end-to-end
tests can run it.

## To do
The everyday workflow from the Git cheat sheet
is covered. The goal is to eventually cover the rest of Git's commonly used
commands too.

#### Partially covered

 -  `undo`: split into clearer `restore`, `reset`, and `revert` commands,
    keeping `undo` as the guided entry point that picks files and commits

#### Missing: everyday and intermediate

 -  `config`: see and change common settings (name, email, `pull.rebase`,
    editor, line endings), with `--local` for this repository only
 -  `grep`: search tracked files, optionally at another commit
 -  `bisect`: guided binary search for the commit that introduced a bug
 -  `worktree`: check out more than one branch at once in separate folders
 -  `describe`: name a commit relative to the nearest tag
 -  `mergetool` / `difftool`: open conflicts and diffs in an external tool

#### Missing: specialist

 -  `submodule`: add, update, and inspect nested repositories
 -  `sparse-checkout`: check out only part of a large repository
 -  `archive`: export a commit as a zip or tar file
 -  `format-patch` / `am`: send and apply commits as patch files
 -  `range-diff`: compare two versions of a rebased branch
 -  `notes`: attach notes to commits without changing them
 -  `bundle`: move a repository offline as a single file
 -  `maintenance` / `gc`: tidy and optimise the repository

#### Bugs

Found while writing the tests, most serious first.

 -  `stash` pop, drop, and branch name the picked stash by its date
    (`stash@{2024-05-06 07:08:09}`), which Git takes to mean an older
    stash, or none, and stashes made in the same second can't be told
    apart. Name it by position (`stash@{2}`), as `reflog.go` does
 -  `ezgit fetch` always exits 2 with "unexpected argument": it calls
    `parseFlagsPos(fs, args, -1)`, and `parseFlagsPos` has no "any
    number" case for `-1`
 -  `unstage` reads `git status --porcelain -z` with
    `ParseGitNameStatusZ`, which parses `git diff --name-status`, so
    paths come out as ` D gone.txt`; `parseStagedRows` also discards
    `st.ModTime()`, so staged rows never get a modification time
 -  `undo`, `stash`, and `unstage` pass file names to Git without
    `--literal-pathspecs`, so picking `a[1].txt` also acts on `a1.txt`
    (and `undo` can revert or delete it)
 -  `pull`: the rebase success check is the wrong way round, the
    fast-forward and merge paths are placeholder code, and the check that
    refuses to run during another operation is commented out
 -  The lists of commits that will come in, be replayed, or be pushed
    never print: `merge.go`, `rebase.go`, `cherry-pick.go`, and `push.go`
    discard the commits `git.RecentCommits` returns (`_, ok :=`)
 -  Flags after the first positional argument aren't parsed, so
    `ezgit diff main --direct` and `ezgit switch 2917 --remote`, both
    shown in their files' header comments, don't work
 -  `parseNumstat` turns a rename into the parent folder
    (`src/{old => }/z.go`) into `src//z.go`, so `add` and `commit` show
    0/0 for it
 -  `diff`: the filter matches the file name and folder separately, so
    `src/main` never matches `src/main.go` (`log` matches the whole
    path); `--direct` takes dates from `git log main HEAD`, both whole
    histories, rather than `main...HEAD`
 -  `switch`'s wildcard filter works byte by byte, so non-ASCII filters
    never match, and passes `[...]` to `regexp` unchecked, so
    `ezgit switch "[]"` panics; a filter given on the command line isn't
    trimmed as a typed one is
 -  `rm`: refusing a `--cached` removal suggests `ezgit rm --force`,
    which deletes the file; Git's refusal for files with changes staged in
    the index isn't explained; the `.gitignore` line offered for a typed
    pattern such as `*.log` only covers that folder (`/*.log`), though the
    pattern also removed matching files in subfolders; trailing spaces in
    file names aren't escaped in `.gitignore` lines
 -  Quitting `ezgit merge`'s drift check exits 1 (quitting exits 0
    everywhere else); the drift message says "1 commits", and "remote
    counterpart" even when comparing with a local trunk
 -  Wrong or misleading output: `stash --push` on a clean tree says the
    stash was created; `merge --no-commit` that fast-forwards says Git
    stopped before committing; `add` says `ezgit unstage` isn't available
    yet; `usageError` always starts "ezgit commit:"; the `git stash list`
    command `stash` shows isn't the one it runs (`|` rather than `%x00`);
    `reflog` cuts "Switched from ... to ..." at 45 characters, which can
    hide where you switched to; `diff` draws binary-only changes as green
    insertions, though its comment promises a neutral block
 -  Smaller parsing gaps: `mergeIncomingName` turns `Merge branch 'it's'`
    into `it` and doesn't match `Merge tag`; `log -G --` is taken as the
    end of the flags; `log` only recognises `origin/` when colouring the
    Status column, so other remotes get the wrong colour;
    `diffLatestDates` misses names Git quotes; `remote prune` looks for
    the English "[would prune]" though Git may be translated; renaming a
    signed tag copies the signature into the new tag's message; branches
    are de-duplicated ignoring case (`Fix` and `fix`); exclude-only
    rebase plan commands such as `f ^3` are accepted but do nothing; on
    Windows, `mv` doesn't treat a path typed as `\folder\file` (rooted,
    but with no drive letter) as absolute

#### Quality

 -  Expand tests for Windows-specific behaviour (conflict recovery and
    interrupted operations now have integration tests)
 -  End-to-end tests cover `status`, `add`, `commit`, `stash`, `clean`,
    `branch`, `merge`, `rebase`, and `cherry-pick`; add them for the
    other commands (`pull` has no tests at all yet)
 -  Fix the typos "lmanage" (the `stash` summary in `main.go`) and
    "Shbow" (a comment in `internal/ui/conflicts.go`), and the old
    PowerShell-era names still in messages and comments (`gitadd`,
    `gitswitch`, `gitcommit`, `gitclean`, `gitbranch`, `-Amend`,
    `-Fixup`)
 -  Update out-of-date comments: file names that have since changed
    (`cherrypick.go`, `gitstate.go`), and `runMerge` and `runCherryPick`
    for what are now `RunMerge` and `RunCherryPick`
 -  `ParseLogLines` duplicates the parsing done by `ParseLogGraphLine`;
    merge them
 -  Remove the old, commented-out `applyHunkChoices` left in `hunks.go`,
    the commented-out function at the end of `log.go`, and the dead code
    in `branch.go` (a second `branchChoices` call) and `undo.go` (a
    `dir == ""` branch)
 -  Remove duplicates: `quoteArgs` (`ui.DisplayCommand`), `stashTruncate`
    (`ui.Truncate`; it also panics on a negative width), and
    `diffSplitPath`/`logSplitPath` (only the first handles backslashes)
 -  Commands shown for copying don't always paste back correctly:
    `DisplayCommand` and `quoteArgs` only quote arguments containing
    whitespace, so not `stash@{1}`, ones containing `'`, or empty ones;
    `quoteForDisplay` (`commit.go`) uses double quotes, inside which
    PowerShell and bash both expand `$`, and escapes `"` as `\"`, which
    PowerShell doesn't recognise

I don't have any plans to wrap Git's plumbing commands, `cat-file`, 
`hash-object`, `update-index`,`rev-parse`, and others, they are for scripts, 
not interactive use.