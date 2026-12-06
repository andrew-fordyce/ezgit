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
`main.go` lists the commands, selects the one requested, and prints top level usage. 
Everything else lives under `internal/` and is split by responsibility

 - `internal/git` runs Git and makes sense of its output: starting processes,
   reading states, branches, commits, remotes, patches, and the state of an in-progress 
   rebase, merge, cherry-pick, or revert. Nothing here prints anything, or knows 
   anything about any particular command.
 - `internal/ui` is how things are shown to and asked of the user, coloured output, 
   tables, pickers, prompts, and rendering a Git command for display. Nothing here runs 
   Git.
 - `internal/commands` is one file per command, some related commands share files for now, 
   each exports a RunSomething(args []string) int, these wire the other two packages 
   together, reading state and running Git via `internal/git` and then showing the result 
   and corraling user input via `internal/ui`. `flags.go` and `preflight.go` fold shared 
   flag and safety check handling, `conflicts.go` holds the advice shown when an operation 
   stops on a conflict.

## To do
The everyday workflow from the Git cheat sheet
is covered. The goal is to eventually cover the rest of Git's commonly used
commands too.

#### Partially covered

 - `undo`: split into clearer `restore`, `reset`, and `revert` commands,
   keeping `undo` as the guided entry point that picks files and commits

#### Missing: everyday and intermediate

 
 - `config`: see and change common settings (name, email, `pull.rebase`,
   editor, line endings), with `--local` for this repository only
 - `grep`: search tracked files, optionally at another commit
 - `bisect`: guided binary search for the commit that introduced a bug
 - `worktree`: check out more than one branch at once in separate folders
 - `describe`: name a commit relative to the nearest tag
 - `mergetool` / `difftool`: open conflicts and diffs in an external tool

#### Missing: specialist

 - `submodule`: add, update, and inspect nested repositories
 - `sparse-checkout`: check out only part of a large repository
 - `archive`: export a commit as a zip or tar file
 - `format-patch` / `am`: send and apply commits as patch files
 - `range-diff`: compare two versions of a rebased branch
 - `notes`: attach notes to commits without changing them
 - `bundle`: move a repository offline as a single file
 - `maintenance` / `gc`: tidy and optimise the repository

#### Quality

 - Expand tests for interrupted operations, conflict recovery, and
   Windows-specific behaviour
 - Fix the typo in the `stash` summary in `main.go` ("lmanage")

I don't have any plans to wrap Git's plumbing commands, `cat-file`, 
`hash-object`, `update-index`,`rev-parse`, and others, they are for scripts, 
not interactive use.