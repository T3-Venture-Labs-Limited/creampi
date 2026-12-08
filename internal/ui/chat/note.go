package chat

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// A note is a piece of the agent's text that a tool call of the same turn follows ("I will read the session code first."); the
// text the turn ends on is its answer. The list decides which (see classify) and draws a note on the work's rail, after a `›`, one
// step dimmer than the answer: the answer stands apart, the notes read as part of the work.

const (
	noteMark       = "›"
	noteMarkRune   = '›'
	notePrefixCols = 4 // the rail, a space, the mark, a space
)

// RenderNote draws the text as a note: each line behind the rail, the first behind the mark too, in the dimmer colour.
func (a *AssistantText) RenderNote(width int, st *theme.Styles) []string {
	lines := a.render(&a.dim, a.md.Dim(), max(width-notePrefixCols, 1))
	rail := st.ToolRail.Render(railGlyph)
	first, rest := rail+" "+st.Muted.Render(noteMark)+" ", rail+"   "
	out := make([]string, 0, len(lines))
	for i, ln := range lines {
		switch {
		case i == 0:
			out = append(out, first+ln)
		case strings.TrimSpace(ansi.Strip(ln)) == "": // a blank line between paragraphs: the rail goes on
			out = append(out, rail)
		default:
			out = append(out, rest+ln)
		}
	}
	return out
}

// IsNote says whether the list classified this text as a note when it last looked.
func (a *AssistantText) IsNote() bool { return a.note }

// trimNotePrefix is a note's lines without the rail and the mark, for what wants the text alone.
func trimNotePrefix(lines []string) []string {
	out := make([]string, len(lines))
	for i, ln := range lines {
		if ansi.StringWidth(ln) <= notePrefixCols {
			out[i] = ""
			continue
		}
		out[i] = ansi.Cut(ln, notePrefixCols, ansi.StringWidth(ln))
	}
	return out
}
