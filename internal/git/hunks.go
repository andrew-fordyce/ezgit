package git

import "strconv"

// hunkRow is one row of the hunk table: one hunk of a file, or a whole file that can only be
// staged (or unstaged) in one go.
type HunkRow struct {
	File int // position in the files being picked from
	Hunk int // position in that file's hunks; -1 means the whole file
}

// HunkChoice is what was picked from one file: some of its hunks, or the whole file.
type HunkChoice struct {
	File  FilePatch
	Hunks []int // positions in file.Hunks, when whole is false
	Whole bool
}

// hunkRows lists the table rows, file by file: one per hunk, or one for a file that has to be
// handled whole.
func HunkRows(files []FilePatch) []HunkRow {
	var rows []HunkRow
	for f, file := range files {
		if !file.CanPickHunks() {
			rows = append(rows, HunkRow{File: f, Hunk: -1})
			continue
		}
		for h := range file.Hunks {
			rows = append(rows, HunkRow{File: f, Hunk: h})
		}
	}
	return rows
}

// hunkLines describes where a hunk is in the newer version of the file (the one on disk when
// staging, the staged one when unstaging), e.g. "10-14". A hunk that only removes lines has no
// lines left there, so it says which line the removal comes after.
func HunkLines(h DiffHunk) string {
	switch {
	case h.newCount == 0 && h.newStart == 0:
		return "at the start"
	case h.newCount == 0:
		return "after " + strconv.Itoa(h.newStart)
	case h.newCount == 1:
		return strconv.Itoa(h.newStart)
	default:
		return strconv.Itoa(h.newStart) + "-" + strconv.Itoa(h.newStart+h.newCount-1)
	}
}

// // applyHunkChoices stages the picked hunks (or with reverse unstages them), one file at a time.
// // A whole-file choice runs the git command wholeFile gives for it instead. It stops at the first
// // failure; done is how many choices were completed.
// func applyHunkChoices(root string, choices []HunkChoice, reverse bool, wholeFile func(FilePatch) []string) (done int, ok bool) {
// 	verb := "Staging"
// 	if reverse {
// 		verb = "Unstaging"
// 	}
// 	for i, c := range choices {
// 		step := fmt.Sprintf("%s %d of %d", verb, i+1, len(choices))
// 		if c.Whole {
// 			args := wholeFile(c.File)
// 			Say("DarkGray", fmt.Sprintf("%s, the whole of '%s': %s", step, c.File.Path, displayCommand(args)))
// 			if !runGit(root, args...) {
// 				errBlock(fmt.Sprintf("Error: Git failed while %s '%s'. Aborting.", strings.ToLower(verb), c.File.Path))
// 				return done, false
// 			}
// 			done++
// 			continue
// 		}
// 		patch, err := c.File.withHunks(c.Hunks, reverse)
// 		if err != nil {
// 			errBlock("Error: " + err.Error() + ". Aborting.")
// 			return done, false
// 		}
// 		Say("DarkGray", fmt.Sprintf("%s, %d hunk(s) of '%s': %s", step, len(c.Hunks), c.file.Path,
// 			displayCommand(applyPatchArgs(reverse))))
// 		if out, applied := applyPatch(root, patch, reverse); !applied {
// 			errBlock(fmt.Sprintf("Error: Git couldn't apply the chosen hunks of '%s'. Aborting.", c.file.Path))
// 			if text := strings.TrimSpace(out); text != "" {
// 				Say("DarkGray", text)
// 			}
// 			return done, false
// 		}
// 		done++
// 	}
// 	return done, true
// }

// ApplyEvent describes one step of applying hunk choices, for a caller to display.
type ApplyEvent struct {
	Step, Total int
	Reverse     bool
	Whole       bool     // true: the whole file; false: just the hunks
	Path        string
	Hunks       int      // number of hunks (when !Whole)
	Command     []string // the git command about to run
}

// ApplyError says which choice failed and why.
type ApplyError struct {
	Event  ApplyEvent
	Output string // git's own output, if any
	Err    error  // set when the patch couldn't even be built
}

func (e *ApplyError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return "git failed on " + e.Event.Path
}
func (e *ApplyError) Unwrap() error { return e.Err }

// ApplyHunkChoices stages the picked hunks (or, with reverse, unstages them), one file at a time.
// onStep, if non-nil, is called before each git command runs. It stops at the first failure and
// returns how many choices were completed.
func ApplyHunkChoices(root string, choices []HunkChoice, reverse bool,
	wholeFile func(FilePatch) []string, onStep func(ApplyEvent)) (done int, err error) {

	for i, c := range choices {
		ev := ApplyEvent{Step: i + 1, Total: len(choices), Reverse: reverse, Whole: c.Whole, Path: c.File.Path}

		if c.Whole {
			ev.Command = wholeFile(c.File)
			if onStep != nil {
				onStep(ev)
			}
			if !runGit(root, ev.Command...) {
				return done, &ApplyError{Event: ev}
			}
			done++
			continue
		}

		ev.Hunks = len(c.Hunks)
		ev.Command = applyPatchArgs(reverse)
		patch, perr := c.File.withHunks(c.Hunks, reverse)
		if perr != nil {
			return done, &ApplyError{Event: ev, Err: perr}
		}
		if onStep != nil {
			onStep(ev)
		}
		if out, applied := applyPatch(root, patch, reverse); !applied {
			return done, &ApplyError{Event: ev, Output: out}
		}
		done++
	}
	return done, nil
}