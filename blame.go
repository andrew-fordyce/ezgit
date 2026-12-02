package main

import (
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)
const blameFilePickLimit = 40

// blameRequest describes one `git blame`.
type blameRequest struct {
	revision string // blame the file as it was in this commit; "" means the working tree version
	path     string
	// only blame lines lineStart to lineEnd (1-based, inclusive). 0 means "from the top" and
	// "to the end" respectively, so leaving both at 0 blames the whole file.
	lineStart, lineEnd int
	ignoreWhitespace   bool // -w: a change that only re-indented a line doesn't count
	detectMoves        bool // -M -C: credit lines moved or copied (within or between files) to where they came from
}

// args builds the git command for the request. --porcelain gives output parseBlamePorcelain can read
func (r blameRequest) args() []string {
    args := []string{"blame", "--line-porcelain"}

    if r.ignoreWhitespace {
        args = append(args, "-w")
    }
    if r.detectMoves {
        args = append(args, "-M", "-C")
    }
    if r.lineStart > 0 || r.lineEnd > 0 {
        start := strconv.Itoa(r.lineStart)
        end := strconv.Itoa(r.lineEnd)

        if r.lineStart == 0 {
            start = "1"
        }
        args = append(args, "-L", start+","+end)
    }
    if r.revision != "" {
        args = append(args, r.revision)
    }
    return append(args, "--", r.path)
}

// blameCommit is a commit that last changed one or more lines of a blamed file. It is shared
// by all of that commit's lines.
type blameCommit struct {
	hash              string
	author, committer person
	summary           string // the commit subject
	boundary          bool   // the oldest commit blame looked at; lines may be older still
}

// blameBlock is a run of neighbouring lines that came from the same commit, which is how blame
// is usually shown: the commit once, then its lines.
type blameBlock struct {
	commit             *blameCommit
	startLine, endLine int // first and last line numbers in the blamed file (inclusive)
	lines              []blameLine
}

// groupBlame joins neighbouring lines from the same commit into blocks, in file order.
func groupBlame(lines []blameLine) []blameBlock {
	var blocks []blameBlock
	for _, l := range lines {
		// carry on the last block only if it's the same commit and this line follows straight on
		if n := len(blocks); n > 0 && blocks[n-1].commit == l.commit && blocks[n-1].endLine+1 == l.finalLine {
			blocks[n-1].endLine = l.finalLine
			blocks[n-1].lines = append(blocks[n-1].lines, l)
			continue
		}
		blocks = append(blocks, blameBlock{commit: l.commit, startLine: l.finalLine, endLine: l.finalLine, lines: []blameLine{l}})
	}
	return blocks
}

// printBlame prints each block of lines under the commit that last changed them, e.g.
//
//	1a2b3c4  2026-12-01  andrew-fordyce  add a hello print line
//	  12 | fmt.Println("hello")
func printBlame(blocks []blameBlock) {
	width := 1
	for _, b := range blocks {
		width = max(width, len(strconv.Itoa(b.endLine)))
	}
	for _, b := range blocks {
		printBlameHeader(b.commit)
		for _, l := range b.lines {
			// %*d pads the number to width, so the "|" lines up
			sayInline("DarkGray", fmt.Sprintf("  %*d | ", width, l.finalLine))
			fmt.Println(l.text)
		}
	}
}

// printBlameHeader prints the line that introduces a block: the commit, its date, author and message.
func printBlameHeader(c *blameCommit) {
	if c == nil || c.isUncommitted() {
		say("Yellow", "Not committed yet (your own changes)")
		return
	}
	sayInline("Yellow", shortHash(c.hash)+"  ")
	sayInline("DarkGray", c.author.when.Format("2006-01-02")+"  ")
	sayInline("Cyan", truncate(c.author.name, 25)+"  ")
	say("Gray", truncate(c.summary, 70))
}
``
// blameFile runs the blame described by req and parses the result.
func blameFile(root string, req blameRequest) ([]blameLine, bool) {
	out, ok := git(root, req.args()...)
	if !ok {
		return nil, false
	}
	return parseBlamePorcelain(out), true
}

func runBlame(args []string) int {
	fs, o := flagsFor("blame", "[file]")
	var lineRange string
	fs.StringVar(&lineRange, "L", "", "only these lines e.g. 10,40 (or 10 for line 10 to the end)")
	fs.StringVar(&lineRange, "lines", "", "only these lines (same as -L)")
	var ignoreWhiteSpace bool
	fs.BoolVar(&ignoreWhiteSpace, "w", false, "ignore changes that are only alterations to whitespace e.g. re-indenting")
	fs.BoolVar(&ignoreWhiteSpace, "ignore-whitespace", false, "ignore changes that are only whitespace (same as -w)")
	moves := fs.Bool("moves", false, "credit lines that were moved ro copied to the commit that first wrote them")
	rev := fs.String("rev", "", "blame the file as it was in this specific revision, branch, or tag")
	pos, code, ok := logParseArgs(fs, args, 1)
	if !ok {
		return code
	}

	root := preflight()
	showTip(*o, "Blame shows who last changed each line of a file, in which commit, and when. It's a quick way to find out why a line "+
		"is they way that it is, pick a commit to see the entire change")
	
	req := blameRequest{revision: revision, path: file, lineStart: start, lineEnd: end, ignoreWhitespace: ignoreWhitespace, detectMoves: *moves}
	say("DarkGray", "Finding who last changed each line: "+displyaCommand(req.args()))
	lines, ok := blameFile(root, req)
	if !ok {
		errBlock(fmt.Sprintf("Error: git could not blame '%s'", filepath.FromSlash(file)))
		return 1
	}
	if len(lines) == 0 {
		fmt.Println()
		say("Yellow", fmt.Sprintf("'%s' is empty, so there is nothing to blame.", filepath.FromSlash(file)))
		fmt.Println()
		return 0
	}
	fmt.Println()
	title := "Who last changed each line of " + filepath.FromSlash(file)
	if revision != "" {
		title += " (as it was at " + revision + ")"
	}
	say("Gray", title+":")
	printBlame(groupBlame(lines))

	// add in the commit picker later

	return 0
}