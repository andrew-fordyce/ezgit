package ui

import (
	"strings"
	"testing"
)

func TestTable(t *testing.T) {
	setUseColor(t, false)
	rows := [][]Cell{
		{{Text: "a.go"}, {Text: "Modified", Color: "Yellow"}},
		{{Text: "läst.go"}, {Text: "Added", Color: "Green"}},
	}
	got := captureStdout(t, func() { Table("Files", []string{"Name", "Status"}, rows, true) })

	// Columns fit their widest cell (counted in characters) plus a 2-space gap; the last
	// column isn't padded, so no line has trailing spaces.
	sep := strings.Repeat("-", 21)
	want := "\n" +
		"Files\n" +
		sep + "\n" +
		"ID  Name     Status\n" +
		sep + "\n" +
		"1   a.go     Modified\n" +
		"2   läst.go  Added\n" +
		sep + "\n"
	if got != want {
		t.Errorf("Table() printed:\n%s\nwant:\n%s", got, want)
	}
}

func TestTableWithoutTitleOrIndex(t *testing.T) {
	setUseColor(t, false)
	got := captureStdout(t, func() {
		Table("", []string{"Name"}, [][]Cell{{{Text: "main"}}}, false)
	})
	want := "----\nName\n----\nmain\n----\n"
	if got != want {
		t.Errorf("Table() printed %q, want %q", got, want)
	}
}

func TestTableWithNoRowsPrintsNothing(t *testing.T) {
	got := captureStdout(t, func() { Table("Files", []string{"Name"}, nil, true) })
	if got != "" {
		t.Errorf("Table() with no rows printed %q, want nothing", got)
	}
}
