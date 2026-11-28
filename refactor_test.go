package main

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestGitCommandBuildsExpectedArguments(t *testing.T) {
	t.Run("without repository root", func(t *testing.T) {
		cmd := gitCommand("", "status", "--short")
		want := []string{"git", "status", "--short"}
		if !reflect.DeepEqual(cmd.Args, want) {
			t.Fatalf("gitCommand() args = %#v, want %#v", cmd.Args, want)
		}
	})

	t.Run("with repository root", func(t *testing.T) {
		cmd := gitCommand("repo", "status", "--short")
		want := []string{"git", "-C", "repo", "status", "--short"}
		if !reflect.DeepEqual(cmd.Args, want) {
			t.Fatalf("gitCommand() args = %#v, want %#v", cmd.Args, want)
		}
	})
}

func TestStashPushArgs(t *testing.T) {
	got := stashPushArgs(true, true, "save work", []string{"src/a file.go", "README.md"})
	want := []string{
		"stash", "push", "-u", "--keep-index", "-m", "save work",
		"--", "src/a file.go", "README.md",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stashPushArgs() = %#v, want %#v", got, want)
	}

	got = buildStashPushArgs(true, true, "save work", nil, true, true)
	want = []string{"stash", "push", "-m", "save work", "-u", "--keep-index"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildStashPushArgs() = %#v, want %#v", got, want)
	}
}

func TestPickIndex(t *testing.T) {
	t.Run("blank selects the default", func(t *testing.T) {
		setMockStdin(t, "\n")
		index, reason, ok := pickIndex(pickerConfig{
			prompt:       "Pick",
			defaultIndex: 1,
			count:        3,
		})
		if index != 1 || reason != "" || !ok {
			t.Fatalf("pickIndex() = (%d, %q, %t), want (1, empty, true)", index, reason, ok)
		}
	})

	t.Run("numeric input becomes zero based", func(t *testing.T) {
		setMockStdin(t, "3\n")
		index, reason, ok := pickIndex(pickerConfig{prompt: "Pick", count: 3})
		if index != 2 || reason != "" || !ok {
			t.Fatalf("pickIndex() = (%d, %q, %t), want (2, empty, true)", index, reason, ok)
		}
	})

	t.Run("invalid input returns a reason", func(t *testing.T) {
		setMockStdin(t, "abc\n")
		index, reason, ok := pickIndex(pickerConfig{prompt: "Pick", count: 3})
		if index != -1 || reason == "" || ok {
			t.Fatalf("pickIndex() = (%d, %q, %t), want (-1, reason, false)", index, reason, ok)
		}
	})
}

func TestNumstatRenameTextOnlyResolvedWithoutZ(t *testing.T) {
	// Newline output uses "old => new" rename text, which must be resolved.
	got := parseGitNumstatZ("1\t1\tdir/{old => new}/file.go\n")
	if len(got) != 1 || got[0].path != "dir/new/file.go" {
		t.Fatalf("newline numstat = %#v", got)
	}
	// -z output gives exact paths, so a file literally named "a => b.txt" is kept as-is.
	got = parseGitNumstatZ("2\t0\ta => b.txt\x00")
	if len(got) != 1 || got[0].path != "a => b.txt" {
		t.Fatalf("-z numstat = %#v", got)
	}
}

func TestRenderTableModel(t *testing.T) {
	output := captureOutput(t, func() {
		renderTable(makeTable("Branches", []string{"Name"}, [][]cell{
			{{text: "main"}},
		}, true))
	})
	if !strings.Contains(output, "ID") || !strings.Contains(output, "main") {
		t.Fatalf("renderTable() output = %q, want indexed branch table", output)
	}
}

func TestParseGitRemotes(t *testing.T) {
	raw := "origin\thttps://example.com/a.git (fetch)\r\n" +
		"origin\tgit@example.com:a.git (push)\n" +
		"upstream\thttps://example.com/u.git (fetch) [blob:none]\n" +
		"upstream\thttps://example.com/u.git (push)\n" +
		"bare\n"
	got := parseGitRemotes(raw)
	want := []remoteInfo{
		{name: "origin", fetchURL: "https://example.com/a.git", pushURL: "git@example.com:a.git"},
		{name: "upstream", fetchURL: "https://example.com/u.git", pushURL: "https://example.com/u.git"},
		{name: "bare"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseGitRemotes() = %#v, want %#v", got, want)
	}
	if names := remoteNames(got); !reflect.DeepEqual(names, []string{"origin", "upstream", "bare"}) {
		t.Fatalf("remoteNames() = %#v", names)
	}
}

func TestPickDefaultRemote(t *testing.T) {
	cases := []struct {
		name    string
		remotes []remoteInfo
		want    string
	}{
		{"origin keeps its real spelling", []remoteInfo{{name: "upstream"}, {name: "Origin"}}, "Origin"},
		{"sole remote", []remoteInfo{{name: "upstream"}}, "upstream"},
		{"several without origin", []remoteInfo{{name: "a"}, {name: "b"}}, "origin"},
		{"no remotes", nil, "origin"},
	}
	for _, c := range cases {
		if got := pickDefaultRemote(c.remotes); got != c.want {
			t.Errorf("%s: pickDefaultRemote() = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCommitLogArgsMatchParser(t *testing.T) {
	args := commitLogArgs()
	if args[0] != "--format="+commitLogFormat || !strings.Contains(strings.Join(args, " "), "--decorate=short") {
		t.Fatalf("commitLogArgs() = %#v", args)
	}
	line := "abc1234::2024-01-02 03:04:05::Ann:: (HEAD -> main)::fix: a::b"
	commits := parseLogLines([]string{line}, nil)
	if len(commits) != 1 || commits[0].hash != "abc1234" || commits[0].message != "fix: a::b" {
		t.Fatalf("parseLogLines() = %#v", commits)
	}
}
func TestParseUpstreamTrack(t *testing.T) {
	cases := []struct {
		track         string
		ahead, behind int
		gone          bool
	}{
		{"[ahead 2, behind 1]", 2, 1, false},
		{"[behind 3]", 0, 3, false},
		{"[gone]", 0, 0, true},
		{"", 0, 0, false},
	}
	for _, c := range cases {
		ahead, behind, gone := parseUpstreamTrack(c.track)
		if ahead != c.ahead || behind != c.behind || gone != c.gone {
			t.Errorf("parseUpstreamTrack(%q) = %d, %d, %v", c.track, ahead, behind, gone)
		}
	}
}

func TestReadRebaseProgress(t *testing.T) {
	gitDir := t.TempDir()
	dir := filepath.Join(gitDir, "rebase-merge")
	files := map[string]string{"interactive": "", "onto": "abc123\n", "head-name": "refs/heads/feature/x\n", "msgnum": "3\n", "end": "7\n"}
	for name, content := range files {
		writeRepoFile(t, dir, name, content)
	}
	got := readRebaseProgress(gitDir)
	want := &rebaseProgress{interactive: true, onto: "abc123", headName: "feature/x", step: 3, total: 7}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("readRebaseProgress() = %#v, want %#v", got, want)
	}

	// rebase-apply with "applying" belongs to `git am`, not a rebase.
	amDir := t.TempDir()
	writeRepoFile(t, filepath.Join(amDir, "rebase-apply"), "applying", "")
	if got := readRebaseProgress(amDir); got != nil {
		t.Fatalf("readRebaseProgress() during git am = %#v, want nil", got)
	}
}

func TestParseGitRefs(t *testing.T) {
	line := func(fields ...string) string { return strings.Join(fields, "\x00") }
	raw := strings.Join([]string{
		line("refs/heads/main", "main", "aaa", "commit", "", "2024-01-02T03:04:05+13:00", "*", "", "origin/main", "[ahead 2, behind 1]", "", "", "", "Fix bug"),
		line("refs/remotes/origin/feature/x", "origin/feature/x", "bbb", "commit", "", "2024-01-01T00:00:00Z", " ", "", "", "", "", "", "", "Add x"),
		line("refs/tags/v1.0", "v1.0", "ttt", "tag", "ccc", "2024-02-03T04:05:06Z", " ", "", "", "", "Ann", "<ann@example.com>", "2024-02-03T04:05:06Z", "Release 1.0"),
	}, "\n") + "\n"
	refs := parseGitRefs(raw)
	if len(refs) != 3 {
		t.Fatalf("parseGitRefs() returned %d refs, want 3", len(refs))
	}
	local, remote, tag := refs[0], refs[1], refs[2]
	if local.kind != refLocal || !local.current || local.tracking != (trackingInfo{upstream: "origin/main", ahead: 2, behind: 1}) {
		t.Errorf("local ref = %#v", local)
	}
	if remote.kind != refRemote || remote.remote != "origin" || remote.branchName() != "feature/x" {
		t.Errorf("remote ref = %#v", remote)
	}
	if item := remote.toBranchItem(); item.ref != "origin/feature/x" || item.name != "feature/x" || item.kind != "Remote" {
		t.Errorf("toBranchItem() = %#v", item)
	}
	if tag.kind != refTag || !tag.annotated || tag.hash != "ttt" || tag.target != "ccc" ||
		tag.tagger.name != "Ann" || tag.tagger.email != "ann@example.com" || tag.subject != "Release 1.0" {
		t.Errorf("tag ref = %#v", tag)
	}
}

func TestParseCommitDetail(t *testing.T) {
	raw := strings.Join([]string{"fullhash", "abc", "p1 p2", "Ann", "ann@example.com", "2024-01-02T03:04:05+13:00",
		"Cid", "cid@example.com", "2024-01-03T00:00:00Z", "HEAD -> main", "Merge it", "Body a::b\n\nmore\n\n"}, "\x00")
	got, ok := parseCommitDetail(raw)
	if !ok {
		t.Fatal("parseCommitDetail() failed")
	}
	if got.hash != "fullhash" || !got.isMerge() || got.author.email != "ann@example.com" ||
		got.committer.name != "Cid" || got.body != "Body a::b\n\nmore" || got.author.when.Year() != 2024 {
		t.Fatalf("parseCommitDetail() = %#v", got)
	}
	if s := got.summary(); s.hash != "abc" || s.message != "Merge it" || s.author != "Ann" {
		t.Fatalf("summary() = %#v", s)
	}
}

func TestParseUnifiedDiff(t *testing.T) {
	raw := `diff --git a/src/app.go b/src/app.go
index 111..222 100644
--- a/src/app.go
+++ b/src/app.go
@@ -1,2 +1,2 @@ func main() {
 keep
--- not a header
+added
@@ -10 +10,2 @@
-old
\ No newline at end of file
+new
+more
diff --git a/old name.txt b/new name.txt
similarity index 100%
rename from old name.txt
rename to new name.txt
diff --git a/img.png b/img.png
index 1..2 100644
Binary files a/img.png and b/img.png differ
diff --git a/gone.txt b/gone.txt
deleted file mode 100644
--- a/gone.txt
+++ /dev/null
@@ -1 +0,0 @@
-bye
diff --git "a/caf\303\251.txt" "b/caf\303\251.txt"
--- "a/caf\303\251.txt"
+++ "b/caf\303\251.txt"
@@ -0,0 +1 @@
+hi
`
	files := parseUnifiedDiff(raw)
	if len(files) != 5 {
		t.Fatalf("parseUnifiedDiff() returned %d files, want 5", len(files))
	}

	app := files[0]
	if app.path != "src/app.go" || len(app.hunks) != 2 || app.hunks[0].section != "func main() {" {
		t.Fatalf("app patch = %#v", app)
	}
	wantFirst := []diffLine{
		{kind: lineContext, text: "keep", oldNo: 1, newNo: 1},
		{kind: lineRemoved, text: "-- not a header", oldNo: 2},
		{kind: lineAdded, text: "added", newNo: 2},
	}
	if !reflect.DeepEqual(app.hunks[0].lines, wantFirst) {
		t.Errorf("first hunk = %#v", app.hunks[0].lines)
	}
	wantSecond := []diffLine{
		{kind: lineRemoved, text: "old", oldNo: 10, noNewline: true},
		{kind: lineAdded, text: "new", newNo: 10},
		{kind: lineAdded, text: "more", newNo: 11},
	}
	if !reflect.DeepEqual(app.hunks[1].lines, wantSecond) {
		t.Errorf("second hunk = %#v", app.hunks[1].lines)
	}

	if files[1].path != "new name.txt" || files[1].orig != "old name.txt" || len(files[1].hunks) != 0 {
		t.Errorf("rename patch = %#v", files[1])
	}
	if files[2].path != "img.png" || !files[2].binary {
		t.Errorf("binary patch = %#v", files[2])
	}
	if files[3].path != "gone.txt" || len(files[3].hunks) != 1 || files[3].hunks[0].lines[0].oldNo != 1 {
		t.Errorf("deleted patch = %#v", files[3])
	}
	if files[4].path != "café.txt" || files[4].hunks[0].lines[0].newNo != 1 {
		t.Errorf("quoted patch = %#v", files[4])
	}
}

func TestRebaseTodoRoundTrip(t *testing.T) {
	raw := "# comment\np abc111 First\nfixup -C def222 Second message\nexec go test ./...\nbreak\n\ndrop 999aaa\n"
	items := parseRebaseTodo(raw)
	want := []rebaseTodoItem{
		{action: "pick", hash: "abc111", subject: "First"},
		{action: "fixup", option: "-C", hash: "def222", subject: "Second message"},
		{action: "exec", arg: "go test ./..."},
		{action: "break"},
		{action: "drop", hash: "999aaa"},
	}
	if !reflect.DeepEqual(items, want) {
		t.Fatalf("parseRebaseTodo() = %#v", items)
	}
	wantText := "pick abc111 First\nfixup -C def222 Second message\nexec go test ./...\nbreak\ndrop 999aaa\n"
	if got := formatRebaseTodo(items); got != wantText {
		t.Fatalf("formatRebaseTodo() = %q, want %q", got, wantText)
	}
}

func TestParseBlamePorcelain(t *testing.T) {
	raw := "aaaa 1 1 2\nauthor Ann\nauthor-mail <ann@example.com>\nauthor-time 1700000000\nauthor-tz +1300\n" +
		"committer Ann\ncommitter-mail <ann@example.com>\ncommitter-time 1700000000\ncommitter-tz +1300\n" +
		"summary First\nboundary\nfilename a.txt\n\tline one\n" +
		"aaaa 2 2\n\tline two\n" +
		"bbbb 5 3 1\nauthor Bob\nauthor-mail <bob@example.com>\nauthor-time 1700003600\nauthor-tz -0530\n" +
		"committer Bob\ncommitter-mail <bob@example.com>\ncommitter-time 1700003600\ncommitter-tz -0530\n" +
		"summary Second\nprevious aaaa a.txt\nfilename old.txt\n\tline three\n"
	lines := parseBlamePorcelain(raw)
	if len(lines) != 3 {
		t.Fatalf("parseBlamePorcelain() returned %d lines, want 3", len(lines))
	}
	if lines[0].commit != lines[1].commit || !lines[0].commit.boundary || lines[1].filename != "a.txt" || lines[1].text != "line two" {
		t.Errorf("first commit lines = %#v, %#v", lines[0], lines[1])
	}
	third := lines[2]
	_, offset := third.commit.author.when.Zone()
	if third.commit.author.name != "Bob" || third.commit.author.email != "bob@example.com" || third.filename != "old.txt" ||
		third.origLine != 5 || third.finalLine != 3 || third.commit.author.when.Unix() != 1700003600 || offset != -(5*3600+30*60) {
		t.Errorf("third line = %#v (commit %#v)", third, third.commit)
	}
}

func TestGitStateReadersInTempRepo(t *testing.T) {
	dir := initTempRepo(t)

	if branch := checkedOutBranch(dir); branch != "main" {
		t.Fatalf("checkedOutBranch() = %q, want main", branch)
	}
	head := readHead(dir)
	if head.branch != "main" || head.detached || head.unborn || head.hash == "" {
		t.Fatalf("readHead() = %#v", head)
	}
	state, ok := readRepoState(dir)
	if !ok || state.operation() != "" || state.gitDir == "" {
		t.Fatalf("readRepoState() = %#v, %v", state, ok)
	}
	if tracking := readTracking(dir, ""); tracking.hasUpstream() {
		t.Fatalf("readTracking() = %#v, want no upstream", tracking)
	}
	if conflicts, ok := unmergedPaths(dir); !ok || len(conflicts) != 0 {
		t.Fatalf("unmergedPaths() = %#v, %v", conflicts, ok)
	}

	if _, ok := git(dir, "tag", "-a", "v1", "-m", "release one"); !ok {
		t.Fatal("git tag failed")
	}
	tags, ok := listTags(dir)
	if !ok || len(tags) != 1 {
		t.Fatalf("listTags() = %#v, %v", tags, ok)
	}
	if tag := tags[0]; !tag.annotated || tag.target != head.hash || tag.tagger.name != "Test User" || tag.subject != "release one" {
		t.Fatalf("tag = %#v", tag)
	}

	detail, ok := readCommitDetail(dir, "v1")
	if !ok || detail.hash != head.hash || detail.subject != "initial commit" || len(detail.parents) != 0 {
		t.Fatalf("readCommitDetail() = %#v, %v", detail, ok)
	}
	if len(detail.files) != 1 || detail.files[0].path != "README.md" || detail.files[0].code != "A" || detail.files[0].ins != 1 {
		t.Fatalf("commit files = %#v", detail.files)
	}

	blame, ok := blameFile(dir, blameRequest{path: "README.md"})
	if !ok || len(blame) != 1 || blame[0].text != "# Hello" || blame[0].commit.summary != "initial commit" {
		t.Fatalf("blameFile() = %#v, %v", blame, ok)
	}

	// Leave a fake rebase in progress to check readRepoState picks it up.
	writeRepoFile(t, filepath.Join(state.gitDir, "rebase-merge"), "msgnum", "1\n")
	if state, _ := readRepoState(dir); state.operation() != "rebase" {
		t.Fatalf("operation() = %q, want rebase", state.operation())
	}
}

func TestOperationStepHints(t *testing.T) {
	cases := []struct {
		op                   gitOperation
		finish, cancel, skip string
	}{
		{opMerge, "ezgit merge --continue", "ezgit merge --abort", ""},
		{opRebase, "ezgit rebase --continue", "ezgit rebase --abort", "ezgit rebase --skip"},
		{opCherryPick, "ezgit cherry-pick --continue", "ezgit cherry-pick --abort", "ezgit cherry-pick --skip"},
		{opRevert, "git revert --no-edit --continue", "git revert --abort", "git revert --skip"},
		{opBisect, "", "git bisect reset", ""},
		{opNone, "", "", ""},
	}
	for _, c := range cases {
		s := c.op.steps()
		if s.continueHint() != c.finish || s.abortHint() != c.cancel || s.skipHint() != c.skip {
			t.Errorf("%q hints = %q, %q, %q", c.op, s.continueHint(), s.abortHint(), s.skipHint())
		}
	}
	if got := opMerge.steps().continueArgs; !reflect.DeepEqual(got, []string{"commit", "--no-edit"}) {
		t.Errorf("merge continueArgs = %#v", got)
	}
}

func TestOperationRequestArgs(t *testing.T) {
	cases := []struct {
		name string
		got  []string
		want []string
	}{
		{"rebase onto upstream", rebaseRequest{upstream: "origin/main"}.args(), []string{"rebase", "origin/main"}},
		{"rebase everything", rebaseRequest{interactive: true, autosquash: true, onto: "main", upstream: "base"}.args(),
			[]string{"rebase", "--interactive", "--autosquash", "--onto", "main", "base"}},
		{"rebase from the first commit", rebaseRequest{interactive: true, autostash: true, root: true, upstream: "ignored"}.args(),
			[]string{"rebase", "--interactive", "--autostash", "--root"}},
		{"cherry-pick plain", cherryPickRequest{commits: []string{"abc", "def"}}.args(), []string{"cherry-pick", "abc", "def"}},
		{"cherry-pick merge", cherryPickRequest{commits: []string{"abc"}, recordOrigin: true, noCommit: true, mainline: 1}.args(),
			[]string{"cherry-pick", "-x", "--no-commit", "-m", "1", "abc"}},
		{"blame working tree", blameRequest{path: "a b.go"}.args(), []string{"blame", "--porcelain", "--", "a b.go"}},
		{"blame range", blameRequest{revision: "v1", path: "x.go", lineStart: 5, lineEnd: 9, ignoreWhitespace: true, detectMoves: true}.args(),
			[]string{"blame", "--porcelain", "-w", "-M", "-C", "-L", "5,9", "v1", "--", "x.go"}},
		{"blame to end", blameRequest{path: "x.go", lineStart: 3}.args(), []string{"blame", "--porcelain", "-L", "3,", "--", "x.go"}},
		{"blame from top", blameRequest{path: "x.go", lineEnd: 4}.args(), []string{"blame", "--porcelain", "-L", "1,4", "--", "x.go"}},
	}
	for _, c := range cases {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: args = %#v, want %#v", c.name, c.got, c.want)
		}
	}
	if p := (cherryPickRequest{}).problem(); p == "" {
		t.Error("cherry-pick with no commits should be a problem")
	}
	if p := (cherryPickRequest{commits: []string{"a"}, mainline: -1}).problem(); p == "" {
		t.Error("negative mainline should be a problem")
	}
}

func TestParseGitCherry(t *testing.T) {
	got := parseGitCherry("+ aaa Add thing\n- bbb Fix  spacing\nnoise\n\n")
	want := []cherryCommit{{hash: "aaa", subject: "Add thing"}, {hash: "bbb", subject: "Fix  spacing", applied: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseGitCherry() = %#v, want %#v", got, want)
	}
}

func TestParseSavedTodoLists(t *testing.T) {
	got := parseRebaseTodo("pick 1a2b # Fix typo\nrevert 3c4d Undo thing\n")
	want := []rebaseTodoItem{{action: "pick", hash: "1a2b", subject: "Fix typo"}, {action: "revert", hash: "3c4d", subject: "Undo thing"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseRebaseTodo() = %#v, want %#v", got, want)
	}
}

func TestGroupBlame(t *testing.T) {
	a, b := &blameCommit{hash: "aaa"}, &blameCommit{hash: strings.Repeat("0", 40)}
	lines := []blameLine{{commit: a, finalLine: 1}, {commit: a, finalLine: 2}, {commit: b, finalLine: 3}, {commit: a, finalLine: 4}, {commit: a, finalLine: 7}}
	blocks := groupBlame(lines)
	var spans [][2]int
	for _, blk := range blocks {
		spans = append(spans, [2]int{blk.startLine, blk.endLine})
	}
	if want := [][2]int{{1, 2}, {3, 3}, {4, 4}, {7, 7}}; !reflect.DeepEqual(spans, want) {
		t.Fatalf("groupBlame() spans = %v, want %v", spans, want)
	}
	if len(blocks[0].lines) != 2 || blocks[1].commit != b {
		t.Fatalf("groupBlame() blocks = %#v", blocks)
	}
	if a.isUncommitted() || !b.isUncommitted() || (&blameCommit{}).isUncommitted() {
		t.Error("isUncommitted() gave the wrong answer")
	}
}

func TestRebaseStoppedOnConflict(t *testing.T) {
	dir := initTempRepo(t)
	mergeGit(t, dir, "switch", "-c", "feature")
	commitMergeFile(t, dir, "one.txt", "one\n", "f1")
	commitMergeFile(t, dir, "clash.txt", "feature\n", "f2 clash")
	stopped := mergeGit(t, dir, "rev-parse", "HEAD")
	short := mergeGit(t, dir, "rev-parse", "--short", "HEAD")
	commitMergeFile(t, dir, "three.txt", "three\n", "f3")
	mergeGit(t, dir, "switch", "main")
	commitMergeFile(t, dir, "clash.txt", "main\n", "main clash")
	mergeGit(t, dir, "switch", "feature")

	if base, ok := mergeBase(dir, "main", "feature"); !ok || base == "" {
		t.Fatalf("mergeBase() = %q, %v", base, ok)
	}
	if _, ok := git(dir, rebaseRequest{upstream: "main"}.args()...); ok {
		t.Fatal("expected the rebase to stop on a conflict")
	}
	t.Cleanup(func() { git(dir, "rebase", "--abort") })

	state, _ := readRepoState(dir)
	if state.operation() != opRebase || state.rebase.current != stopped || state.rebase.step != 2 || state.rebase.total != 3 {
		t.Fatalf("rebase state = %#v", state.rebase)
	}
	done, remaining := readRebaseSteps(state.gitDir)
	if len(done) != 2 || done[1].subject != "f2 clash" || len(remaining) != 1 || remaining[0].subject != "f3" {
		t.Fatalf("readRebaseSteps() = %#v, %#v", done, remaining)
	}

	var shown bool
	out := captureOutput(t, func() { shown = showConflicts(dir, opRebase, "") })
	for _, want := range []string{"clash.txt", "commit 2 of 3", ">>>>>>> " + short + " (f2 clash)", "ezgit rebase --continue", "ezgit rebase --skip", "ezgit rebase --abort"} {
		if !shown || !strings.Contains(out, want) {
			t.Errorf("showConflicts() output is missing %q:\n%s", want, out)
		}
	}
	out = captureOutput(t, func() { shown = refuseDuringOperation(dir, "pulling") })
	if shown || !strings.Contains(out, "a rebase is in progress") || !strings.Contains(out, "before pulling") {
		t.Errorf("refuseDuringOperation() = %v:\n%s", shown, out)
	}
}

func TestCherryPickSequenceOutlastsCommit(t *testing.T) {
	dir := initTempRepo(t)
	mergeGit(t, dir, "switch", "-c", "feature")
	commitMergeFile(t, dir, "one.txt", "one\n", "c1")
	commitMergeFile(t, dir, "clash.txt", "feature\n", "c2 clash")
	commitMergeFile(t, dir, "three.txt", "three\n", "c3")
	mergeGit(t, dir, "switch", "main")
	commitMergeFile(t, dir, "clash.txt", "main\n", "main clash")

	cherries, ok := listCherries(dir, "main", "feature")
	if !ok || len(cherries) != 3 || cherries[0].subject != "c1" || cherries[0].applied {
		t.Fatalf("listCherries() = %#v, %v", cherries, ok)
	}
	if _, ok := git(dir, cherryPickRequest{commits: []string{"main..feature"}}.args()...); ok {
		t.Fatal("expected the cherry-pick to stop on a conflict")
	}
	t.Cleanup(func() { git(dir, "cherry-pick", "--abort") })

	state, _ := readRepoState(dir)
	if state.operation() != opCherryPick || !state.cherryPicking || state.sequence == nil ||
		len(state.sequence.remaining) != 2 || state.sequence.remaining[0].subject != "c2 clash" {
		t.Fatalf("cherry-pick state = %#v (sequence %#v)", state, state.sequence)
	}

	// committing the fix yourself removes CHERRY_PICK_HEAD, but c3 is still waiting
	writeRepoFile(t, dir, "clash.txt", "both\n")
	mergeGit(t, dir, "add", "clash.txt")
	mergeGit(t, dir, "commit", "--no-edit")
	state, _ = readRepoState(dir)
	if state.cherryPicking || state.operation() != opCherryPick {
		t.Fatalf("after commit: state = %#v", state)
	}
	out := captureOutput(t, func() { refuseDuringOperation(dir, "starting a merge") })
	if !strings.Contains(out, "a cherry-pick is in progress") || !strings.Contains(out, "git cherry-pick --continue") {
		t.Errorf("refuseDuringOperation() output:\n%s", out)
	}
}