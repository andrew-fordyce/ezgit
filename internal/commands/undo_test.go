package commands

import (
	"ezgit/internal/ui"
	"slices"
	"testing"
)

func TestParseUndoDiff(t *testing.T) {
	// real output of `git diff <target> --name-status --find-renames -z --` after editing a.txt and
	// café.txt, adding added.txt, deleting gone.txt, renaming "old name.txt", and moving src/util.go
	// to lib/helpers.go with an edit
	const diff = "M\x00a.txt\x00A\x00added.txt\x00M\x00café.txt\x00D\x00gone.txt\x00" +
		"R075\x00src/util.go\x00lib/helpers.go\x00R100\x00old name.txt\x00new name.txt\x00"
	tests := []struct {
		name string
		raw  string
		ok   bool
		want []undoItem
	}{
		{"real diff", diff, true, []undoItem{
			{RelPath: "a.txt", status: "M"},
			{RelPath: "added.txt", status: "A"},
			{RelPath: "café.txt", status: "M"},
			{RelPath: "gone.txt", status: "D"},
			{RelPath: "lib/helpers.go", TargetPath: "src/util.go", status: "R075"},
			{RelPath: "new name.txt", TargetPath: "old name.txt", status: "R100"},
		}},
		{"no changes", "", true, nil},
		{"status without a path", "M\x00", false, nil},
		{"rename without its new name", "R100\x00old name.txt\x00", false, nil},
		{"one bad entry fails the lot", "M\x00a.txt\x00D\x00", false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseUndoDiff(tt.raw)
			if ok != tt.ok || !slices.Equal(got, tt.want) {
				t.Errorf("parseUndoDiff(%q) = %+v, %v, want %+v, %v", tt.raw, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestUndoItemAction(t *testing.T) {
	tests := []struct {
		name string
		item undoItem
		want string
	}{
		{"not in the target", undoItem{RelPath: "new.txt"}, "Delete (Untracked)"},
		{"renamed since the target", undoItem{RelPath: "new.txt", TargetPath: "old.txt"}, "Restore (Rename)"},
		{"edited since the target", undoItem{RelPath: "a.txt", TargetPath: "a.txt"}, "Restore (Undo Your Edit)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := undoItemAction(tt.item); got != tt.want {
				t.Errorf("undoItemAction(RelPath %q, TargetPath %q) = %q, want %q", tt.item.RelPath, tt.item.TargetPath, got, tt.want)
			}
		})
	}
}

func TestUndoFileRows(t *testing.T) {
	tests := []struct {
		name string
		item undoItem
		want []ui.Cell
	}{
		{
			name: "edited file in the root",
			item: undoItem{RelPath: "a.txt", TargetPath: "a.txt"},
			want: []ui.Cell{{"a.txt", ""}, {"/", ""}, {"Restore (Undo Your Edit)", "Cyan"}},
		},
		{
			name: "renamed file in a folder",
			item: undoItem{RelPath: "docs/guide/new.md", TargetPath: "docs/old.md"},
			want: []ui.Cell{{"new.md", ""}, {"docs/guide", ""}, {"Restore (Rename)", "Cyan"}},
		},
		{
			name: "untracked file",
			item: undoItem{RelPath: "tmp/scratch.txt"},
			want: []ui.Cell{{"scratch.txt", ""}, {"tmp", ""}, {"Delete (Untracked)", "Red"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := undoFileRows([]undoItem{tt.item})
			if len(got) != 1 || !slices.Equal(got[0], tt.want) {
				t.Errorf("undoFileRows(%q) = %v, want [%v]", tt.item.RelPath, got, tt.want)
			}
		})
	}
}
