package commands

import (
	"ezgit/internal/git"
	"ezgit/internal/ui"
	"reflect"
	"testing"
)

func TestWholeFileReason(t *testing.T) {
	tests := []struct {
		name string
		file git.FilePatch
		want string
	}{
		{"binary file", git.FilePatch{Binary: true}, "binary file"},
		{"deleted file", git.FilePatch{IsDeleted: true}, "deleted file"},
		{"renamed file", git.FilePatch{GitPath: git.GitPath{Path: "new.txt", Orig: "old.txt"}}, "renamed file"},
		{"permissions changed", git.FilePatch{ModeChange: true}, "permissions changed"},
		{"new empty file", git.FilePatch{GitPath: git.GitPath{Path: "empty.txt"}, IsNew: true}, "no line changes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := wholeFileReason(tt.file); got != tt.want {
				t.Errorf("wholeFileReason() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHunkTableRows(t *testing.T) {
	added := git.DiffLine{Kind: git.LineAdded, Text: "new"}
	removed := git.DiffLine{Kind: git.LineRemoved, Text: "old"}
	same := git.DiffLine{Kind: git.LineContext, Text: "same"}
	first := git.DiffHunk{Lines: []git.DiffLine{same, added, added, removed}}
	second := git.DiffHunk{Lines: []git.DiffLine{removed, same}}
	files := []git.FilePatch{
		{GitPath: git.GitPath{Path: "a.txt"}, Hunks: []git.DiffHunk{first, second}},
		{GitPath: git.GitPath{Path: "run.sh"}, ModeChange: true, Hunks: []git.DiffHunk{first, second}},
		{GitPath: git.GitPath{Path: "logo.png"}, Binary: true},
	}
	// the rows git.HunkRows makes for these files: one per hunk, or one for a file handled whole
	rows := []git.HunkRow{{File: 0, Hunk: 0}, {File: 0, Hunk: 1}, {File: 1, Hunk: -1}, {File: 2, Hunk: -1}}
	row := func(path, lines, plus, minus string) []ui.Cell {
		return []ui.Cell{
			{Text: path},
			{Text: lines, Color: "Cyan"},
			{Text: plus, Color: "Green"},
			{Text: minus, Color: "Red"},
		}
	}
	// a hunk's line numbers can only be set inside package git, so its Lines text comes from
	// git.HunkLines here
	want := [][]ui.Cell{
		row("a.txt", git.HunkLines(first), "2", "1"),
		row("a.txt", git.HunkLines(second), "0", "1"),
		// a file handled whole adds up the lines of all its hunks
		row("run.sh", "whole file (permissions changed)", "2", "2"),
		row("logo.png", "whole file (binary file)", "-", "-"),
	}
	if got := hunkTableRows(files, rows); !reflect.DeepEqual(got, want) {
		t.Errorf("hunkTableRows() =\n%v\nwant\n%v", got, want)
	}
}

func TestGroupHunkChoices(t *testing.T) {
	hunk := git.DiffHunk{Lines: []git.DiffLine{{Kind: git.LineAdded, Text: "new"}}}
	files := []git.FilePatch{
		{GitPath: git.GitPath{Path: "a.txt"}, Hunks: []git.DiffHunk{hunk, hunk}},
		{GitPath: git.GitPath{Path: "run.sh"}, ModeChange: true, Hunks: []git.DiffHunk{hunk}},
		{GitPath: git.GitPath{Path: "b.txt"}, Hunks: []git.DiffHunk{hunk}},
	}
	// IDs 1 to 4 in the table
	rows := []git.HunkRow{{File: 0, Hunk: 0}, {File: 0, Hunk: 1}, {File: 1, Hunk: -1}, {File: 2, Hunk: 0}}
	tests := []struct {
		name string
		ids  []int
		want []git.HunkChoice
	}{
		{"hunks grouped by file", []int{1, 2, 4}, []git.HunkChoice{
			{File: files[0], Hunks: []int{0, 1}},
			{File: files[2], Hunks: []int{0}},
		}},
		{"one hunk", []int{2}, []git.HunkChoice{{File: files[0], Hunks: []int{1}}}},
		{"a file handled whole", []int{3}, []git.HunkChoice{{File: files[1], Whole: true}}},
		{"everything, in table order", []int{1, 2, 3, 4}, []git.HunkChoice{
			{File: files[0], Hunks: []int{0, 1}},
			{File: files[1], Whole: true},
			{File: files[2], Hunks: []int{0}},
		}},
		{"nothing", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := groupHunkChoices(files, rows, tt.ids); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("groupHunkChoices(%v) = %+v, want %+v", tt.ids, got, tt.want)
			}
		})
	}
}

func TestCountHunkChoices(t *testing.T) {
	tests := []struct {
		name      string
		choices   []git.HunkChoice
		wantHunks int
		wantWhole int
	}{
		{"nothing picked", nil, 0, 0},
		{"hunks and whole files", []git.HunkChoice{{Hunks: []int{0, 2}}, {Whole: true}, {Hunks: []int{1}}}, 3, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hunks, whole := countHunkChoices(tt.choices)
			if hunks != tt.wantHunks || whole != tt.wantWhole {
				t.Errorf("countHunkChoices() = (%d, %d), want (%d, %d)", hunks, whole, tt.wantHunks, tt.wantWhole)
			}
		})
	}
}
