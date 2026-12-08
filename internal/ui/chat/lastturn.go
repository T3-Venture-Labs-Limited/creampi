package chat

import (
	"strconv"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/diffview"
)

// EditedFile is a file the agent's last turn edited or wrote, with the diff its tools showed.
type EditedFile struct {
	Path           string
	Lines          []diffview.Line
	Added, Removed int
	// New marks a file the turn created (a write with no earlier version).
	New bool
}

// Path is the file an edit or write call works on.
func (t *ToolRow) Path() string { return t.str("path") }

// LastTurnEdits lists, in the order they were first touched, the files the edit and write calls
// since the last user message changed. A file edited several times has its diffs joined with a
// gap between them. A call that failed changed nothing and is left out.
func LastTurnEdits(items []Item) []EditedFile {
	start := 0
	for i, it := range items {
		if t, ok := it.(*TextItem); ok && t.User {
			start = i + 1
		}
	}
	var out []EditedFile
	at := map[string]int{}
	for _, it := range items[start:] {
		t, ok := it.(*ToolRow)
		if !ok || (t.Name != "edit" && t.Name != "write") || t.Status == ToolError || t.Status == ToolPending {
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
		i, seen := at[path]
		if !seen {
			i = len(out)
			at[path] = i
			out = append(out, EditedFile{Path: path})
		}
		f := &out[i]
		if seen {
			f.Lines = append(f.Lines, diffview.Line{Sign: diffview.Gap})
		}
		f.Lines = append(f.Lines, lines...)
		if t.Name == "write" && t.before.known && !t.before.existed && !seen {
			f.New = true
		}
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
