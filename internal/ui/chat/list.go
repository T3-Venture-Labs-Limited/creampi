// Package chat is the transcript: a lazy list of items (design D5). Only the
// items that intersect the viewport are rendered, and rendering is cached by
// (item id, width, version, expanded), so scrolling and streaming never
// re-render the whole history.
package chat

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// Item is one transcript entry.
type Item interface {
	ID() string
	// Version changes whenever the item's content changes.
	Version() int
	// Render returns the item's lines for the given width (no trailing gap).
	Render(width int, st *theme.Styles, expanded bool) []string
}

type cacheKey struct {
	id       string
	width    int
	version  int
	expanded bool
	railNext bool // the gap line after the item carries the rail
	note     bool // a text drawn as a note
}

type pos struct{ idx, line int }

func (a pos) after(b pos) bool { return a.idx > b.idx || (a.idx == b.idx && a.line > b.line) }

// Cell is a point in the transcript's own coordinates, so a selection survives scrolling.
type Cell struct{ Idx, Line, Col int }

func (a Cell) before(b Cell) bool {
	if a.Idx != b.Idx {
		return a.Idx < b.Idx
	}
	if a.Line != b.Line {
		return a.Line < b.Line
	}
	return a.Col < b.Col
}

// List is the transcript view.
type List struct {
	Styles *theme.Styles

	items    []Item
	byID     map[string]int
	expanded map[string]bool

	width, height int // width is the item width: the viewport minus the gutter
	off           pos

	expandAll bool // every ExpandsWithAll item (tool rows) is shown whole

	fold map[string]string // member item id -> the TurnSummary that hides it until expanded

	Focused bool // the chat has the keyboard: the cursor is drawn
	// the selection (see selection.go): its two ends in content coordinates, who made it
	// and whether it takes whole lines
	anchor, head *Cell
	selOrigin    SelOrigin
	selLines     bool
	follow       bool
	newBelow     bool
	// holding is true while a mouse button is held in the chat: the view stays where it is
	// however much output arrives, so a drag selects what the pointer was on. heldFollow is
	// whether the list was following when the button went down, and heldScrolled whether the
	// view was moved since (the wheel, an edge scroll): following resumes only if it was not.
	holding, heldFollow, heldScrolled bool
	// the chat cursor (see cursor.go): where it is, whether there is one, the column vertical
	// moves aim for, and whether it stands on the last line of text so it follows new output
	cursor      Cell
	cursorOn    bool
	wantCol     int
	cursorAtEnd bool

	cache map[cacheKey][]string
	// tcache is each item's text layer (see textlayer.go), built only when asked for.
	tcache     map[string]textEntry
	textBuilds int
	// info is how tall each item was when it was last rendered, for the scrollbar (scrollbar.go)
	info map[string]lineInfo
	// Renders counts item renders (for tests and benchmarks).
	Renders int
}

// NewList makes an empty list that follows the bottom.
func NewList(st *theme.Styles) *List {
	return &List{Styles: st, byID: map[string]int{}, expanded: map[string]bool{}, fold: map[string]string{}, follow: true, cache: map[cacheKey][]string{}, tcache: map[string]textEntry{}, info: map[string]lineInfo{}}
}

// SetSize sets the viewport. A width change drops the render cache.
func (l *List) SetSize(vw, h int) {
	w := max(vw-Gutter-BarWidth, 1) // the gutter on the left, the scrollbar's column on the right
	if w != l.width {
		l.cache, l.tcache = map[cacheKey][]string{}, map[string]textEntry{}
	}
	l.width, l.height = w, h
	l.clamp()
	if l.follow {
		l.off = l.bottom()
	}
}

// Gutter is the left margin where the selection marker is drawn.
const Gutter = 2

// Width is the item width (viewport minus gutter).
func (l *List) Width() int { return l.width }

// Invalidate drops every cached rendering (after a theme switch).
func (l *List) Invalidate() {
	l.cache, l.tcache = map[cacheKey][]string{}, map[string]textEntry{}
	l.clamp()
}

// Height is the viewport height in rows.
func (l *List) Height() int { return l.height }

// Len is the number of items.
func (l *List) Len() int { return len(l.items) }

// IndexOf is the position of the item with this id, or -1.
func (l *List) IndexOf(id string) int {
	if i, ok := l.byID[id]; ok {
		return i
	}
	return -1
}

// Items returns the items (do not modify).
func (l *List) Items() []Item { return l.items }

// Reset replaces every item at once (history load) and pins to the bottom,
// rendering only what the viewport needs.
func (l *List) Reset(its []Item) {
	l.items = append([]Item(nil), its...)
	l.byID = make(map[string]int, len(its))
	for i, it := range l.items {
		l.byID[it.ID()] = i
	}
	l.cache, l.tcache, l.info = map[cacheKey][]string{}, map[string]textEntry{}, map[string]lineInfo{}
	l.follow, l.newBelow = true, false
	l.anchor, l.head = nil, nil // a highlight points into the old transcript
	l.cursorOn, l.cursorAtEnd = false, false
	l.classify()
	l.off = l.bottom()
}

// Append adds an item at the end.
func (l *List) Append(it Item) {
	l.byID[it.ID()] = len(l.items)
	l.items = append(l.items, it)
	if _, ok := it.(*ToolRow); ok {
		l.noteBefore(len(l.items) - 1)
	}
	l.Changed()
}

// insert puts an item at index i, keeping the view on what it was showing.
func (l *List) insert(i int, it Item) {
	i = min(max(i, 0), len(l.items))
	l.items = append(l.items[:i:i], append([]Item{it}, l.items[i:]...)...)
	l.byID = make(map[string]int, len(l.items))
	for j, x := range l.items {
		l.byID[x.ID()] = j
	}
	if i <= l.off.idx && len(l.items) > 1 {
		l.off.idx++
	}
	l.shiftIdx(i, 1)
}

// setFold makes the summary hide its members until it is expanded.
func (l *List) setFold(summary string, members []string) {
	for _, id := range members {
		l.fold[id] = summary
	}
}

// hiddenAt reports whether item i is folded away: a member of a summary that is
// in the list and not expanded.
func (l *List) hiddenAt(i int) bool {
	if tf, ok := l.items[i].(*TurnFiles); ok { // an opened fold shows the rows, and the diffs in them
		fi, ok := l.byID[tf.summary]
		return ok && l.effective(fi)
	}
	f, ok := l.fold[l.items[i].ID()]
	if !ok {
		return false
	}
	fi, ok := l.byID[f]
	return ok && !l.effective(fi)
}

// Remove deletes the item with this id, keeping the view where it was.
func (l *List) Remove(id string) {
	i, ok := l.byID[id]
	if !ok {
		return
	}
	_, wasTool := l.items[i].(*ToolRow)
	l.items = append(l.items[:i:i], l.items[i+1:]...)
	l.byID = map[string]int{}
	for j, it := range l.items {
		l.byID[it.ID()] = j
	}
	if i < l.off.idx {
		l.off.idx--
	} else if i == l.off.idx {
		l.off.line = 0
	}
	l.dropIdx(i)
	if wasTool { // a text may have been a note only because of this call
		l.classify()
	}
	l.Changed()
}

// Prepend adds items before the existing ones (history loading) without moving
// what the user is looking at.
func (l *List) Prepend(its ...Item) {
	if len(its) == 0 {
		return
	}
	l.items = append(append([]Item(nil), its...), l.items...)
	l.byID = map[string]int{}
	for i, it := range l.items {
		l.byID[it.ID()] = i
	}
	l.off.idx += len(its)
	l.shiftIdx(0, len(its))
	l.classify()
}

// settle makes the scroll offset fit the content as it is now. An item can get
// shorter without anyone calling Changed (a streamed Markdown reply is taller than
// its final rendering); a stale offset would then leave the start of the
// conversation cut off the top with room to spare below.
func (l *List) settle() {
	if l.follow {
		l.off = l.bottom()
		if l.Focused { // a cursor on the last line of text goes on to the new last line
			l.keepCursorAtEnd()
		}
		return
	}
	l.clamp()
}

// Visible returns the items that intersect the viewport.
func (l *List) Visible() []Item {
	l.settle()
	var out []Item
	rows := -l.off.line
	for i := l.off.idx; i < len(l.items) && rows < l.height; i++ {
		out = append(out, l.items[i])
		rows += len(l.lines(i))
	}
	return out
}

// Animating reports whether an item in view needs the animation clock. Items
// scrolled out of sight never keep the clock running.
func (l *List) Animating() bool {
	rows := -l.off.line
	for i := l.off.idx; i < len(l.items) && rows < l.height; i++ {
		if a, ok := l.items[i].(Animated); ok && a.Animating() {
			return true
		}
		rows += len(l.lines(i))
	}
	return false
}

// Get returns an item by id.
func (l *List) Get(id string) (Item, bool) {
	i, ok := l.byID[id]
	if !ok {
		return nil, false
	}
	return l.items[i], true
}

// Changed must be called after an item's content changed or one was added.
func (l *List) Changed() {
	if l.follow {
		l.off = l.bottom()
		return
	}
	l.newBelow = true
}

// ExpandsWithAll marks items the transcript-wide expand-all switch applies to
// (tool rows); other items keep only their own state.
type ExpandsWithAll interface{ ExpandsWithAll() bool }

// ExpandsWithAll is true: a tool row opens with expand-all.
func (t *ToolRow) ExpandsWithAll() bool { return true }

// opts reports whether the item at index i follows expand-all.
func (l *List) opts(i int) bool {
	e, ok := l.items[i].(ExpandsWithAll)
	return ok && e.ExpandsWithAll()
}

// effective is whether item i is shown expanded: its own toggle, flipped for an
// item that follows expand-all while that is on, so a row's space key still works.
func (l *List) effective(i int) bool {
	v := l.expanded[l.items[i].ID()]
	if l.expandAll && l.opts(i) {
		return !v
	}
	return v
}

// SetExpandedKeepView expands or collapses an item without moving the view: the lines above the
// item are unchanged, so leaving the offset alone keeps the item where it is on the screen. The
// list stops following new output unless the view is still at the bottom afterwards, so a click
// on a row near the bottom does not slide it away.
func (l *List) SetExpandedKeepView(id string, v bool) {
	l.settle()
	follow := l.follow
	l.follow = false // SetExpanded would pin the bottom; this one clamps and stays put
	l.SetExpanded(id, v)
	l.follow = follow && l.off == l.bottom()
	if l.follow {
		l.newBelow = false
	}
	l.clampCursor() // a line the cursor stood on may be gone
}

// Offset is the first line shown: the item and the line of it at the top of the view.
func (l *List) Offset() (idx, line int) {
	l.settle()
	return l.off.idx, l.off.line
}

// SetExpanded expands or collapses an item.
func (l *List) SetExpanded(id string, v bool) {
	if i, ok := l.byID[id]; ok && l.expandAll && l.opts(i) {
		v = !v // the stored toggle is relative to expand-all
	}
	l.expanded[id] = v
	if l.follow {
		l.off = l.bottom()
	} else {
		l.clamp() // a taller item may move the bottom; this is not new content
	}
}

// Expanded reports whether an item is shown expanded.
func (l *List) Expanded(id string) bool {
	if i, ok := l.byID[id]; ok {
		return l.effective(i)
	}
	return l.expanded[id]
}

// ToggleExpandAll opens every tool row, or folds them all back to the density
// setting. Each row's own toggle is cleared first, so the result is the same
// whatever was opened by hand. It reports whether expand-all is now on.
func (l *List) ToggleExpandAll() bool {
	for i, it := range l.items {
		if l.opts(i) {
			delete(l.expanded, it.ID())
		}
	}
	l.expandAll = !l.expandAll
	if l.follow {
		l.off = l.bottom()
	} else {
		l.clamp()
	}
	return l.expandAll
}

// ExpandAll reports whether expand-all is on.
func (l *List) ExpandAll() bool { return l.expandAll }

// Following reports whether the view is pinned to the bottom.
func (l *List) Following() bool { return l.follow }

// NewBelow reports unseen content below the viewport (show a hint).
func (l *List) NewBelow() bool { return !l.follow && l.newBelow }

// railNext reports whether item i and the item after it are both on the work-trail
// rail, so the gap between them continues the rail.
func (l *List) railNext(i int) bool {
	next := i + 1
	for next < len(l.items) && l.hiddenAt(next) {
		next++
	}
	if next >= len(l.items) {
		return false
	}
	return l.railedAt(i) && l.railedAt(next)
}

// railedAt says whether item i is drawn against the work rail: a tool row, a turn's summary or a note.
func (l *List) railedAt(i int) bool {
	if l.isNoteAt(i) {
		return true
	}
	r, ok := l.items[i].(Railed)
	return ok && r.Railed()
}

// isNoteAt says whether item i is a text drawn as a note: the list found a tool call of its turn after it, and it has
// something to show.
func (l *List) isNoteAt(i int) bool {
	a, ok := l.items[i].(*AssistantText)
	return ok && a.note && strings.TrimSpace(a.text) != ""
}

// IsNote says whether the item is drawn as a note.
func (l *List) IsNote(id string) bool {
	i, ok := l.byID[id]
	return ok && l.isNoteAt(i)
}

// classify finds the notes of every turn: a piece of the agent's text that a tool call of the same turn comes after. The text
// a turn ends on is its answer, and so is text that is still arriving until a tool call follows it. A turn runs from a prompt of
// the user to the next.
func (l *List) classify() {
	later := false // a tool call comes after this point in the turn
	for i := len(l.items) - 1; i >= 0; i-- {
		switch it := l.items[i].(type) {
		case *TextItem:
			if it.User {
				later = false
			}
		case *ToolRow:
			later = true
		case *AssistantText:
			it.note = later
		}
	}
}

// noteBefore marks the texts of the turn before item i (a tool row just added) as notes. It stops at the prompt, and at a text
// already marked: everything before that one was marked when the call after it was added.
func (l *List) noteBefore(i int) {
	for j := i - 1; j >= 0; j-- {
		switch it := l.items[j].(type) {
		case *TextItem:
			if it.User {
				return
			}
		case *AssistantText:
			if it.note {
				return
			}
			it.note = true
		}
	}
}

func (l *List) lines(i int) []string {
	if l.hiddenAt(i) {
		return nil // folded away: no rows and no gap
	}
	it := l.items[i]
	k := cacheKey{it.ID(), l.width, it.Version(), l.effective(i), l.railNext(i), l.isNoteAt(i)}
	if ls, ok := l.cache[k]; ok {
		return ls
	}
	l.Renders++
	var ls []string
	if a, ok := it.(*AssistantText); ok && k.note {
		ls = a.RenderNote(l.width, l.Styles)
	} else {
		ls = it.Render(l.width, l.Styles, k.expanded)
	}
	gap := "" // one blank line between items, or the rail where two rows are neighbours
	if k.railNext {
		gap = l.Styles.ToolRail.Render(railGlyph)
	}
	ls = append(ls[:len(ls):len(ls)], gap)
	l.info[it.ID()] = lineInfo{width: l.width, version: it.Version(), expanded: k.expanded, note: k.note, n: len(ls)}
	// Drop superseded versions of this item so the cache doesn't grow.
	for ck := range l.cache {
		if ck.id == k.id && (ck.version != k.version || ck.expanded != k.expanded || ck.railNext != k.railNext || ck.note != k.note) {
			delete(l.cache, ck)
		}
	}
	l.cache[k] = ls
	return ls
}

// bottom is the largest offset: the last line sits on the last viewport row.
func (l *List) bottom() pos {
	total := 0
	for i := len(l.items) - 1; i >= 0; i-- {
		n := len(l.lines(i))
		total += n
		if total >= l.height {
			return pos{i, total - l.height}
		}
	}
	return pos{}
}

func (l *List) clamp() {
	if len(l.items) == 0 {
		l.off = pos{}
		return
	}
	if l.off.idx >= len(l.items) {
		l.off = l.bottom()
	}
	if b := l.bottom(); l.off.after(b) {
		l.off = b
	}
	if n := len(l.lines(l.off.idx)); l.off.line >= n {
		l.off.line = max(n-1, 0)
	}
}

// Hold keeps the view still while a mouse button is held: output that arrives is counted as new
// below, not followed. Letting go (Hold(false)) resumes following if the list was following and
// the view was not moved meanwhile.
func (l *List) Hold(on bool) {
	switch {
	case on && !l.holding:
		l.settle()
		l.holding, l.heldFollow, l.heldScrolled = true, l.follow, false
		l.follow = false
	case !on && l.holding:
		l.holding = false
		if l.heldFollow && !l.heldScrolled {
			l.follow, l.newBelow = true, false
			l.off = l.bottom()
		}
		l.heldFollow, l.heldScrolled = false, false
	}
}

// Holding reports whether the view is held for a drag.
func (l *List) Holding() bool { return l.holding }

// ScrollBy moves the view by n lines (positive = down). Scrolling up stops
// following; reaching the bottom again resumes it.
func (l *List) ScrollBy(n int) {
	if len(l.items) == 0 || n == 0 {
		return
	}
	if n > 0 {
		rem := n
		for rem > 0 {
			avail := len(l.lines(l.off.idx)) - l.off.line
			if rem < avail {
				l.off.line += rem
				break
			}
			rem -= avail
			if l.off.idx+1 >= len(l.items) {
				l.off = l.bottom()
				break
			}
			l.off = pos{l.off.idx + 1, 0}
		}
	} else {
		rem := -n
		for rem > 0 {
			if rem <= l.off.line {
				l.off.line -= rem
				break
			}
			rem -= l.off.line
			if l.off.idx == 0 {
				l.off = pos{}
				break
			}
			l.off.idx--
			l.off.line = len(l.lines(l.off.idx))
		}
	}
	l.clamp()
	atBottom := !l.off.after(pos{l.bottom().idx, l.bottom().line}) && !pos(l.bottom()).after(l.off)
	if l.holding {
		l.heldScrolled = true // the user moved the view during the drag: it stays where they put it
		return
	}
	if n < 0 && !atBottom {
		l.follow = false
	}
	if atBottom {
		l.follow, l.newBelow = true, false
	}
}

// ScrollToTop jumps to the first line.
func (l *List) ScrollToTop() { l.off, l.follow = pos{}, false; l.clamp(); l.maybeFollow() }

// ScrollToBottom jumps to the last line and resumes following.
func (l *List) ScrollToBottom() { l.off, l.follow, l.newBelow = l.bottom(), true, false }

func (l *List) maybeFollow() {
	b := l.bottom()
	if l.off == b {
		l.follow, l.newBelow = true, false
	}
}

// View renders exactly height lines (padded below when the content is short).
// Each line gets the gutter; the cursor and a selection are drawn over the text.
func (l *List) View() string {
	l.settle()
	blank := strings.Repeat(" ", Gutter)
	frame := -1 // the item the chat's cursor is in: it is drawn as one selected entry, in the gutter
	if l.Focused && l.cursorOn && !l.HasVisual() && !l.HasMouseSelection() {
		frame = l.cursor.Idx
	}
	out := make([]string, 0, l.height)
	for i := l.off.idx; i < len(l.items) && len(out) < l.height; i++ {
		ls := l.lines(i)
		total := len(ls) - 1 // its text lines: the last one is the gap
		base := 0            // how many lines of the first item are above the view
		if i == l.off.idx {
			base = min(l.off.line, len(ls))
			ls = ls[base:]
		}
		for j, ln := range ls {
			pfx := blank
			if i == frame {
				pfx = l.frameGlyph(base+j, total)
			}
			if j == len(ls)-1 { // the gap line between items: no text, nothing to draw on
				if ln == "" {
					out = append(out, "")
				} else {
					out = append(out, blank+ln)
				}
				continue
			}
			out = append(out, pfx+l.marked(i, base+j, ln))
		}
	}
	if len(out) > l.height {
		out = out[:l.height]
	}
	for len(out) < l.height {
		out = append(out, "")
	}
	// the bar's column is the last one: every row is padded to it, so the bar is a straight line
	bar := l.barCells()
	full := Gutter + l.width
	for r, ln := range out {
		if w := ansi.StringWidth(ln); w < full {
			ln += strings.Repeat(" ", full-w)
		}
		out[r] = ln + bar[r]
	}
	return strings.Join(out, "\n")
}

// frameGlyph is the gutter of line r (0 = the item's first) of the selected entry, which is total
// lines tall: a bracket down the left edge, like Grok Build's frame around the entry you are on.
func (l *List) frameGlyph(r, total int) string {
	g := "│"
	switch {
	case total <= 1:
		g = "▌"
	case r == 0:
		g = "┌"
	case r == total-1:
		g = "└"
	}
	return l.Styles.Primary.Render(g) + " "
}

// ---- selection ----

// ItemAt returns the index of the item drawn on row y of the view (0 = the top row), or false
// for a blank row between items or past the end.
func (l *List) ItemAt(y int) (int, bool) {
	if y < 0 || y >= l.height {
		return 0, false
	}
	l.settle()
	row := 0
	for i := l.off.idx; i < len(l.items) && row < l.height; i++ {
		ls := l.lines(i)
		skip := 0
		if i == l.off.idx {
			skip = min(l.off.line, len(ls))
		}
		for j := skip; j < len(ls); j++ {
			if row == y {
				if j == len(ls)-1 { // the gap line between items
					return 0, false
				}
				return i, true
			}
			row++
		}
	}
	return 0, false
}

// CellAt maps a viewport row and a column inside the content to content coordinates.
func (l *List) CellAt(row, col int) (Cell, bool) {
	l.settle()
	if row < 0 || l.height == 0 {
		return Cell{}, false
	}
	left := 0
	for i := l.off.idx; i < len(l.items) && left <= row; i++ {
		ls := l.lines(i)
		start := 0
		if i == l.off.idx {
			start = min(l.off.line, len(ls))
		}
		content := len(ls)
		if content > 0 {
			content-- // the last entry is the gap line
		}
		for j := start; j < content; j++ {
			if left == row {
				return Cell{Idx: i, Line: j, Col: col}, true
			}
			left++
		}
		if len(ls) > 0 {
			left++ // the gap line
		}
	}
	return Cell{}, false
}
