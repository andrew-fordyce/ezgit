# ezgit

### early draft state, i dont recommend using it just yet

Friendly, interactive git helpers. Go ports of my PowerShell scripts.

    ezgit init       turn a folder into a new repository, safely (not your home folder, not inside another repo; -b branch)
    ezgit clone      download a copy of a repository into a new folder (clone <url> [folder] [-b branch])
    ezgit status     where you are: branch, remote comparison, changed files, next steps
    ezgit switch     switch to a local or remote branch
    ezgit branch     create and switch to a new branch (-d deletes one, warning about commits only it has)
    ezgit rename     rename a local branch
    ezgit prune      remove selected local branches already merged into trunk
    ezgit add        pick which changed files to stage by ID  (1-3 5 ^2, a, n, s, q; -p: then pick hunks within them, s splits)
    ezgit unstage    pick staged files to remove from the index (-p: then pick hunks within them)
    ezgit rm         delete tracked files and stage that (--cached: stop tracking but keep them, and offer a .gitignore line)
    ezgit mv         rename or move a tracked file or folder and stage that (handles capital-letter-only renames on Windows)
    ezgit diff       select files and inspect their patches (--staged: just what you've staged; a1b2c3d..e4f5a6b or --commits: any two commits)
    ezgit log        browse commits or a file's history (--on main: another branch's history; -G "text": commits that added/removed it)
    ezgit show       one commit in full: who, when, message, files and changes
    ezgit stash      create and manage stashes
    ezgit clean      preview and remove untracked files
    ezgit undo       restore files, roll back a file, or undo a commit
    ezgit commit     create, amend, or fix up a commit (-a: pick files to stage first; -m "message")
    ezgit merge      check for drift, or preview and merge a branch (--squash, --continue, --abort)
    ezgit fetch      download new commits from a remote and show what changed
    ezgit push       preview and upload your branch's commits (publishes new branches, --force)
    ezgit pull       fetch, preview and bring in your upstream's new commits (--rebase, --ff-only)
    ezgit rebase     replay your branch onto another, or tidy commits with -i (fold, drop, reword, move)
    ezgit cherry-pick  copy chosen commits from another branch onto yours (--from, -x, --continue, --skip, --abort)
    ezgit blame      who last changed each line of a file, then see those commits (-L 10,40, --rev, -w)
    ezgit reflog     find "lost" commits and recover them or go back to anywhere you've been
    ezgit remote     list the remotes, or add one (remote add origin <url>)
    ezgit tag        list tags, or tag a commit to mark a release (tag v1.0 -m "First release")
    ezgit config     see and change common settings: name, email, pull.rebase, editor, line endings... (--local: this repo only)

## Files (all one Go package, so they share each other's functions)
    main.go         picks the command from the first argument
    common.go       colours, running git, status parsing, table renderer, prompt, ID-selection grammar
    gitinfo.go      shared remote, trunk, pushed-commit, and recent-log helpers
    <command>.go    one or more related ezgit commands
    term_notwindows.go / term_windows.go   switch on ANSI colour (the right one is chosen per OS automatically)

## Develop
    go build -o /tmp/ezgit . && cd ~/some/repo && /tmp/ezgit add
    go vet ./... && gofmt -l .

## Build
    go build -trimpath -ldflags="-s -w" -o ezgit .
    GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o ezgit.exe .

## Adding a command
Write `func runSomething(args []string) int` in its own file and add one line to `commands` in main.go.

Environment: NO_COLOR disables colour; NONSENSE_NO_TIPS hides the explanatory tips.

currently  in 0.1.0 state
