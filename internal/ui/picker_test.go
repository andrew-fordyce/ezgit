package ui

import "testing"

func TestParsePickerIndex(t *testing.T) {
	tests := []struct {
		name         string
		input        string
		defaultIndex int
		count        int
		wantIndex    int
		wantReason   string
		wantOK       bool
	}{
		{"blank picks the default", "", 1, 3, 1, "", true},
		{"ID is one-based", " 2 ", 0, 3, 1, "", true},
		{"last ID", "3", 0, 3, 2, "", true},
		{"q quits", "Q", 0, 3, -1, "", false},
		{"default out of range", "", 3, 3, -1, "the default picker index is out of range", false},
		{"no default", "", -1, 3, -1, "the default picker index is out of range", false},
		{"not a number", "abc", 0, 3, -1, `invalid input "abc", expected an ID number`, false},
		{"zero", "0", 0, 3, -1, `ID "0" is out of range (1-3)`, false},
		{"too high", "4", 0, 3, -1, `ID "4" is out of range (1-3)`, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			index, reason, ok := ParsePickerIndex(tc.input, tc.defaultIndex, tc.count)
			if index != tc.wantIndex || reason != tc.wantReason || ok != tc.wantOK {
				t.Errorf("ParsePickerIndex(%q, %d, %d) = %d, %q, %t; want %d, %q, %t",
					tc.input, tc.defaultIndex, tc.count, index, reason, ok, tc.wantIndex, tc.wantReason, tc.wantOK)
			}
		})
	}
}

func TestPickIndex(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantIndex int
		wantOK    bool
	}{
		{"picks an ID", "2\n", 1, true},
		{"blank picks the default", "\n", 0, true},
		{"q quits", " q \n", -1, false},
		{"no input quits", "", -1, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			withStdin(t, tc.input)
			var index int
			var ok bool
			captureStdout(t, func() {
				index, _, ok = PickIndex(PickerConfig{Prompt: "Pick", DefaultIndex: 0, Count: 3})
			})
			if index != tc.wantIndex || ok != tc.wantOK {
				t.Errorf("PickIndex() with input %q = %d, %t; want %d, %t", tc.input, index, ok, tc.wantIndex, tc.wantOK)
			}
		})
	}
}
