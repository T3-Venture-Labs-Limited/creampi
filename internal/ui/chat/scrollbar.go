package chat

import (
	"math"
	"strings"
)

// The scrollbar is a one-column track at the right edge of the chat with a thumb that shows how
// much of the transcript is in view and where. Its column is reserved whether or not it is
// drawn, so the transcript never reflows when a conversation grows past the screen.
//
// The size and place of the thumb come from how many lines the transcript has. Items that have
// been rendered at this width know exactly; the others (the history above the view that was never
// scrolled to) are estimated from their text and the width, and the estimate is replaced by the
// real count as soon as the item is rendered. The history is not rendered to draw a bar.

// BarWidth is the column the scrollbar takes at the right of the chat.
const BarWidth = 1

// lineInfo is what is known of an item's height: how many lines it had when it was last rendered.
type lineInfo struct {
	width    int
	version  int
	expanded bool
	note     bool
	n        int
}

// itemLines is how many lines item i takes (its gap line included): exact when it has been
// rendered at the present width and state, otherwise an estimate. A folded item takes none.
func (l *List) itemLines(i int) int {
	if l.hiddenAt(i) {
		return 0
	}
	it := l.items[i]
	if inf, ok := l.info[it.ID()]; ok && inf.width == l.width && inf.version == it.Version() && inf.expanded == l.effective(i) && inf.note == l.isNoteAt(i) {
		return inf.n
	}
	return l.estimateLines(it)
}

// estimateLines guesses an item's height from its text: each line of the text wraps to
// ceil(length/width) rows, and a gap follows. Items without text count as two lines.
func (l *List) estimateLines(it Item) int {
	c, ok := it.(Copier)
	if !ok {
		return 2
	}
	text := c.CopyText()
	w := max(l.width, 1)
	n := 0
	for _, ln := range strings.Split(text, "\n") {
		n += max((len([]rune(ln))+w-1)/w, 1)
	}
	return max(n, 1) + 1
}

// totalLines is the number of lines in the transcript, and how many are above the first line of
// the view.
func (l *List) totalLines() (total, above int) {
	for i := range l.items {
		n := l.itemLines(i)
		if i < l.off.idx {
			above += n
		} else if i == l.off.idx {
			above += min(l.off.line, n)
		}
		total += n
	}
	return total, above
}

// Thumb is where the scrollbar's thumb sits: its top row and its height within the bar. ok is
// false when the whole transcript fits in the view and there is no thumb.
func (l *List) Thumb() (top, size int, ok bool) {
	l.settle()
	if l.height < 1 || len(l.items) == 0 {
		return 0, 0, false
	}
	total, above := l.totalLines()
	if total <= l.height {
		return 0, 0, false
	}
	size = int(math.Round(float64(l.height) * float64(l.height) / float64(total)))
	size = min(max(size, 1), l.height)
	room := l.height - size
	switch {
	case l.off == (pos{}):
		top = 0
	case l.off == l.bottom():
		top = room // at the end the thumb is at the end, whatever the estimate says
	default:
		span := max(total-l.height, 1)
		top = int(math.Round(float64(above) / float64(span) * float64(room)))
		top = min(max(top, 0), room)
		if room > 0 { // not at an end of the transcript: not at an end of the bar either
			top = min(max(top, 1), max(room-1, 1))
		}
	}
	return top, size, true
}

// ScrollToThumb scrolls so that the thumb's top is at row top of the bar: the view's first line
// becomes the matching fraction of the transcript.
func (l *List) ScrollToThumb(top int) {
	_, size, ok := l.Thumb()
	if !ok {
		return
	}
	room := max(l.height-size, 1)
	top = min(max(top, 0), room)
	total, _ := l.totalLines()
	target := int(math.Round(float64(top) / float64(room) * float64(max(total-l.height, 0))))
	l.scrollToLine(target, top == room)
}

// scrollToLine puts transcript line n (0-based, counted over every item) at the top of the view.
// atEnd goes to the very bottom, so the view follows again.
func (l *List) scrollToLine(n int, atEnd bool) {
	if atEnd {
		l.ScrollToBottom()
		return
	}
	for i := range l.items {
		h := l.itemLines(i)
		if n < h {
			l.off = pos{i, n}
			break
		}
		n -= h
	}
	l.follow = false
	l.clamp()
	l.maybeFollow()
	l.syncFollow()
	if l.holding {
		l.heldScrolled = true
	}
}

// barCells builds the bar's glyph for every row: a faint track with the thumb in the muted
// colour (the accent while the chat has the keyboard), or blanks when there is no thumb.
func (l *List) barCells() []string {
	cells := make([]string, l.height)
	top, size, ok := l.Thumb()
	for r := range cells {
		switch {
		case !ok:
			cells[r] = " "
		case r >= top && r < top+size:
			if l.Focused {
				cells[r] = l.Styles.Primary.Render("┃")
			} else {
				cells[r] = l.Styles.Muted.Render("┃")
			}
		default:
			cells[r] = l.Styles.Faint.Render("│")
		}
	}
	return cells
}
