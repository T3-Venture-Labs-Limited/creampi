package chat

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
)

// The selection is two ends in the transcript's own coordinates, so it survives scrolling and
// can span more than one screen. It is made by the mouse (a drag, a double or triple click) or
// by the keyboard (visual mode); both are painted and copied by the same code, which reads the
// text layer, so what is highlighted is what is copied and neither includes padding.

// SelOrigin says who made a selection.
type SelOrigin uint8

const (
	OriginMouse  SelOrigin = iota // a drag or a click: any key press clears it
	OriginVisual                  // visual mode: its own motion keys must not clear it
)

// SetSelection starts or extends a mouse selection. Both ends are in content coordinates and
// the head is where the drag is now (the cell under it is not included, as in any drag); a nil
// end or one that is not in the transcript clears it.
func (l *List) SetSelection(anchor, head *Cell) {
	l.setSel(anchor, head, OriginMouse, false)
}

// SetVisual sets a keyboard selection. The cell under the head is part of it, as in vim's
// visual mode, and with lines set whole lines are taken, as in V.
func (l *List) SetVisual(anchor, head Cell, lines bool) {
	l.setSel(&anchor, &head, OriginVisual, lines)
}

func (l *List) setSel(anchor, head *Cell, origin SelOrigin, lines bool) {
	if anchor == nil || head == nil || !l.valid(*anchor) || !l.valid(*head) {
		l.anchor, l.head = nil, nil // an end that is not in the transcript selects nothing
		return
	}
	a, h := *anchor, *head
	l.anchor, l.head, l.selOrigin, l.selLines = &a, &h, origin, lines
}

// valid reports whether c points at an item of the transcript.
func (l *List) valid(c Cell) bool {
	return c.Idx >= 0 && c.Idx < len(l.items) && c.Line >= 0 && c.Col >= 0
}

// Selection returns the two ends in transcript order.
func (l *List) Selection() (Cell, Cell, bool) {
	if l.anchor == nil || l.head == nil {
		return Cell{}, Cell{}, false
	}
	a, b := *l.anchor, *l.head
	if b.before(a) {
		a, b = b, a
	}
	return a, b, true
}

// SelectionAnchor is the end of the selection that stays put: where it was started.
func (l *List) SelectionAnchor() (Cell, bool) {
	if l.anchor == nil {
		return Cell{}, false
	}
	return *l.anchor, true
}

// SelectionOrigin is who made the selection (meaningful only while there is one).
func (l *List) SelectionOrigin() SelOrigin { return l.selOrigin }

// ClearSelectionText removes any selection, whoever made it.
func (l *List) ClearSelectionText() { l.anchor, l.head, l.selLines = nil, nil, false }

// HasSelection reports whether anything is selected.
func (l *List) HasSelection() bool { return l.anchor != nil && l.head != nil }

// HasMouseSelection reports whether text a mouse made is highlighted: what any key press clears.
func (l *List) HasMouseSelection() bool { return l.HasSelection() && l.selOrigin == OriginMouse }

// ClearMouseSelection removes a mouse highlight and leaves a keyboard selection alone.
func (l *List) ClearMouseSelection() {
	if l.HasMouseSelection() {
		l.ClearSelectionText()
	}
}

// HasVisual reports whether a keyboard selection is active.
func (l *List) HasVisual() bool { return l.HasSelection() && l.selOrigin == OriginVisual }

// ClearVisual removes a keyboard selection and leaves a mouse highlight alone.
func (l *List) ClearVisual() {
	if l.HasVisual() {
		l.ClearSelectionText()
	}
}

// clusterAt is the grapheme cluster that starts at display column col of a plain line, and its
// width. Past the end of the line it is empty with width 0.
func clusterAt(plain string, col int) (string, int) {
	rest := ansi.Cut(plain, col, col+16)
	if rest == "" {
		return "", 0
	}
	c, _, w, _ := uniseg.FirstGraphemeClusterInString(rest, -1)
	return c, w
}

// selEnd is the display column the selection ends before on the line of its last end b: the
// head of a drag is not included, the cell under a visual selection's head is.
func (l *List) selEnd(b Cell) int {
	if l.selOrigin != OriginVisual || l.selLines {
		return b.Col
	}
	_, w := clusterAt(l.plainLine(b.Idx, b.Line), b.Col)
	return b.Col + max(w, 1)
}

// selSpan is the part of one line the selection covers, as display columns of its text, or
// false when it covers none of it. The ends of the selection are given (in order) so a caller
// that asks about many lines orders them once. Padding, bars and margins are never covered:
// the span is always inside the line's text.
func (l *List) selSpan(idx, line int, tl TextLine, a, b Cell) (from, to int, ok bool) {
	if tl.Empty() {
		return 0, 0, false
	}
	if idx < a.Idx || (idx == a.Idx && line < a.Line) || idx > b.Idx || (idx == b.Idx && line > b.Line) {
		return 0, 0, false
	}
	from, to = tl.Start, tl.End
	if !l.selLines {
		if idx == a.Idx && line == a.Line {
			from = max(from, a.Col)
		}
		if idx == b.Idx && line == b.Line {
			to = min(to, l.selEnd(b))
		}
	}
	return from, to, from < to
}

// marked paints the part of one content line the selection covers in reverse video, keeping the
// line's own colours elsewhere. The gutter is added by the caller and is never highlighted.
func (l *List) marked(idx, line int, ln string) string {
	return l.markCursor(idx, line, l.markSelection(idx, line, ln))
}

// markCursor draws the cursor as one reverse cell on its line, and only while the chat has the
// keyboard. It is an overlay: it never changes the width of the line, so the layout cannot move.
// A line with no text is padded so there is a cell to draw it on.
func (l *List) markCursor(idx, line int, ln string) string {
	if !l.Focused || !l.cursorOn || l.cursor.Idx != idx || l.cursor.Line != line {
		return ln
	}
	col := l.cursor.Col
	plain := ansi.Strip(ln)
	cl, w := clusterAt(plain, col)
	if cl == "" || w == 0 {
		if pad := col - ansi.StringWidth(plain); pad > 0 {
			ln += strings.Repeat(" ", pad)
		}
		cl, w = " ", 1
		return ln + "\x1b[m" + l.Styles.Base.Reverse(true).Bold(true).Render(cl) + "\x1b[m"
	}
	return ansi.Cut(ln, 0, col) + "\x1b[m" + l.Styles.Base.Reverse(true).Bold(true).Render(cl) + "\x1b[m" + ansi.Cut(ln, col+w, ansi.StringWidth(ln))
}

// markSelection paints the selected part of a line (see marked).
func (l *List) markSelection(idx, line int, ln string) string {
	a, b, ok := l.Selection()
	if !ok || idx < a.Idx || idx > b.Idx || (idx == a.Idx && line < a.Line) || (idx == b.Idx && line > b.Line) {
		return ln
	}
	tl, ok := l.TextLineAt(idx, line)
	if !ok {
		return ln
	}
	from, to, ok := l.selSpan(idx, line, tl, a, b)
	if !ok {
		return ln
	}
	w := ansi.StringWidth(ln)
	mid := ansi.Strip(ansi.Cut(ln, from, to))
	return ansi.Cut(ln, 0, from) + "\x1b[m" + l.Styles.Primary.Reverse(true).Render(mid) + "\x1b[m" + ansi.Cut(ln, to, w)
}

// SelectedText is the plain text of the selection, as it would be typed:
//   - only text: no gutter, bar, border, left margin, colour or trailing blank;
//   - lines that were only wrapped are joined (with a space, or with nothing where a word was
//     cut), lines that start at a line break stay lines, and a paragraph break stays blank;
//   - indentation beyond the item's left margin (a nested list, code) is kept;
//   - each message or tool row starts on a line of its own.
func (l *List) SelectedText() string {
	a, b, ok := l.Selection()
	if !ok {
		return ""
	}
	var out []string
	for idx := max(a.Idx, 0); idx <= b.Idx && idx < len(l.items); idx++ {
		tls := l.textLines(idx)
		if tls == nil {
			continue // folded away
		}
		margin := l.margin(idx)
		var item []string
		lastBlank := true
		for line, tl := range tls {
			if idx == a.Idx && line < a.Line || idx == b.Idx && line > b.Line {
				continue
			}
			if tl.Empty() {
				if len(item) > 0 && !lastBlank {
					item = append(item, "") // a paragraph break inside the selection
					lastBlank = true
				}
				continue
			}
			from, to, ok := l.selSpan(idx, line, tl, a, b)
			if !ok {
				continue
			}
			piece := ansi.Cut(l.plainLine(idx, line), from, to)
			switch {
			case tl.Soft() && len(item) > 0 && !lastBlank && from == tl.Start:
				sep := " "
				if tl.Wrap == render.WrapGlued || joinsWithoutSpace(item[len(item)-1], piece) {
					sep = ""
				}
				item[len(item)-1] += sep + piece
			default:
				if from == tl.Start { // the whole start of the line is in: keep its indentation
					piece = strings.Repeat(" ", max(tl.Start-margin, 0)) + piece
				}
				item = append(item, piece)
			}
			lastBlank = false
		}
		for len(item) > 0 && item[len(item)-1] == "" {
			item = item[:len(item)-1]
		}
		out = append(out, item...)
	}
	return strings.Join(out, "\n")
}

// joinsWithoutSpace says two pieces of one wrapped paragraph meet where a space would be wrong:
// next to a Chinese, Japanese or Korean character, which is written without spaces.
func joinsWithoutSpace(before, after string) bool {
	if before == "" || after == "" {
		return false
	}
	last := []rune(before)[len([]rune(before))-1]
	first := []rune(after)[0]
	return isWide(last) || isWide(first)
}

func isWide(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}
