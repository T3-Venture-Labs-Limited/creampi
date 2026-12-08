package chat

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/vimkeys"
)

// The chat cursor sits on one character of the transcript's text. It is a position in the
// transcript's own coordinates (the same Cell the selection uses), so it stays where it is while
// output streams in and the view scrolls. It only ever sits on text the text layer reports:
// never on the gutter, a bar, a border, or the padding after the end of a line. A line with no
// text (a gap between paragraphs) is somewhere it can stand, at column 0, as in vim.

// scrollMargin is how many lines the view keeps between the cursor and the top or bottom edge.
const scrollMargin = 2

// cluster is one grapheme cluster of a line's text and where it starts.
type cluster struct {
	col, w int
	text   string
}

// clustersOf lists the clusters of the text of line (idx, line). A zero-width one (a tab, a
// combining mark that did not join) is left out: the cursor cannot stand on nothing.
func (l *List) clustersOf(idx, line int) []cluster {
	tl, ok := l.TextLineAt(idx, line)
	if !ok || tl.Empty() {
		return nil
	}
	txt := ansi.Cut(l.plainLine(idx, line), tl.Start, tl.End)
	var out []cluster
	col := tl.Start
	g := uniseg.NewGraphemes(txt)
	for g.Next() {
		if w := g.Width(); w > 0 {
			out = append(out, cluster{col: col, w: w, text: g.Str()})
			col += w
		}
	}
	return out
}

// lineRef names one content line of the transcript.
type lineRef struct{ idx, line int }

// contentLines is how many lines item idx has to stand on (its gap line excluded), or 0 for an
// item folded away.
func (l *List) contentLines(idx int) int {
	if idx < 0 || idx >= len(l.items) || l.hiddenAt(idx) {
		return 0
	}
	return max(len(l.lines(idx))-1, 0)
}

// nextLine and prevLine step to the adjacent content line, over items and past folded ones.
func (l *List) nextLine(r lineRef) (lineRef, bool) {
	if r.line+1 < l.contentLines(r.idx) {
		return lineRef{r.idx, r.line + 1}, true
	}
	for i := r.idx + 1; i < len(l.items); i++ {
		if l.contentLines(i) > 0 {
			return lineRef{i, 0}, true
		}
	}
	return r, false
}

func (l *List) prevLine(r lineRef) (lineRef, bool) {
	if r.line > 0 {
		return lineRef{r.idx, r.line - 1}, true
	}
	for i := r.idx - 1; i >= 0; i-- {
		if n := l.contentLines(i); n > 0 {
			return lineRef{i, n - 1}, true
		}
	}
	return r, false
}

// firstLine and lastLine are the first and the last content line of the transcript.
func (l *List) firstLine() (lineRef, bool) {
	for i := 0; i < len(l.items); i++ {
		if l.contentLines(i) > 0 {
			return lineRef{i, 0}, true
		}
	}
	return lineRef{}, false
}

func (l *List) lastLine() (lineRef, bool) {
	for i := len(l.items) - 1; i >= 0; i-- {
		if n := l.contentLines(i); n > 0 {
			return lineRef{i, n - 1}, true
		}
	}
	return lineRef{}, false
}

// lastTextLine is the last content line that has text in it: the "last line" the view follows.
func (l *List) lastTextLine() (lineRef, bool) {
	r, ok := l.lastLine()
	for ok {
		if tl, has := l.TextLineAt(r.idx, r.line); has && !tl.Empty() {
			return r, true
		}
		r, ok = l.prevLine(r)
	}
	return lineRef{}, false
}

// wantCol is the column vertical moves aim for: the one the cursor last chose on purpose.
// onLine puts the cursor on a line at the nearest cluster to that column.
func (l *List) onLine(r lineRef, want int) {
	cs := l.clustersOf(r.idx, r.line)
	col := 0
	if len(cs) > 0 {
		col = cs[0].col
		for _, c := range cs {
			if c.col <= want {
				col = c.col
			}
		}
	}
	l.cursor, l.cursorOn = Cell{Idx: r.idx, Line: r.line, Col: col}, true
}

// Cursor is the cell the cursor is on.
func (l *List) Cursor() (Cell, bool) { return l.cursor, l.cursorOn }

// CursorItem is the item the cursor is in.
func (l *List) CursorItem() (Item, bool) {
	if !l.cursorOn || l.cursor.Idx < 0 || l.cursor.Idx >= len(l.items) {
		return nil, false
	}
	return l.items[l.cursor.Idx], true
}

// SetCursor puts the cursor on a cell without moving the view: a click is on something that is
// on the screen already.
func (l *List) SetCursor(c Cell) {
	if !l.valid(c) || l.hiddenAt(min(c.Idx, len(l.items)-1)) {
		return
	}
	l.onLine(lineRef{c.Idx, min(c.Line, max(l.contentLines(c.Idx)-1, 0))}, c.Col)
	l.wantCol = l.cursor.Col
	l.syncFollow()
}

// lineRow is the screen row of a content line, counted from the top of the view: negative above
// it, height or more below it.
func (l *List) lineRow(r lineRef) int {
	l.settle()
	row := -l.off.line
	if r.idx >= l.off.idx {
		for i := l.off.idx; i < r.idx; i++ {
			row += len(l.lines(i))
		}
		return row + r.line
	}
	row = -l.off.line
	for i := l.off.idx - 1; i >= r.idx; i-- {
		row -= len(l.lines(i))
	}
	return row + r.line
}

// CursorVisible reports whether the cursor's line is inside the view.
func (l *List) CursorVisible() bool {
	if !l.cursorOn {
		return false
	}
	row := l.lineRow(lineRef{l.cursor.Idx, l.cursor.Line})
	return row >= 0 && row < l.height
}

// EnterChat is called when the chat takes the keyboard: the cursor stays where it last was if
// that is still on the screen, and otherwise goes to the last line of text in view.
func (l *List) EnterChat() {
	l.settle()
	l.clampCursor()
	if l.CursorVisible() {
		l.syncFollow()
		return
	}
	row := l.height - 1
	for ; row >= 0; row-- {
		if r, ok := l.lineAtRow(row); ok {
			if tl, has := l.TextLineAt(r.idx, r.line); has && !tl.Empty() {
				l.onLine(r, 0)
				l.wantCol = l.cursor.Col
				l.syncFollow()
				return
			}
		}
	}
	// nothing with text is in view: the last line of text there is
	if r, ok := l.lastTextLine(); ok {
		l.onLine(r, 0)
		l.wantCol = l.cursor.Col
		l.syncFollow()
		l.ensureCursorVisible()
	}
}

// lineAtRow is the content line drawn on a screen row of the view, if there is one.
func (l *List) lineAtRow(row int) (lineRef, bool) {
	c, ok := l.CellAt(row, 0)
	return lineRef{c.Idx, c.Line}, ok
}

// clampCursor brings a cursor that no longer points at a line back onto one: the transcript
// changed under it (a new width, a history reload, a fold).
func (l *List) clampCursor() {
	if !l.cursorOn {
		return
	}
	i := min(max(l.cursor.Idx, 0), len(l.items)-1)
	if len(l.items) == 0 {
		l.cursorOn = false
		return
	}
	if l.contentLines(i) == 0 { // folded away, or has no lines: the nearest one that has
		r, ok := l.nextLine(lineRef{i, 1 << 20})
		if !ok {
			r, ok = l.prevLine(lineRef{i, 0})
		}
		if !ok {
			l.cursorOn = false
			return
		}
		l.onLine(r, l.wantCol)
		return
	}
	line := min(max(l.cursor.Line, 0), l.contentLines(i)-1)
	if line != l.cursor.Line || i != l.cursor.Idx {
		l.onLine(lineRef{i, line}, l.wantCol)
		return
	}
	// the column may have fallen off a line that is shorter now
	l.onLine(lineRef{i, line}, l.cursor.Col)
}

// syncFollow ties following to the cursor: the view follows new output only while the cursor is
// on the last line of text, where it then keeps to the end; anywhere else it stays put.
func (l *List) syncFollow() {
	if !l.cursorOn || l.holding {
		return
	}
	if last, ok := l.lastTextLine(); ok && last.idx == l.cursor.Idx && last.line == l.cursor.Line {
		l.cursorAtEnd = true
		return
	}
	l.cursorAtEnd = false
	l.follow = false
}

// keepCursorAtEnd moves a cursor that stood on the last line of text to the new last line, so a
// reply streaming in is followed by the cursor as well as the view.
func (l *List) keepCursorAtEnd() {
	if !l.cursorOn || !l.cursorAtEnd || !l.follow {
		return
	}
	if last, ok := l.lastTextLine(); ok && (last.idx != l.cursor.Idx || last.line != l.cursor.Line) {
		l.onLine(last, l.wantCol)
	}
}

// ensureCursorVisible scrolls the view just enough that the cursor's line is inside it with a
// margin of two lines (less on a very small view), without ever scrolling past either end.
func (l *List) ensureCursorVisible() {
	if !l.cursorOn || len(l.items) == 0 {
		return
	}
	margin := min(scrollMargin, max((l.height-1)/2, 0))
	row := l.lineRow(lineRef{l.cursor.Idx, l.cursor.Line})
	switch {
	case row < margin:
		l.scrollKeepingHold(row - margin)
	case row > l.height-1-margin:
		l.scrollKeepingHold(row - (l.height - 1 - margin))
	}
}

// scrollKeepingHold scrolls by n lines. While the cursor is not on the last line the list is not
// following, whatever the scroll reached.
func (l *List) scrollKeepingHold(n int) {
	l.ScrollBy(n)
	l.syncFollow()
	if l.cursorAtEnd {
		return
	}
	l.follow = false
}

// MoveCursor applies a motion. It reports whether the cursor moved.
func (l *List) MoveCursor(a vimkeys.Action) bool {
	if !l.cursorOn {
		return false
	}
	l.settle()
	l.clampCursor()
	before := l.cursor
	cur := lineRef{l.cursor.Idx, l.cursor.Line}
	switch a {
	case vimkeys.Left, vimkeys.Right:
		l.moveHorizontal(cur, a == vimkeys.Right)
		l.wantCol = l.cursor.Col
	case vimkeys.Down:
		if r, ok := l.nextLine(cur); ok {
			l.onLine(r, l.wantCol)
		}
	case vimkeys.Up:
		if r, ok := l.prevLine(cur); ok {
			l.onLine(r, l.wantCol)
		}
	case vimkeys.WordForward:
		l.wordForward(cur)
		l.wantCol = l.cursor.Col
	case vimkeys.WordBack:
		l.wordBack(cur)
		l.wantCol = l.cursor.Col
	case vimkeys.LineStart:
		l.onLine(cur, 0)
		l.wantCol = l.cursor.Col
	case vimkeys.LineEnd:
		l.onLine(cur, 1<<20)
		l.wantCol = 1 << 20 // vim's $ sticks to the end of every line it then moves over
	case vimkeys.FirstLine:
		if r, ok := l.firstLine(); ok {
			l.onLine(r, 0)
			l.wantCol = l.cursor.Col
		}
	case vimkeys.LastLine:
		if r, ok := l.lastTextLine(); ok {
			l.onLine(r, 0)
			l.wantCol = l.cursor.Col
		}
	case vimkeys.HalfPageDown, vimkeys.HalfPageUp, vimkeys.PageDown, vimkeys.PageUp:
		n := max(l.height, 2)
		if a == vimkeys.HalfPageDown || a == vimkeys.HalfPageUp {
			n = max(l.height/2, 1)
		}
		if a == vimkeys.HalfPageUp || a == vimkeys.PageUp {
			n = -n
		}
		l.moveLines(cur, n)
	case vimkeys.NextItem:
		for i := cur.idx + 1; i < len(l.items); i++ {
			if l.contentLines(i) > 0 {
				l.onLine(lineRef{i, 0}, 0)
				l.wantCol = l.cursor.Col
				break
			}
		}
	case vimkeys.PrevItem:
		if cur.line > 0 { // the first line of this item, then the one before it
			l.onLine(lineRef{cur.idx, 0}, 0)
			l.wantCol = l.cursor.Col
			break
		}
		for i := cur.idx - 1; i >= 0; i-- {
			if l.contentLines(i) > 0 {
				l.onLine(lineRef{i, 0}, 0)
				l.wantCol = l.cursor.Col
				break
			}
		}
	case vimkeys.NextText, vimkeys.PrevText, vimkeys.NextAnswer, vimkeys.PrevAnswer, vimkeys.NextPrompt, vimkeys.PrevPrompt:
		l.jump(cur, a)
	default:
		return false
	}
	l.syncFollow()
	switch a {
	case vimkeys.LastLine: // the ends are jumps across the whole transcript: go straight there
		l.ScrollToBottom()
		l.follow = l.cursorAtEnd
	case vimkeys.FirstLine:
		l.ScrollToTop()
	case vimkeys.NextText, vimkeys.PrevText, vimkeys.NextAnswer, vimkeys.PrevAnswer, vimkeys.NextPrompt, vimkeys.PrevPrompt:
		if l.cursor != before {
			l.showFromStart()
		}
	default:
		l.ensureCursorVisible()
	}
	return l.cursor != before
}

// moveLines moves the cursor n lines (negative = up), stopping at the ends of the transcript.
func (l *List) moveLines(cur lineRef, n int) {
	r := cur
	for ; n > 0; n-- {
		next, ok := l.nextLine(r)
		if !ok {
			break
		}
		r = next
	}
	for ; n < 0; n++ {
		prev, ok := l.prevLine(r)
		if !ok {
			break
		}
		r = prev
	}
	l.onLine(r, l.wantCol)
}

// moveHorizontal moves one cluster along the line and stops at its ends.
func (l *List) moveHorizontal(cur lineRef, right bool) {
	cs := l.clustersOf(cur.idx, cur.line)
	at := -1
	for i, c := range cs {
		if c.col <= l.cursor.Col {
			at = i
		}
	}
	switch {
	case at < 0:
		return
	case right && at+1 < len(cs):
		at++
	case !right && at > 0:
		at--
	}
	l.cursor.Col = cs[at].col
}

// ---- words ----

type wordClass int

const (
	classSpace wordClass = iota
	classWord
	classPunct
)

func classOf(text string) wordClass {
	r := []rune(text)[0]
	switch {
	case unicode.IsSpace(r):
		return classSpace
	case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || r >= 0x80 && !unicode.IsPunct(r) && !unicode.IsSymbol(r):
		return classWord
	}
	return classPunct
}

// cursorPos is a cluster of a line: where a word motion stands.
type cursorPos struct {
	r  lineRef
	ci int
}

func (l *List) curPos(cur lineRef) cursorPos {
	cs := l.clustersOf(cur.idx, cur.line)
	at := 0
	for i, c := range cs {
		if c.col <= l.cursor.Col {
			at = i
		}
	}
	return cursorPos{cur, at}
}

// nextPos and prevPos step one cluster along the transcript, from the end of a line to the start
// of the next one. A line with no text is stepped over.
func (l *List) nextPos(p cursorPos) (cursorPos, bool) {
	if p.ci+1 < len(l.clustersOf(p.r.idx, p.r.line)) {
		return cursorPos{p.r, p.ci + 1}, true
	}
	r := p.r
	for {
		next, ok := l.nextLine(r)
		if !ok {
			return p, false
		}
		r = next
		if len(l.clustersOf(r.idx, r.line)) > 0 {
			return cursorPos{r, 0}, true
		}
	}
}

func (l *List) prevPos(p cursorPos) (cursorPos, bool) {
	if p.ci > 0 {
		return cursorPos{p.r, p.ci - 1}, true
	}
	r := p.r
	for {
		prev, ok := l.prevLine(r)
		if !ok {
			return p, false
		}
		r = prev
		if cs := l.clustersOf(r.idx, r.line); len(cs) > 0 {
			return cursorPos{r, len(cs) - 1}, true
		}
	}
}

func (l *List) classAt(p cursorPos) wordClass {
	cs := l.clustersOf(p.r.idx, p.r.line)
	if p.ci >= len(cs) {
		return classSpace
	}
	return classOf(cs[p.ci].text)
}

func (l *List) place(p cursorPos) {
	cs := l.clustersOf(p.r.idx, p.r.line)
	if p.ci < len(cs) {
		l.cursor, l.cursorOn = Cell{Idx: p.r.idx, Line: p.r.line, Col: cs[p.ci].col}, true
	}
}

// wordForward is vim's w: to the start of the next word, over the end of a line if need be.
func (l *List) wordForward(cur lineRef) {
	p := l.curPos(cur)
	class := l.classAt(p)
	for class != classSpace {
		next, ok := l.nextPos(p)
		if !ok {
			l.place(l.lastCluster(p))
			return
		}
		crossed := next.r != p.r
		p = next
		if crossed || l.classAt(p) != class { // another word, or the next line
			class = classSpace
			if l.classAt(p) == classSpace {
				break
			}
			l.place(p)
			return
		}
	}
	for l.classAt(p) == classSpace {
		next, ok := l.nextPos(p)
		if !ok {
			l.place(l.lastCluster(p))
			return
		}
		p = next
	}
	l.place(p)
}

// lastCluster is p moved to the last cluster of the last line of text.
func (l *List) lastCluster(p cursorPos) cursorPos {
	if r, ok := l.lastTextLine(); ok {
		return cursorPos{r, max(len(l.clustersOf(r.idx, r.line))-1, 0)}
	}
	return p
}

// wordBack is vim's b: to the start of the word before the cursor, or of this word when the
// cursor is inside it.
func (l *List) wordBack(cur lineRef) {
	p := l.curPos(cur)
	prev, ok := l.prevPos(p)
	if !ok {
		l.place(p)
		return
	}
	p = prev
	for l.classAt(p) == classSpace {
		prev, ok = l.prevPos(p)
		if !ok {
			l.place(p)
			return
		}
		p = prev
	}
	class := l.classAt(p)
	for {
		prev, ok = l.prevPos(p)
		if !ok || prev.r != p.r || l.classAt(prev) != class {
			break
		}
		p = prev
	}
	l.place(p)
}

// shiftIdx makes room for items added at i: the cursor and the selection keep pointing at the
// same text.
func (l *List) shiftIdx(from, by int) {
	if l.cursorOn && l.cursor.Idx >= from {
		l.cursor.Idx += by
	}
	if l.anchor != nil && l.head != nil {
		if l.anchor.Idx >= from {
			l.anchor.Idx += by
		}
		if l.head.Idx >= from {
			l.head.Idx += by
		}
	}
}

// dropIdx closes the gap an item left: a selection that touched it goes, the cursor moves to
// the nearest line that is still there.
func (l *List) dropIdx(i int) {
	if l.anchor != nil && l.head != nil {
		if l.anchor.Idx == i || l.head.Idx == i {
			l.ClearSelectionText()
		} else {
			if l.anchor.Idx > i {
				l.anchor.Idx--
			}
			if l.head.Idx > i {
				l.head.Idx--
			}
		}
	}
	if l.cursorOn && l.cursor.Idx > i {
		l.cursor.Idx--
	}
}

// ToggleItem expands or collapses the item the cursor is in, keeping the cursor on the screen.
func (l *List) ToggleItem() {
	it, ok := l.CursorItem()
	if !ok {
		return
	}
	l.SetExpandedKeepView(it.ID(), !l.Expanded(it.ID()))
	l.clampCursor()
	l.syncFollow()
	l.ensureCursorVisible()
}

// ParagraphAt is the first and last rendered line of the paragraph the line is in: the run of
// lines with text around it, within its item. It reports false for a line with no text.
func (l *List) ParagraphAt(idx, line int) (first, last int, ok bool) {
	tl := l.textLines(idx)
	if line < 0 || line >= len(tl) || tl[line].Empty() {
		return 0, 0, false
	}
	first, last = line, line
	for first > 0 && !tl[first-1].Empty() {
		first--
	}
	for last+1 < len(tl) && !tl[last+1].Empty() {
		last++
	}
	return first, last, true
}

// The jumps go from piece of text to piece of text. A piece is a prompt, a note or an answer; the three sizes of the move stop on
// more or fewer of them (see jumpSet).

type textKind int

const (
	kindNone textKind = iota
	kindPrompt
	kindNote
	kindAnswer
)

// textKindAt is what item i is for the jumps, or kindNone for a tool row, reasoning, a notice, a rule, an item with no text and
// anything folded away.
func (l *List) textKindAt(i int) textKind {
	if l.contentLines(i) == 0 {
		return kindNone
	}
	switch it := l.items[i].(type) {
	case *TextItem:
		if strings.TrimSpace(it.text) == "" {
			return kindNone
		}
		if it.User {
			return kindPrompt
		}
		return kindAnswer
	case *AssistantText:
		if strings.TrimSpace(it.text) == "" {
			return kindNone
		}
		if l.isNoteAt(i) {
			return kindNote
		}
		return kindAnswer
	}
	return kindNone
}

// jumpSet is what a jump stops on.
func jumpSet(a vimkeys.Action) func(textKind) bool {
	switch a {
	case vimkeys.NextText, vimkeys.PrevText:
		return func(k textKind) bool { return k != kindNone }
	case vimkeys.NextAnswer, vimkeys.PrevAnswer:
		return func(k textKind) bool { return k == kindPrompt || k == kindAnswer }
	}
	return func(k textKind) bool { return k == kindPrompt }
}

// jump moves the cursor to the first line of the next or previous piece of text of the size the action names. A backward jump
// from inside a piece of that size goes to the piece's own first line first. At the first or the last stop nothing moves.
func (l *List) jump(cur lineRef, a vimkeys.Action) {
	in := jumpSet(a)
	switch a {
	case vimkeys.NextText, vimkeys.NextAnswer, vimkeys.NextPrompt:
		for i := cur.idx + 1; i < len(l.items); i++ {
			if in(l.textKindAt(i)) {
				l.onLine(lineRef{i, 0}, 0)
				l.wantCol = l.cursor.Col
				return
			}
		}
	default:
		if cur.line > 0 && in(l.textKindAt(cur.idx)) {
			l.onLine(lineRef{cur.idx, 0}, 0)
			l.wantCol = l.cursor.Col
			return
		}
		for i := cur.idx - 1; i >= 0; i-- {
			if in(l.textKindAt(i)) {
				l.onLine(lineRef{i, 0}, 0)
				l.wantCol = l.cursor.Col
				return
			}
		}
	}
}

// showFromStart scrolls so that a piece of text the cursor jumped to can be read from its first line: when it does not fit
// below that line, the line goes two rows below the top of the chat. Otherwise the view moves only as far as the cursor needs.
func (l *List) showFromStart() {
	l.ensureCursorVisible()
	r := lineRef{l.cursor.Idx, l.cursor.Line}
	row := l.lineRow(r)
	if rest := l.contentLines(r.idx) - 1 - r.line; row < 0 || row+rest >= l.height {
		l.scrollKeepingHold(row - scrollMargin)
	}
}
