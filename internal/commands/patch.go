package commands

func applyHunkChoices(root string, choices []git.HunkChoice, reverse bool,
	wholeFile func(git.FilePatch) []string) (done int, ok bool) {

	verb := "Staging"
	if reverse {
		verb = "Unstaging"
	}
	done, err := git.ApplyHunkChoices(root, choices, reverse, wholeFile, func(ev git.ApplyEvent) {
		step := fmt.Sprintf("%s %d of %d", verb, ev.Step, ev.Total)
		if ev.Whole {
			ui.Say("DarkGray", fmt.Sprintf("%s, the whole of '%s': %s", step, ev.Path, ui.DisplayCommand(ev.Command)))
		} else {
			ui.Say("DarkGray", fmt.Sprintf("%s, %d hunk(s) of '%s': %s", step, ev.Hunks, ev.Path, ui.DisplayCommand(ev.Command)))
		}
	})
	if err == nil {
		return done, true
	}

	var ae *git.ApplyError
	if errors.As(err, &ae) {
		switch {
		case ae.Err != nil:
			ui.ErrBlock("Error: " + ae.Err.Error() + ". Aborting.")
		case ae.Event.Whole:
			ui.ErrBlock(fmt.Sprintf("Error: Git failed while %s '%s'. Aborting.", strings.ToLower(verb), ae.Event.Path))
		default:
			ui.ErrBlock(fmt.Sprintf("Error: Git couldn't apply the chosen hunks of '%s'. Aborting.", ae.Event.Path))
			if text := strings.TrimSpace(ae.Output); text != "" {
				ui.Say("DarkGray", text)
			}
		}
	} else {
		ui.ErrBlock("Error: " + err.Error() + ". Aborting.")
	}
	return done, false
}