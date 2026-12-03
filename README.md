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
    status.go       ezgit status
    add.go          ezgit add
    term_other.go / term_windows.go   switch on ANSI colour (the right one is chosen per OS automatically)
    tests/compare-add.sh   diffs PowerShell Add-GitChange against `ezgit add` across 23 scenarios

## Develop
    go build -o /tmp/ezgit . && cd ~/some/repo && /tmp/ezgit add
    go vet ./... && gofmt -l .

## Build
    go build -trimpath -ldflags="-s -w" -o ezgit .
    GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o ezgit.exe .

## Adding a command
Write `func runSomething(o options) int` in its own file and add one line to `commands` in main.go.

Environment: NO_COLOR disables colour; NONSENSE_NO_TIPS hides the explanatory tips.

currently  in 0.1.0 state

## to do

<!-- Completed items are commented out below. -->

start with one small working command rather than the data structures. 

Data structures are hard to design on their own, because you don't know which fields you'll need until a command needs them. 

git grew the same way: each command came first, and shared helpers were pulled out once a second command needed the same thing.

<!--
1. The minimum that runs
    Create go.mod and main.go: read the first word after ezgit and call the matching function.
    Write a git() helper that runs Git and returns its output and whether it worked, as in common.go.
    Add preflight() to check that you're inside a repository.
    You'll learn packages, functions that return two values, how Go handles errors, and os/exec for running programs.
2. data structure: ezgit status 
    Create the entry struct, and parseStatus to read git status --porcelain=v1 -z.
    Add coloured output (called it say), then the table renderer.
    Write the first table-driven test. The parser is a pure function, so it's the easiest thing to test.
3. Keyboard input: ezgit add
    Add prompt, then resolveSelection, which turns "1-3 5 ^2" into a list of IDs.
    That grammar is an ideal exercise: small, tricky and fully testable. Copy its tests from common_test.go first, then write code until they pass.
4. Flags: flagsFor, parseFlags and --no-tip.
5. Commands that only read
    diff: fileDelta and numstat.
    log: reading commits and dates. 
    branch and switch: gitRef and for-each-ref.
    show and blame.
6. Commands that change files: commit, unstage, stash, clean, rm, mv, undo.
7. Remotes: init, clone, remote, tag, fetch, pull, push.
8. Operations that can stop halfway
    Detect a merge,rebase, cherry-pick or revert in progress (gitstate.go).
    Add the conflict advice (conflicts.go).
    Then build merge,cherry-pick, rebase and reflog.
9. Last and hardest: hunks and patches for add -p and unstage -p (gitpatch.go and hunkpick.go).
-->
10. sort out the undo structure, back when i wrote the powershell, i rolled together all the undo
  options into one lump, but i think splitting out revert and reset would be better, i could still 
  wrap them in a helpful undo function that still controls the flow and picks files
<!-- 11. also log -G and log -g -->

