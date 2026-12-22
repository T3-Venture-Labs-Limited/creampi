package chat

import (
	"strconv"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/diffview"
)

// EditedFile is a file a tool call changed, with the diff.
type EditedFile struct {
	Path           string
	Lines          []diffview.Line
	Added, Removed int
	// New marks a file the turn created (a write with no earlier version, or a command that made it).
	New bool
	// Deleted marks a file that is gone, and Note says why there is no diff ("binary").
	Deleted bool
	Note    string
}

// Path is the file an edit or write call works on.
func (t *ToolRow) Path() string { return t.str("path") }

// LastTurnEdits lists, in the order they were first touched, the files the tool calls since the last user message changed:
// what edit and write calls did, and what commands were seen to change (see SetChanges). A file changed several times has
// its diffs joined with a gap between them. A failed edit changed nothing and is left out.
func LastTurnEdits(items []Item) []EditedFile {
	start := 0
	for i, it := range items {
		if t, ok := it.(*TextItem); ok && t.User {
			start = i + 1
		}
	}
	return editsOf(items[start:])
}

func editsOf(items []Item) []EditedFile {
	var out []EditedFile
	at := map[string]int{}
	add := func(t *ToolRow, f EditedFile) {
		key := t.clock.abs(f.Path)
		i, seen := at[key]
		if !seen {
			at[key] = len(out)
			out = append(out, f)
			return
		}
		have := &out[i]
		if len(have.Lines) > 0 && len(f.Lines) > 0 {
			have.Lines = append(have.Lines[:len(have.Lines):len(have.Lines)], diffview.Line{Sign: diffview.Gap})
		}
		have.Lines = append(have.Lines, f.Lines...)
		have.Deleted = f.Deleted
		if f.Note != "" {
			have.Note = f.Note
		}
	}
	for _, it := range items {
		t, ok := it.(*ToolRow)
		if !ok {
			continue
		}
		for _, f := range t.changes { // a command that failed can still have changed files
			add(t, f)
		}
		if (t.Name != "edit" && t.Name != "write") || t.Status == ToolError || t.Status == ToolPending {
			continue
		}
		path := t.Path()
		lines := editDiff(t)
		if len(lines) == 0 && t.Name == "write" {
			// the file was written but no change shows: it held this text already, or the
			// app saw it only after the write. Either way it was written, so it is listed, with
			// its text as unchanged lines
			lines = unchangedLines(t.str("content"))
		}
		if path == "" || len(lines) == 0 {
			continue
		}
		add(t, EditedFile{Path: path, Lines: lines, New: t.Name == "write" && t.before.known && !t.before.existed})
	}
	for i := range out {
		out[i].Added, out[i].Removed = diffview.Counts(out[i].Lines)
	}
	return out
}

// unchangedLines shows text as context lines, numbered the same on both sides.
func unchangedLines(content string) []diffview.Line {
	if content == "" {
		return nil
	}
	var out []diffview.Line
	for i, ln := range strings.Split(strings.TrimSuffix(content, "\n"), "\n") {
		n := strconv.Itoa(i + 1)
		out = append(out, diffview.Line{Sign: diffview.Context, Old: n, New: n, Text: diffview.Untab(ln)})
	}
	return out
}
