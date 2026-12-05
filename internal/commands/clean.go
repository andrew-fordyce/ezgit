// clean.go - `ezgit clean`: safely preview and remove untracked files and directories.
//
//	ezgit clean                      preview and optionally delete untracked paths
//	ezgit clean --include-ignored    also include ignored files, with stricter confirmation
//
// Cleaning is destructive: the exact scope is previewed twice and every removal is confirmed.
package commands

import (
	gitpkg "ezgit/internal/git"
	"ezgit/internal/ui"
	"fmt"
	"sort"
	"strings"
)

func cleanArgs(ignored bool) (preview, clean string) {
	// Preview and deletion use matching scopes; -n makes the first command harmless.
	if ignored {
		return "-ndx", "-fdx"
	}
	return "-nd", "-fd"
}

func cleanPreview(root string, ignored bool) ([]string, bool) {
	// Git clean prints the paths it would remove when used with --dry-run.
	preview, _ := cleanArgs(ignored)
	out, ok := gitpkg.Output(root, "clean", preview)
	return gitpkg.NonEmptyLines(out), ok
}

func cleanCommand(root, arg string) string {
	// Escape single quotes so the displayed command remains copyable.
	return fmt.Sprintf("git -C '%s' clean %s", strings.ReplaceAll(root, "'", "''"), arg)
}

func runClean(args []string) int {
	// Cleaning is destructive, so every path is previewed and confirmed twice.
	fs, o := flagsFor("clean")
	ignored := fs.Bool("include-ignored", false, "also remove ignored files")
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	root := preflight()
	showTip(*o, "Git clean permanently deletes files and directories Git is not tracking; it does not move them to a recycle bin or stash.\nThis function previews the exact cleanup scope and asks before running it. Ignored files stay protected unless you explicitly include them.")
	if *ignored {
		ui.Say("Yellow", "Warning: ignored files are included. This may include local configuration, secrets, dependencies, and build outputs.")
	}
	previewArg, cleanArg := cleanArgs(*ignored)
	ui.Say("DarkGray", "Previewing untracked paths: "+cleanCommand(root, previewArg))
	preview, ok := cleanPreview(root, *ignored)
	if !ok {
		ui.ErrBlock("Error: git clean preview failed. Aborting.")
		return 1
	}
	if len(preview) == 0 {
		ui.Say("Green", "No untracked paths are available to clean.")
		return 0
	}
	// Show Git's exact candidate list rather than reconstructing it ourselves.
	ui.Say("Yellow", "Git proposes to permanently remove:")
	for _, line := range preview {
		ui.Say("Gray", "  "+line)
	}
	confirm, got := ui.Prompt(func() string {
		if *ignored {
			return "Type 'clean ignored' exactly to permanently delete all paths shown above"
		}
		return "Input 'y' to permanently delete all paths shown above, or anything else to cancel, and press enter"
	}())
	if !got || (!*ignored && !strings.EqualFold(confirm, "y")) || (*ignored && !strings.EqualFold(confirm, "clean ignored")) {
		if *ignored {
			ui.Say("Yellow", "Confirmation failed. Aborting.")
		} else {
			fmt.Println("Quit.")
		}
		return 0
	}
	ui.Say("DarkGray", "Checking cleanup scope again: "+cleanCommand(root, previewArg))
	again, ok := cleanPreview(root, *ignored)
	if !ok {
		ui.ErrBlock("Error: final git clean preview failed. Aborting.")
		return 1
	}
	previewSorted := append([]string(nil), preview...)
	againSorted := append([]string(nil), again...)
	// Sort because Git's output order can change even when the set of paths does not.
	sort.Strings(previewSorted)
	sort.Strings(againSorted)
	if strings.Join(previewSorted, "\x00") != strings.Join(againSorted, "\x00") {
		ui.ErrBlock("Error: the untracked cleanup scope changed after the preview. Aborting.")
		fmt.Println("Run gitclean again to review the current paths before deleting anything.")
		return 1
	}
	ui.Say("DarkGray", "Cleaning untracked paths: "+cleanCommand(root, cleanArg))
	if !gitpkg.Run(root, "clean", cleanArg) {
		ui.ErrBlock("Error: git clean failed. Aborting.")
		fmt.Println("Review Git's messages above; some paths may already have been removed.")
		return 1
	}
	ui.Say("Green", "Untracked paths cleaned successfully.")
	return 0
}
