# ezgit

### early draft state, i dont recommend using it just yet

Friendly, interactive git helpers. Go ports of my PowerShell scripts.

    ezgit status     where you are: branch, remote comparison, changed files, next steps
    ezgit add        pick which changed files to stage by ID  (1-3 5 ^2, a, n, s, q)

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

-->

6. Commands that change files: <!-- commit, unstage, stash, clean, rm, mv, undo. -->
7. Remotes: <!-- init, --> clone, remote, tag, <!-- fetch, pull, push. --> 
8. Operations that can stop halfway

    Detect <!--a merge,--> rebase, cherry-pick or revert in progress (gitstate.go).
    Add the conflict advice (conflicts.go).
    Then build <!--merge,--> cherry-pick, rebase and reflog.

9. Last and hardest: hunks and patches for add -p and unstage -p (gitpatch.go and hunkpick.go).
10. sort out the undo structure, back when i wrote the powershell, i rolled together all the undo
  options into one lump, but i think splitting out revert and reset would be better, i could still 
  wrap them in a helpful undo function that still controls the flow and picks files

Suggested order

<!--
    The minimum that runs: main.go picks a command, a git() helper runs Git, and preflight() checks you're inside a repository.
    First data structure, ezgit status: the entry struct and parseStatus, coloured output, then tables. Write your first table-driven test.
    Keyboard input, ezgit add: prompt, then the "1-3 5 ^2" grammar. It's small, tricky and fully testable, so copy its tests first and write code until they pass.
    Flags: flagsFor, parseFlags and --no-tip.
    branching: branch/switch
-->
    Commands that only read: diff
    
    then do show, blame.
    Commands that change files: <!-- commit, --> unstage, stash, clean, rm, mv, undo.
    Remotes: init, clone, remote, tag, fetch, pull, push.
    Operations that can stop halfway: detecting a merge or rebase in progress and the conflict advice, then merge, cherry-pick, rebase, reflog.
    Last and hardest: hunks and patches for add -p and unstage -p.
    also log -G and log -g

