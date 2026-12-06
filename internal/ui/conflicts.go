package ui

import (
	"fmt"
	"path/filepath"
)

// ConflictAdvice contains everything that is needed to explain a stopped operation to the user, repo inspection
// and operation specific decisions belong to the command layer, this type only describes output
type ConflictAdvice struct {
	Paths         []string
	Headline      string
	Progress      string
	OursLabel     string
	TheirsLabel   string
	IncomingLabel string
	ContinueLead  string
	ContinueHint  string
	ContinueNote  string
	SkipLead      string
	SkipHint      string
	AbortLead     string
	AbortHint     string
}

// ShowUnresolvedConflicts explains that files must be resolved and staged before continuing
func ShowUnresolvedConflicts(paths []string) {
	fmt.Println()
	Say("Yellow", "Warning: these file(s) have unresolved conflicts:")
	showConflictPaths(paths)
	fmt.Println()
	Say("DarkGray", "Resolve the conflicts, stage the files, then continue the operation.")
	fmt.Println()
}

// ShbowConflictMarkerWarning reports staged files that still have conflict markers in them
func ShowConflictMarkerWarning(paths []string, finishLead, finishHint string) {
	fmt.Println()
	Say("Yellow", "Warning: these staged file(s) still contain conflict markers (<<<<<<<, |||||||, =======, >>>>>>>):")
	showConflictPaths(paths)
	fmt.Println()
	Say("DarkGray", "Remove the markers and stage the file(s) again, then run this operation again")
	fmt.Println(finishLead)
	Say("Magenta", finishHint)
	fmt.Println()
}

// showConflicts explains how to resolve the conflicts an operation stopped on, then how to finish,
// skip or cancel it
func ShowConflicts(advice ConflictAdvice) {

	fmt.Println()
	Say("Red", advice.Headline)
	if advice.Progress != "" {
		Say("DarkGray", advice.Progress)
	}
	Say("DarkGray", "The following file(s) have conflicts that need to be resolved:")
	showConflictPaths(advice.Paths)

	fmt.Println()
	fmt.Println("To resolve these conflicts manually, you need to:")
	fmt.Println("  1. Open the file(s) with conflicts listed above.")
	fmt.Println("  2. Look for the conflict markers")
	showConflictMarker(advice.OursLabel, "<<<<<<< HEAD")
	showConflictMarker("Divider between the two versions:", "=======")
	showConflictMarker(advice.TheirsLabel, ">>>>>>> "+advice.IncomingLabel)
	fmt.Println("     (If Git is set to the diff3 or zdiff3 conflict style, a ||||||| line also starts a section showing the original version, before =======.)")
	fmt.Println("  3. Choose what to keep, delete what you don't want, then delete every conflict marker line.")
	fmt.Println("     Git only requires you to stage a file to mark its conflicts as resolved, but leaving markers behind will cause syntax errors in many file types.")
	fmt.Println("     If you open a file with conflicts in VS Code, use the 'Accept' buttons above conflict sections.")
	fmt.Println("  4. Save the file(s).")
	fmt.Println("  5. " + advice.ContinueLead)
	Say("Magenta", "    "+advice.ContinueHint)
	if advice.ContinueNote != "" {
		fmt.Println("    " + advice.ContinueNote)
	}
	if advice.SkipHint != "" {
		fmt.Println()
		fmt.Println(advice.SkipLead)
		Say("Magenta", advice.SkipHint)
	}
	fmt.Println()
	fmt.Println(advice.AbortLead)
	Say("Magenta", advice.AbortHint)
	fmt.Println()
}

func showConflictPaths(paths []string) {
	for _, path := range paths {
		fmt.Println(" - " + filepath.FromSlash(path))
	}
}

func showConflictMarker(label, text string) {
	SayInline("Gray", "    "+Pad(label, 45)+" ")
	Say("Cyan", text)
}
