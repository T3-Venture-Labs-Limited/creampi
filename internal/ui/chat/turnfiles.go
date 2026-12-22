package chat

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/diffview"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

const (
	changeRows   = 12  // rows of diff under a command that changed files
	turnRows     = 28  // rows of diff in a turn's closed "Files changed" block
	fileRows     = 12  // of which one file takes at most this many
	openFileRows = 400 // rows per file when opened: beyond that /diff is the place to read
)

// SetChanges records the files the call was seen to change.
func (t *ToolRow) SetChanges(files []EditedFile) {
	for i := range files {
		files[i].Added, files[i].Removed = diffview.Counts(files[i].Lines)
	}
	t.changes = files
	t.version++
}

// Changes are the files the call was seen to change (SetChanges).
func (t *ToolRow) Changes() []EditedFile { return t.changes }

func sumCounts(files []EditedFile) (add, del int) {
	for _, f := range files {
		add, del = add+f.Added, del+f.Removed
	}
	return add, del
}

func changesSummary(files []EditedFile) string {
	if len(files) == 0 {
		return ""
	}
	add, del := sumCounts(files)
	s := fmt.Sprintf("+%d −%d", add, del)
	if len(files) > 1 {
		s += fmt.Sprintf(" in %d files", len(files))
	}
	return s
}

// drawFiles draws files one under the other: a line that names the file and counts its changes, then its diff. budget is
// how many rows of diff to give in all; 0 is the opened form. Every file is named whatever the budget, up to a screenful.
func (c *Clock) drawFiles(files []EditedFile, b bodyCtx, budget int) []string {
	open := budget == 0
	var out []string
	left, hidden := budget, 0
	for i, f := range files {
		if !open && i >= 8 {
			out = append(out, b.st.Muted.Render(fmt.Sprintf("… %d more files · space or click to expand", len(files)-i)))
			return out
		}
		mark, style := "M", b.st.Warn
		switch {
		case f.Deleted:
			mark, style = "D", b.del
		case f.New:
			mark, style = "A", b.add
		}
		head := style.Render(mark) + " " + b.st.Base.Render(shortenMain(c.shortPath(f.Path), max(b.width-18, 8)))
		if f.Added+f.Removed > 0 {
			head += " " + changeCounts(fmt.Sprintf("+%d −%d", f.Added, f.Removed), b.st)
		}
		if f.Note != "" {
			head += " " + b.st.Muted.Render(f.Note)
		}
		out = append(out, ansi.Truncate(head, b.width, "…"))
		if len(f.Lines) == 0 {
			continue
		}
		want := openFileRows
		if !open {
			if want = min(left, fileRows); want <= 0 {
				hidden++
				continue
			}
		}
		rows, total := diffRows(f.Lines, f.Path, b, want)
		left -= len(rows)
		out = append(out, rows...)
		if rest := total - len(rows); rest > 0 {
			hint := "space or click to expand"
			if open {
				hint = "/diff shows all of it"
			}
			out = append(out, b.st.Muted.Render(fmt.Sprintf("… %d more lines · %s", rest, hint)))
		}
	}
	return out
}

// TurnFiles is the "Files changed" block before a finished turn's answer: every file the turn changed, with its diff,
// so the changes stay in sight when the turn's tool rows fold away.
type TurnFiles struct {
	id      string
	summary string // the fold it stands beside, "" when the turn's rows did not fold
	files   []EditedFile
	clock   *Clock
	hl      *render.Highlighter
	version int
}

func (f *TurnFiles) ID() string   { return f.id }
func (f *TurnFiles) Version() int { return f.version }

// ExpandsWithAll is true: expand-all shows the whole diffs.
func (f *TurnFiles) ExpandsWithAll() bool { return true }

// Files are the files the block shows.
func (f *TurnFiles) Files() []EditedFile { return f.files }

func (f *TurnFiles) Render(width int, st *theme.Styles, expanded bool) []string {
	add, del := sumCounts(f.files)
	out := []string{ansi.Truncate(st.Primary.Bold(true).Render("Files changed")+" "+st.Muted.Render(plural(len(f.files), "file"))+" "+
		changeCounts(fmt.Sprintf("+%d −%d", add, del), st), max(width, 1), "…")}
	budget := turnRows
	switch {
	case expanded:
		budget = 0
	case f.clock.Density == Compact:
		budget = 6
	}
	b := bodyCtx{width: max(width-2, 1), full: width, st: st, hl: f.hl, density: f.clock.Density,
		add: lipgloss.NewStyle().Foreground(st.T.DiffAdd), del: lipgloss.NewStyle().Foreground(st.T.DiffDel)}
	for _, ln := range f.clock.drawFiles(f.files, b, budget) {
		out = append(out, "  "+ln)
	}
	return out
}

// CopyText is the changes as a unified diff.
func (f *TurnFiles) CopyText() string {
	var b strings.Builder
	for _, x := range f.files {
		p := f.clock.shortPath(x.Path)
		fmt.Fprintf(&b, "--- %s\n+++ %s\n", p, p)
		for _, l := range x.Lines {
			if l.Sign == diffview.Gap {
				b.WriteString("@@ @@\n")
				continue
			}
			b.WriteString(string(l.Sign) + l.Text + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// turnBounds are the items of the turn item i is in: from after its prompt to before the next.
func (l *List) turnBounds(i int) (from, to int) {
	from, to = i, i
	for from > 0 && !isPrompt(l.items[from-1]) {
		from--
	}
	for to < len(l.items) && (to == i || !isPrompt(l.items[to])) {
		to++
	}
	return from, to
}

func isPrompt(it Item) bool {
	t, ok := it.(*TextItem)
	return ok && t.User
}

// NoteChanges records what a finished call changed, and brings the turn's "Files changed" block up to date when the turn
// has ended already.
func (l *List) NoteChanges(callID string, files []EditedFile) {
	i, ok := l.byID["t:"+callID]
	if !ok {
		return
	}
	row, ok := l.items[i].(*ToolRow)
	if !ok {
		return
	}
	row.SetChanges(files)
	from, to := l.turnBounds(i)
	for _, it := range l.items[from:to] {
		if f, ok := it.(*TurnFiles); ok {
			f.files = editsOf(l.items[from:to])
			f.version++
		}
	}
	l.Changed()
}
