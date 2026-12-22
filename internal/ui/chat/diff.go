package chat

import (
	"strconv"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/diffview"
)

// wideDiff is the chat width from which a diff is drawn side by side.
const wideDiff = 160

// diffLine and the functions below are the diffview package, which the diff viewer shares.
type diffLine = diffview.Line

func diffCounts(lines []diffLine) (add, del int) { return diffview.Counts(lines) }
func diffContents(o, n string) []diffLine        { return diffview.FromContents(o, n) }
func parsePiDiff(d string) []diffLine            { return diffview.ParsePi(d) }
func diffFromArgs(a map[string]any) []diffLine   { return diffview.FromEdits(a) }
func untab(s string) string                      { return diffview.Untab(s) }

// editDiff is the diff an edit or write row shows: Pi's own diff of the real file
// when the call has finished, else the call's own old and new text, and for a write
// the difference from the file as it was before.
func EditDiff(t *ToolRow) []diffview.Line { return editDiff(t) }

func editDiff(t *ToolRow) []diffLine {
	if d, ok := t.details["diff"].(string); ok && d != "" {
		return parsePiDiff(d)
	}
	if t.Name == "write" {
		return writeDiff(t)
	}
	return diffFromArgs(t.args)
}

// writeDiff shows a write as a diff against the file before it (when the app saw
// it), as all-added lines for a new file, and as all-added lines of the written
// content when the earlier state is unknown (a loaded history).
func writeDiff(t *ToolRow) []diffLine {
	content := t.str("content")
	if content == "" {
		return nil
	}
	if t.before.known && t.before.existed {
		return diffContents(t.before.text, content)
	}
	lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	out := make([]diffLine, len(lines))
	for i, ln := range lines {
		out[i] = diffLine{Sign: '+', New: strconv.Itoa(i + 1), Text: untab(ln)}
	}
	return out
}

// maxColouredDiff is the longest diff whose lines are coloured by file type: each line goes through the highlighter.
const maxColouredDiff = 1500

// editBody shows an edit as a coloured diff, side by side on a wide chat.
func editBody(t *ToolRow, c bodyCtx) toolBody {
	if t.Status == ToolError {
		return plainBody(t, c)
	}
	lines := editDiff(t)
	if len(lines) == 0 {
		return plainBody(t, c)
	}
	rows, total := diffRows(lines, t.str("path"), c, c.want)
	return toolBody{lines: rows, total: total}
}

// diffRows draws a diff of the file called name for the chat: syntax colours, and tinted lines behind what was added and
// removed. want is how many rows to give (0 for all); a cut diff begins one line before the first change. total is how
// many rows there are in all.
func diffRows(lines []diffLine, name string, c bodyCtx, want int) (rows []string, total int) {
	if want > 0 {
		first := 0
		for first < len(lines) && lines[first].Sign != '+' && lines[first].Sign != '-' {
			first++
		}
		if first > 1 && first < len(lines) {
			lines = lines[first-1:]
		}
	}
	th := c.st.T
	pal := diffview.Palette{Faint: c.st.Faint, Muted: c.st.Muted, Add: c.add, Del: c.del,
		WordAdd: diffview.Mix(th.DiffAdd, th.Bg, 0.6), WordDel: diffview.Mix(th.DiffDel, th.Bg, 0.6),
		LineAdd: diffview.Mix(th.DiffAdd, th.Bg, 0.84), LineDel: diffview.Mix(th.DiffDel, th.Bg, 0.84)}
	if c.hl != nil && len(lines) <= maxColouredDiff {
		pal.Hl = diffview.ColourFor(c.hl, name)
	}
	rows = diffview.Render(lines, c.width, c.full >= wideDiff, pal, diffview.Options{Words: true}, nil).Rows
	total = len(rows)
	if want > 0 && total > want {
		rows = rows[:want]
	}
	return rows, total
}
