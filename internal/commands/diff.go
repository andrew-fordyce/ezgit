// diff.go - `ezgit diff`: list changed files, then show focused patches. Port of Show-GitDiff.ps1.
//
//	ezgit diff                  dirty tree: your uncommitted changes vs HEAD; clean tree: this branch vs the trunk
//	ezgit diff develop          this branch vs develop (from their merge-base: git diff develop...HEAD)
//	ezgit diff develop "*.sql"  ...only files whose path matches the filter (wildcards * ? [abc] work)
//	ezgit diff main --direct    compare the two branch tips (git diff main HEAD)
//	ezgit diff --fetch          fetch the target first
//	ezgit diff --untracked      include brand-new untracked files, diffed against an empty file
//	ezgit diff --no-list        skip the tables and prompt, and diff everything
//	ezgit diff --staged         only the changes you've staged: what your next commit will contain (also --cached)
//	ezgit diff --staged "*.go"  ...only staged files matching the filter
//	ezgit diff abc1234..def5678 compare any two commits with each other (git diff abc1234 def5678)
//	ezgit diff v1.0..           ...a missing end means HEAD, as in Git
//	ezgit diff --commits        pick the two commits from a list of recent ones (-n sets how many)
//
// At the file prompt, 'u' includes hidden untracked files and 'c' switches to another comparison point.
package commands

import (
	"ezgit/internal/git"
	"ezgit/internal/ui"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// diffSplitPath splits a repo-relative path into its file name and folder ("." for the repo root).
func diffSplitPath(p string) (name, dir string) {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:], p[:i]
	}
	return p, "."
}

// diffLike is PowerShell's `-like "*filter*"`: case-insensitive, with * ? [abc] wildcards.
func diffLike(s, filter string) bool {
	return psWildcard("*" + filter + "*").MatchString(s)
}

// filterDiffFiles keeps files whose path matches the text filter (PowerShell -like "*filter*"),
// matching the whole path at once so a filter like "src/main" can match "src/main.go".
func filterDiffFiles(files []git.FileDelta, filter string) []git.FileDelta {
	if strings.TrimSpace(filter) == "" {
		return files
	}
	var out []git.FileDelta
	for _, f := range files {
		if diffLike(f.Path, filter) {
			out = append(out, f)
		}
	}
	return out
}

// diffHunks prints a diff without its extended header (diff --git / index / --- / +++): the caller has
// already named the file. Binary files have no hunk, so their one-line notice is kept instead.
func diffHunks(raw string) {
	seen := false
	for _, line := range strings.Split(strings.TrimSuffix(raw, "\n"), "\n") {
		if seen {
			fmt.Println(line)
		} else if strings.Contains(line, "@@ ") {
			seen = true
			fmt.Println(line)
		} else if strings.Contains(line, "Binary files ") {
			fmt.Println(line)
		}
	}
}

// diffSuggestions lists comparison points that actually resolve in this repo, as "ref (why)" strings.
func diffSuggestions(root string) []string {
	abbrev := func(ref string) string {
		out, ok := git.Git(root, "rev-parse", "--abbrev-ref", ref)
		if !ok {
			return ""
		}
		return strings.TrimSpace(out)
	}
	trunk := ""
	if t := git.ResolveTrunk(root); t.Ok {
		trunk = t.RemoteName
	}
	parent := ""
	if git.RefExists(root, "HEAD~1") {
		parent = "HEAD~1"
	}
	tag, _ := git.Git(root, "describe", "--tags", "--abbrev=0")
	candidates := []struct{ ref, why string }{
		{trunk, "trunk"},
		{abbrev("@{u}"), "upstream"},
		{abbrev("@{-1}"), "previous branch"},
		{parent, "last commit"},
		{strings.TrimSpace(tag), "latest tag"},
	}
	out := []string{"HEAD (your uncommitted changes)"}
	seen := map[string]bool{}
	for _, c := range candidates {
		if c.ref == "" || seen[c.ref] {
			continue
		}
		seen[c.ref] = true
		out = append(out, c.ref+" ("+c.why+")")
	}
	return out
}

// diffComparison is everything derived from the chosen comparison point.
type diffComparison struct {
	scope, logArgs []string // git diff / git log arguments
	text           string   // scope as shown to the person
	title          string   // table titles
	dateHeader     string
	headline       string // for the announcement
	label          string // what tracked changes are compared against: HEAD or the target
	staged         bool   // only the staged changes (git diff --cached): what the next commit will contain
	commits        bool   // two saved commits compared with each other, so local edits play no part
}

// commitsComparison compares two commits directly (git diff from to): the files that differ
// between those two saved snapshots. Your uncommitted edits and untracked files are left out,
// because neither end of the comparison is your working folder.
func commitsComparison(from, to string) diffComparison {
	return diffComparison{scope: []string{from, to}, logArgs: []string{from + "..." + to}, text: from + " " + to,
		title: "Differences from " + from + " to " + to, dateHeader: "Latest Commit",
		headline: "commit " + from + " vs commit " + to, label: from + ".." + to, commits: true}
}

// diffShortName is how a commit is shown in diff's headings. A typed name (main, v1.0, HEAD~2) is
// kept; a long hash is shortened by git, which adds characters if 7 would match more than one commit.
func diffShortName(root, rev string) string {
	isHash := len(rev) > 12
	for _, r := range rev {
		if !strings.ContainsRune("0123456789abcdef", r) {
			isHash = false
		}
	}
	if !isHash {
		return rev
	}
	if out, ok := git.Git(root, "rev-parse", "--short", rev); ok && strings.TrimSpace(out) != "" {
		return strings.TrimSpace(out)
	}
	return rev
}

// diffCommitRange splits "from..to" into its two ends; ok is false if the text isn't a range.
// As in Git, a missing end means HEAD ("main.." is main..HEAD). Three dots means "since the
// branches split", which the normal branch comparison already does, so it isn't treated as a range.
func diffCommitRange(text string) (from, to string, ok bool) {
	if strings.Contains(text, "...") {
		return "", "", false
	}
	from, to, ok = strings.Cut(text, "..")
	if !ok {
		return "", "", false
	}
	if from == "" {
		from = "HEAD"
	}
	if to == "" {
		to = "HEAD"
	}
	return from, to, true
}

// diffPickCommits lists recent commits and asks for the two to compare: first the older ("from")
// one, then the newer ("to") one. ok is false if the person quit or git failed (code says which).
func diffPickCommits(root string, count int) (from, to string, code int, ok bool) {
	commits, good := git.RecentCommits(root, count, "", nil)
	if !good {
		return "", "", 1, false
	}
	if len(commits) < 2 {
		fmt.Println()
		fmt.Println("You need at least two commits to compare. Quitting.")
		fmt.Println()
		return "", "", 0, false
	}
	// the table lists newest first, so the default "from" is the second row and "to" the first
	fromIndex, reason, picked := ui.PickIndex(ui.PickerConfig{
		Prompt:       "Input the ID of the older commit to compare from, [blank] = 2, or 'q' to quit",
		DefaultIndex: 1, Count: len(commits)})
	if !picked {
		return "", "", diffPickQuit(reason), false
	}
	toIndex, reason, picked := ui.PickIndex(ui.PickerConfig{
		Prompt:       "Input the ID of the newer commit to compare to, [blank] = 1, or 'q' to quit",
		DefaultIndex: 0, Count: len(commits)})
	fmt.Println()
	if !picked {
		return "", "", diffPickQuit(reason), false
	}
	return commits[fromIndex].Hash, commits[toIndex].Hash, 0, true
}

// diffPickQuit explains why a commit pick stopped. A blank reason means the person chose to quit.
func diffPickQuit(reason string) int {
	if reason == "" {
		fmt.Println()
		fmt.Println("Quit.")
		fmt.Println()
		return 0
	}
	ui.ErrBlock("Error: " + reason + " Aborting.")
	return 1
}

// stagedComparison compares the staging area (index) with HEAD: exactly what `ezgit commit` would
// commit now. `--cached` is Git's older name for --staged; both mean the same.
func stagedComparison() diffComparison {
	return diffComparison{scope: []string{"--cached"}, text: "--cached", title: "Your staged changes (vs HEAD)",
		dateHeader: "Modified", headline: "your staged changes vs HEAD", label: "HEAD (staged changes only)", staged: true}
}

// diffComparisonFor converts the command choices into the Git revision range to compare.
func diffComparisonFor(working, direct bool, target string) diffComparison {
	switch {
	case working:
		return diffComparison{scope: []string{"HEAD"}, text: "HEAD", title: "Your uncommitted changes (vs HEAD)",
			dateHeader: "Modified", headline: "your uncommitted changes vs HEAD", label: "HEAD"}
	case direct:
		return diffComparison{scope: []string{target, "HEAD"}, logArgs: []string{target + "...HEAD"}, text: target + " HEAD",
			title: "Differences between HEAD and " + target, dateHeader: "Latest Commit",
			headline: "HEAD vs " + target + " (branch tips)", label: target}
	}
	return diffComparison{scope: []string{target + "...HEAD"}, logArgs: []string{target + "..HEAD"}, text: target + "...HEAD",
		title: "Changes on this branch vs " + target, dateHeader: "Latest Commit",
		headline: "this branch vs " + target, label: target}
}

// diffDiscover lists the tracked changes for the comparison and the untracked files. A branch comparison
// also overlays local changes (vs HEAD); as in the PowerShell version the later (local) status wins.
func diffDiscover(root string, cmp diffComparison, working bool) (tracked []git.FileDelta, untracked []string) {
	ui.Say("DarkGray", "Discovering changed files: git diff "+cmp.text+" --name-status")
	raw, _ := git.Git(root, append([]string{"diff", "--name-status", "-z"}, cmp.scope...)...)
	files := git.ParseGitNameStatusZ(raw)
	if !working && !cmp.commits {
		ui.Say("DarkGray", "Discovering local changes: git diff HEAD --name-status")
		local, _ := git.Git(root, "diff", "--name-status", "-z", "HEAD")
		files = append(files, git.ParseGitNameStatusZ(local)...)
	}
	index := map[string]int{}
	for _, f := range files {
		if i, ok := index[ui.Norm(f.Path)]; ok {
			tracked[i].Code = f.Code
			continue
		}
		index[ui.Norm(f.Path)] = len(tracked)
		tracked = append(tracked, git.FileDelta{Code: f.Code, Path: f.Path, Orig: f.Orig})
	}
	// staged changes are all tracked: a new file only counts once it has been staged. Two commits
	// are both saved snapshots, so a file that only exists in your working folder can't differ between them.
	if cmp.staged || cmp.commits {
		return tracked, nil
	}
	ui.Say("DarkGray", "Discovering untracked files: git ls-files --others --exclude-standard")
	out, _ := git.Git(root, "ls-files", "--others", "--exclude-standard", "-z")
	for _, p := range strings.Split(out, "\x00") {
		if strings.TrimSpace(p) != "" {
			untracked = append(untracked, p)
		}
	}
	return tracked, untracked
}

// diffLatestDates maps each path to its latest commit date in the log range (git log is newest first).
func diffLatestDates(raw string) map[string]time.Time {
	dates := map[string]time.Time{}
	var current time.Time
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if s, ok := strings.CutPrefix(line, "__DATE__"); ok {
			current = time.Time{}
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				current = t.Local()
			}
			continue
		}
		if current.IsZero() {
			continue
		}
		key := ui.Norm(strings.ReplaceAll(git.UnquoteGitPath(line), "\\", "/"))
		if _, seen := dates[key]; !seen {
			dates[key] = current
		}
	}
	return dates
}

// diffDecorate fills in the line counts, dates and display fields. Commit dates come from the log range;
// uncommitted mode (or a file with no commit in range) uses the file's mtime, or now for a deleted file.
func diffDecorate(root string, files []git.FileDelta, untracked []string, cmp diffComparison, working, quiet bool) {
	note := func(s string) {
		if !quiet {
			ui.Say("DarkGray", s)
		}
	}
	stats := map[string]git.FileDelta{}
	note("Retrieving line-change volume: git diff " + cmp.text + " --numstat")
	raw, _ := git.Git(root, append([]string{"diff", "--numstat", "-z"}, cmp.scope...)...)
	for _, d := range git.ParseGitNumstatZ(raw) {
		stats[ui.Norm(d.Path)] = d
	}
	if !working && !cmp.commits {
		note("Retrieving local line-change volume: git diff HEAD --numstat")
		local, _ := git.Git(root, "diff", "--numstat", "-z", "HEAD")
		for _, d := range git.ParseGitNumstatZ(local) {
			stats[ui.Norm(d.Path)] = d
		}
	}
	// untracked files have no diff against the branch, so measure each against an empty file (exit code 1
	// just means "different")
	isUntracked := map[string]bool{}
	for _, p := range untracked {
		isUntracked[ui.Norm(p)] = true
	}
	for _, f := range files {
		if !isUntracked[ui.Norm(f.Path)] {
			continue
		}
		if d, ok := git.UntrackedNumstat(root, f.Path); ok {
			stats[ui.Norm(f.Path)] = d
		}
	}
	dates := map[string]time.Time{}
	if !working {
		note("Retrieving commit history: git log " + strings.Join(cmp.logArgs, " ") + ` --format="__DATE__%aI" --name-only`)
		logArgs := append([]string{"-c", "core.quotePath=false", "log"}, cmp.logArgs...)
		out, _ := git.Git(root, append(logArgs, "--format=__DATE__%aI", "--name-only")...)
		dates = diffLatestDates(out)
	}
	for i := range files {
		f := &files[i]
		key := ui.Norm(f.Path)
		if d, ok := stats[key]; ok {
			f.Ins, f.Del, f.Binary = d.Ins, d.Del, d.Binary
		}
		f.FileName, f.Dir = diffSplitPath(f.Path)
		info, statErr := os.Stat(root + string(os.PathSeparator) + f.Path)
		if f.Code == "" {
			f.Code = "M"
			if statErr != nil {
				f.Code = "D"
			}
		}
		f.Status, f.StatusColor = ui.NameStatus(f.Code)
		switch d, ok := dates[key]; {
		case ok:
			f.Date = d
		case statErr == nil:
			f.Date = info.ModTime()
		default:
			f.Date = time.Now()
		}
	}
}

// diffSortFiles orders files by folder then name (case-insensitively), so IDs are stable.
func diffSortFiles(files []git.FileDelta) {
	sort.SliceStable(files, func(i, j int) bool {
		a, b := strings.ToLower(files[i].Dir), strings.ToLower(files[j].Dir)
		if a != b {
			return a < b
		}
		return strings.ToLower(files[i].FileName) < strings.ToLower(files[j].FileName)
	})
}

// diffLatest returns the newest known change date among the displayed files.
func diffLatest(files []git.FileDelta) time.Time {
	var latest time.Time
	for _, f := range files {
		if f.Date.After(latest) {
			latest = f.Date
		}
	}
	return latest
}

// diffDefaultIndices is the blank-input default: every file sharing the most recent date.
func diffDefaultIndices(files []git.FileDelta) []string {
	latest := diffLatest(files)
	var out []string
	for i, f := range files {
		if f.Date.Equal(latest) {
			out = append(out, strconv.Itoa(i+1))
		}
	}
	return out
}

// diffVolumeBar sizes a path's bar by its line-change volume relative to the busiest path, split into
// green insertions and red deletions. A path with only binary changes gets one neutral block per file.
func diffVolumeBar(ins, del, binaries, maxVolume, width int) (insLen, delLen, binLen int) {
	total := ins + del
	if total == 0 || maxVolume == 0 {
		return 0, 0, min(width, binaries)
	}
	filled := max(1, int(math.RoundToEven(float64(total)/float64(maxVolume)*float64(width))))
	insLen = int(math.RoundToEven(float64(filled) * float64(ins) / float64(total)))
	return insLen, filled - insLen, 0
}

// diffPathTable prints the compact path summary before individual file details.
func diffPathTable(files []git.FileDelta, cmp diffComparison) {
	const dateW, barW = 19, 20
	type group struct {
		name                    string
		count, ins, del, binary int
		latest                  time.Time
	}
	var groups []*group
	byName := map[string]*group{}
	pathW := 12
	for _, f := range files {
		g := byName[f.Dir]
		if g == nil {
			g = &group{name: f.Dir}
			byName[f.Dir] = g
			groups = append(groups, g)
		}
		g.count++
		g.ins += f.Ins
		g.del += f.Del
		if f.Binary {
			g.binary++
		}
		if f.Date.After(g.latest) {
			g.latest = f.Date
		}
		pathW = max(pathW, utf8.RuneCountInString(f.Dir))
	}
	sort.SliceStable(groups, func(i, j int) bool { return strings.ToLower(groups[i].name) < strings.ToLower(groups[j].name) })
	maxVolume := 0
	for _, g := range groups {
		maxVolume = max(maxVolume, g.ins+g.del)
	}
	overall := diffLatest(files)

	header := ui.Pad(cmp.dateHeader, dateW) + "   " + ui.Pad("Path", pathW) + "   " + ui.Pad("Files", 8) + "   " + ui.Pad("Volume", barW)
	sep := strings.Repeat("-", utf8.RuneCountInString(header))
	fmt.Println()
	fmt.Println(cmp.title + " by path:")
	ui.Say("DarkGray", sep)
	ui.Say("DarkGray", header)
	ui.Say("DarkGray", sep)
	for _, g := range groups {
		color := "Gray"
		if g.latest.Equal(overall) {
			color = "Cyan"
		}
		ui.SayInline(color, ui.Pad(g.latest.Format(git.LogDateLayout), dateW)+"   ")
		fmt.Print(ui.Pad(g.name, pathW) + "   " + ui.Pad(strconv.Itoa(g.count), 8) + "   ")
		insLen, delLen, binLen := diffVolumeBar(g.ins, g.del, g.binary, maxVolume, barW)
		ui.SayInline("Green", strings.Repeat("█", insLen))
		ui.SayInline("Gray", strings.Repeat("█", binLen))
		ui.SayInline("Red", strings.Repeat("█", delLen))
		fmt.Println()
	}
	ui.Say("DarkGray", sep)
}

// diffFileTable prints additions, deletions, and status for each changed file.
func diffFileTable(files []git.FileDelta, cmp diffComparison) {
	overall := diffLatest(files)
	rows := make([][]ui.Cell, len(files))
	for i, f := range files {
		dateColor := "Gray"
		if f.Date.Equal(overall) {
			dateColor = "Cyan"
		}
		plus, minus := strconv.Itoa(f.Ins), strconv.Itoa(f.Del)
		if f.Binary {
			plus, minus = "-", "-"
		}
		rows[i] = []ui.Cell{{f.Status, f.StatusColor}, {f.Date.Format(git.LogDateLayout), dateColor}, {f.FileName, ""},
			{plus, "DarkGray"}, {minus, "DarkGray"}, {f.Dir, ""}}
	}
	ui.Table(cmp.title+" by file:", []string{"Status", cmp.dateHeader, "File Name", "+", "-", "Path"}, rows, true)
}

// diffReadComparison asks for a new comparison point. status is keep, change, quit or error; HEAD means
// "my uncommitted work" (a HEAD...HEAD range would be empty).
func diffReadComparison(root string, suggestions []string) (status string, working bool, target string) {
	ui.Say("DarkGray", "Suggestions: "+strings.Join(suggestions, ", "))
	choice, ok := ui.Prompt("Input a branch or revision to compare against, [blank] = keep the current comparison, or 'q' to quit, and press enter")
	choice = strings.TrimSpace(choice)
	switch {
	case !ok || strings.EqualFold(choice, "q"):
		fmt.Println()
		return "quit", false, ""
	case choice == "":
		fmt.Println()
		return "keep", false, ""
	case choice == "HEAD":
		return "change", true, ""
	}
	if !git.IsCommit(root, choice) {
		ui.ErrBlock(fmt.Sprintf("Error: '%s' does not resolve to a commit. Aborting.", choice))
		return "error", false, ""
	}
	return "change", false, choice
}

// diffReview runs git diff for each selected file, echoing the real command first. A file with local
// changes is diffed vs HEAD; an untracked file against an empty file.
func diffReview(root string, files []git.FileDelta, cmp diffComparison, working bool) int {
	fmt.Println()
	fmt.Printf("Executing git diff for %d file(s)\n", len(files))
	fmt.Println()
	failed := 0
	for i, f := range files {
		label := "Git diff for: " + f.FileName
		bar := strings.Repeat("-", max(80, utf8.RuneCountInString(label)))
		// local edits only matter when one end of the comparison is your working folder
		local := ""
		if !cmp.commits {
			ui.Say("DarkGray", fmt.Sprintf("Checking for unsaved/staged changes in file %d of %d: git status -- \"%s\"", i+1, len(files), f.Path))
			local, _ = git.Git(root, "status", "--porcelain", "--", f.Path)
		}
		var args []string
		var note string
		switch {
		case cmp.commits:
			args = append(append([]string{"diff"}, cmp.scope...), "--", f.Path)
			note = "Showing the differences between the two commits"
		case cmp.staged:
			// only what's staged, even if the file has more (unstaged) edits on top
			args = []string{"diff", "--cached", "--", f.Path}
			note = "Showing staged changes vs last commit"
		case strings.HasPrefix(strings.TrimSpace(local), "??"):
			args = []string{"diff", "--no-index", "--", "/dev/null", f.Path}
			note = "New untracked file, showing its full contents as an addition"
		case strings.TrimSpace(local) != "":
			args = []string{"diff", "HEAD", "--", f.Path}
			note = "Showing local modifications vs last commit"
			if !working {
				ui.Say("Yellow", "Warning: Unsaved/staged changes detected, falling back to diff vs HEAD instead of vs the branch target")
			}
		default:
			args = append(append([]string{"diff"}, cmp.scope...), "--", f.Path)
			note = "No unsaved/staged changes, showing comparison"
		}
		ui.Say("DarkGray", note+": git "+strings.Join(args[:len(args)-1], " ")+" \""+f.Path+"\"")
		ui.Say("DarkGray", bar)
		fmt.Println(label)
		ui.Say("DarkGray", bar)
		out, exit := git.GitCode(root, append([]string{"-c", "color.diff=always"}, args...)...)
		// --no-index exits 1 when the files differ, which is the expected result for an untracked file
		if exit != 0 && !(args[1] == "--no-index" && exit == 1) {
			failed++
			ui.Say("Red", fmt.Sprintf("Error: git diff failed for '%s'.", f.Path))
		}
		diffHunks(out)
		ui.Say("DarkGray", bar)
		if i < len(files)-1 {
			fmt.Println()
		}
	}
	fmt.Println()
	if failed > 0 {
		ui.ErrBlock(fmt.Sprintf("Error: git diff failed for %d of %d file(s).", failed, len(files)))
		return 1
	}
	return 0
}

// runDiff parses diff options, discovers changes, and renders the interactive diff view.
func RunDiff(args []string) int {
	fs, o := flagsFor("diff", "[branch-target] [text-filter]")
	fetch := fs.Bool("fetch", false, "fetch the branch target before comparing (origin/x fetches x from origin; x fetches x from origin)")
	noList := fs.Bool("no-list", false, "skip the tables and prompt and diff every changed file")
	direct := fs.Bool("direct", false, "compare the branch tips (git diff target HEAD) instead of from the merge-base")
	untrackedFlag := fs.Bool("untracked", false, "also include untracked (new) files")
	var staged bool
	fs.BoolVar(&staged, "staged", false, "show only the staged changes: what your next commit will contain")
	fs.BoolVar(&staged, "cached", false, "same as --staged")
	pickCommits := fs.Bool("commits", false, "choose two commits from a list and compare them with each other")
	pickCount := fs.Int("n", 20, "how many recent commits to list for --commits")
	pos, code, ok := parseFlagsPos(fs, args, 2)
	if !ok {
		return code
	}
	target, filter := "", ""
	if len(pos) > 0 {
		target = pos[0]
	}
	if len(pos) > 1 {
		filter = pos[1]
	}
	// two commits compared with each other: "from..to" typed out, or picked from a list with --commits
	fromCommit, toCommit, isRange := diffCommitRange(target)
	commitsMode := isRange || *pickCommits
	switch {
	case *pickCommits && isRange:
		return usageError(*o, "give either a from..to range or --commits, not both")
	case commitsMode && (staged || *fetch || *direct || *untrackedFlag):
		return usageError(*o, "comparing two commits can't be combined with --staged, --fetch, --direct or --untracked")
	case *pickCount < 2 || *pickCount > 200:
		return usageError(*o, "-n must be between 2 and 200")
	}
	if (staged || *pickCommits) && filter == "" && target != "" {
		// with --staged or --commits there is no branch target, so a single word is the text filter
		target, filter = "", target
	} else if (staged || *pickCommits) && target != "" {
		return usageError(*o, "--staged and --commits don't take a branch target; give just a text filter")
	}
	if staged && (*fetch || *direct || *untrackedFlag) {
		return usageError(*o, "--staged compares your staged changes with HEAD, so it can't be used with --fetch, --direct or --untracked")
	}
	root := preflight()
	showTip(*o, "A diff shows the exact lines that differ between two points, like your branch and main.\n"+
		"This command lists which files changed and lets you pick one to view without typing out file paths by hand.\n"+
		"To compare any two commits, give a range like abc1234..def5678, or use --commits to pick them from a list.")

	if *pickCommits {
		var picked bool
		if fromCommit, toCommit, code, picked = diffPickCommits(root, *pickCount); !picked {
			return code
		}
	}
	if commitsMode {
		// ^{commit} accepts anything that leads to a commit (a hash, branch, tag, HEAD~2) and nothing else
		for _, rev := range []string{fromCommit, toCommit} {
			if !git.IsCommit(root, rev) {
				ui.ErrBlock(fmt.Sprintf("Error: could not find a commit called '%s'. Check the hash, branch or tag name (ezgit log lists commits). Aborting.", rev))
				return 1
			}
		}
		target = ""
	}

	// with no explicit target, a dirty tree defaults to your uncommitted edits (vs HEAD); a clean tree, or
	// --fetch/--direct, compares against the trunk. Uncommitted mode always includes untracked files, so
	// remember the person's own choice for when they switch away from it.
	untrackedRequested := *untrackedFlag
	includeUntracked := untrackedRequested
	explicit := target != "" || *fetch || *direct || staged || commitsMode
	working := staged // staged mode is a kind of "uncommitted changes" view: compared with HEAD
	if !explicit {
		ui.Say("DarkGray", "Checking working tree status: git status --porcelain")
		if s, _ := git.Git(root, "status", "--porcelain"); strings.TrimSpace(s) != "" {
			working, includeUntracked = true, true
		}
	}
	if !working && target == "" && !commitsMode {
		t := git.ResolveTrunk(root)
		if !t.Ok {
			ui.ErrBlock("Error: could not determine a trunk branch. " + t.Err + " Specify a branch target and try again. Aborting.")
			return 1
		}
		target = t.RemoteName
	}

	var (
		cmp         diffComparison
		tracked     []git.FileDelta
		untracked   []string
		suggestions []string
	)
	needsSetup := true
	for {
		if needsSetup {
			needsSetup = false
			if *fetch && !working {
				// need a fetch function here
			}
			if !working && !commitsMode {
				if !git.IsCommit(root, target) {
					ui.ErrBlock(fmt.Sprintf("Error: Branch target '%s' does not exist. Aborting.", target))
					return 1
				}
			}
			cmp = diffComparisonFor(working, *direct, target)
			if staged {
				cmp = stagedComparison()
			}
			if commitsMode {
				cmp = commitsComparison(diffShortName(root, fromCommit), diffShortName(root, toCommit))
			}
			reason := "Comparing against " + cmp.label
			if commitsMode {
				reason = "Comparing two commits; your uncommitted changes are not included"
			} else if !explicit && working {
				reason = "Uncommitted changes found in your working tree, defaulting to a comparison against HEAD"
			} else if !explicit {
				reason = "No uncommitted changes, defaulting to a comparison against the trunk, " + target
			}
			fmt.Println()
			ui.Say("Gray", reason+".")
			ui.Say("DarkGray", "Comparing "+cmp.headline+": git diff "+cmp.text)
			tracked, untracked = diffDiscover(root, cmp, working)
		}

		files := append([]git.FileDelta(nil), tracked...)
		if includeUntracked {
			for _, p := range untracked {
				files = append(files, git.FileDelta{Code: "A", Path: p})
			}
		}
		hidden := !includeUntracked && len(untracked) > 0
		hasFiles := len(files) > 0

		var defaults []string
		var promptText string
		if hasFiles {
			diffDecorate(root, files, untracked, cmp, working, *noList)
			if strings.TrimSpace(filter) != "" {
				files = filterDiffFiles(files, filter)
				if len(files) == 0 {
					ui.Say("Yellow", fmt.Sprintf("No changes found matching text filter: '%s'", filter))
					if !includeUntracked {
						matching := 0
						for _, p := range untracked {
							if diffLike(p, filter) {
								matching++
							}
						}
						if matching > 0 {
							ui.Say("Yellow", fmt.Sprintf("%d untracked file(s) match but aren't shown by default.", matching))
							ui.Say("Magenta", "Re-run to include them: ezgit diff --untracked")
						}
					}
					fmt.Println()
					return 0
				}
				ui.Say("DarkGray", fmt.Sprintf("Filtering results by: '%s'", filter))
			}
			diffSortFiles(files)
			if hidden {
				fmt.Println()
				ui.Say("Yellow", fmt.Sprintf("Warning: %d untracked file(s) are not being shown, git diff ignores untracked files by default.", len(untracked)))
			}
			if *noList {
				return diffReview(root, files, cmp, working)
			}
			diffPathTable(files, cmp)
			diffFileTable(files, cmp)
			defaults = diffDefaultIndices(files)
			hints := []string{}
			if hidden {
				hints = append(hints, "'u' to include untracked files")
			}
			hints = append(hints, "'c' to change the comparison")
			ui.Say("DarkGray", "Syntax: separate by spaces for the listed IDs, hyphenate for the IDs in a range, prefix IDs with ^ to exclude them e.g. 1-3 5 ^2")
			ui.Say("DarkGray", "Switches: you can input "+strings.Join(hints, ", "))
			promptText = "Input ID(s) of files to diff, [blank] = default: " + strings.Join(defaults, " ") +
				", 'a' for all, a switch, or 'q' to quit, and press enter"
		} else {
			if *noList {
				if hidden {
					ui.Say("Yellow", fmt.Sprintf("No tracked changes vs '%s', but %d untracked file(s) exist and aren't shown by default.", cmp.label, len(untracked)))
					ui.Say("Magenta", "Re-run to include them: ezgit diff --untracked")
				} else {
					fmt.Println("No file changes detected for this comparison. Quitting.")
					fmt.Println()
				}
				return 0
			}
			fmt.Println()
			uOption := ""
			if hidden {
				ui.Say("Yellow", fmt.Sprintf("No tracked changes vs '%s', but %d untracked file(s) exist.", cmp.label, len(untracked)))
				uOption = "'u' to include untracked files, "
			} else {
				ui.Say("Yellow", fmt.Sprintf("No file changes found vs '%s'.", cmp.label))
			}
			promptText = "Input " + uOption + "'c' to change the comparison, or 'q' to quit, and press enter"
		}

		selection, gotInput := ui.Prompt(promptText)
		fmt.Println()
		command := strings.ToLower(strings.TrimSpace(selection))
		if !gotInput || command == "q" {
			fmt.Println("Quit.")
			fmt.Println()
			return 0
		}
		if command == "u" && hidden {
			ui.Say("DarkGray", "Including untracked files.")
			includeUntracked = true
			continue
		}
		if command == "c" {
			if suggestions == nil {
				suggestions = diffSuggestions(root)
			}
			status, toWorking, toTarget := diffReadComparison(root, suggestions)
			switch status {
			case "quit":
				fmt.Println("Quit.")
				fmt.Println()
				return 0
			case "error":
				return 1
			case "change":
				working, target, staged, commitsMode = toWorking, toTarget, false, false
				includeUntracked = working || untrackedRequested
				explicit, needsSetup = true, true
			}
			continue
		}
		if !hasFiles {
			ui.Say("Red", fmt.Sprintf("Error: Invalid input '%s'. Aborting.", selection))
			fmt.Println()
			return 1
		}

		var selected []git.FileDelta
		switch {
		case command == "a":
			selected = files
		case command == "":
			for _, id := range defaults {
				n, _ := strconv.Atoi(id)
				selected = append(selected, files[n-1])
			}
		default:
			ids, reason := ui.ResolveSelection(selection, len(files))
			if reason != "" {
				ui.Say("Red", "Error: "+reason+" Aborting.")
				fmt.Println()
				return 1
			}
			if len(ids) == 0 {
				ui.Say("Yellow", "No files remain after exclusions. Quitting.")
				fmt.Println()
				return 0
			}
			for _, id := range ids {
				selected = append(selected, files[id-1])
			}
		}
		if len(selected) == 0 {
			ui.Say("Yellow", "No files selected. Aborting.")
			fmt.Println()
			return 0
		}
		return diffReview(root, selected, cmp, working)
	}
}
