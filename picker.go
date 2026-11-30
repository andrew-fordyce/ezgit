package main

import (
	"fmt"
	"strconv"
	"strings"
)

// pickerConfig describes a one-row selection prompt. DefaultIndex is zero
// based because it is intended to index directly into a Go slice.
type pickerConfig struct {
	prompt       string
	defaultIndex int
	count        int
}

// pickIndex handles the mechanics shared by one-item pickers: blank selects
// the default, q/EOF cancels, and numeric input selects a displayed row.
// The caller decides how to present reason because different commands use
// different error wording and cancellation behavior.
func pickIndex(config pickerConfig) (index int, reason string, ok bool) {
	line, gotInput := prompt(config.prompt)
	if !gotInput || strings.EqualFold(strings.TrimSpace(line), "q") {
		return -1, "", false
	}
	return parsePickerIndex(line, config.defaultIndex, config.count)
}

// parsePickerIndex is the input-only half of pickIndex. Workflows that need
// to inspect blank input before applying a special default can reuse it after
// they have displayed their own prompt.
func parsePickerIndex(input string, defaultIndex, count int) (index int, reason string, ok bool) {
	answer := strings.TrimSpace(input)
	if strings.EqualFold(answer, "q") {
		return -1, "", false
	}
	if answer == "" {
		if defaultIndex < 0 || defaultIndex >= count {
			return -1, "the default picker index is out of range", false
		}
		return defaultIndex, "", true
	}

	n, err := strconv.Atoi(answer)
	if err != nil {
		return -1, fmt.Sprintf("invalid input %q, expected an ID number", answer), false
	}
	if n < 1 || n > count {
		return -1, fmt.Sprintf("ID %q is out of range (1-%d)", answer, count), false
	}
	return n - 1, "", true
}
