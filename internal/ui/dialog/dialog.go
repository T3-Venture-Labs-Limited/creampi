// Package dialog is the shared frame and stack for every creampi picker and
// every extension dialog (design D8).
package dialog

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// Item is one row. A header is a rule, not a choice.
type Item struct {
	Label  string
	Hint   string
	Header bool
	// Title makes a header a section title: bold, with a rule across the row.
	Title bool
	// Find is text the Settings search matches besides the label and the hint (a
	// setting's key), never drawn.
	Find string
}

// Frame is one dialog's contents.
type Frame struct {
	Title      string
	Tabs       []string
	Tab        int
	Filter     string
	ShowFilter bool
	// Searching is true while typed text goes into the search field. Idle, letters are
	// keys (j and k move), "/" starts the search, and a filter typed earlier is kept and shown.
	Searching   bool
	Items       []Item
	Cursor      int // index into selectable items, not raw rows
	Help        string
	Input       bool
	Multiline   bool
	Text        string
	Placeholder string
	Preview     []string // dim lines under the list: details of the highlighted row
	Sub         string   // one line under the tabs (for example the scope chips)
	Foot        string   // one warning-coloured line above the help (for example pending changes)
	// Large frames are drawn big (see Size); their Preview lines become a detail pane to
	// the right of the list when the window is wide enough, DetailScroll scrolls it.
	Large        bool
	DetailScroll int
	// Rows asks for a taller list in a small frame (0 = the default 8); it is cut to what the
	// screen can hold.
	Rows   int
	scroll int
	// compact drops the blank spacer lines, for a screen too short for them.
	compact bool
	// where the last render put the list, for the mouse (see Hit): the box line of its first
	// row, how many rows it has, its width, the first item shown, and whether the detail
	// pane sat beside it
	hitTop, hitRows, hitWidth, hitFirst int
	hitSplitDetail                      bool
}

// Selectable indexes of non-header items.
func (f Frame) Selectable() []int {
	var out []int
	for i, it := range f.Items {
		if !it.Header {
			out = append(out, i)
		}
	}
	return out
}

// Selected is the highlighted item, if any.
func (f Frame) Selected() (Item, bool) {
	sel := f.Selectable()
	if f.Cursor < 0 || f.Cursor >= len(sel) {
		return Item{}, false
	}
	return f.Items[sel[f.Cursor]], true
}

// Move moves the highlight by n selectable rows.
func (f *Frame) Move(n int) {
	sel := f.Selectable()
	if len(sel) == 0 {
		f.Cursor = 0
		return
	}
	f.Cursor = min(max(f.Cursor+n, 0), len(sel)-1)
}

// SetTab switches tab and clears the highlight.
func (f *Frame) SetTab(i int) {
	if len(f.Tabs) == 0 {
		return
	}
	f.Tab = min(max(i, 0), len(f.Tabs)-1)
	f.Cursor = 0
	f.scroll = 0
}

// searchLine is the search field: "/ to search" while idle and empty, the kept filter while
// idle, the typed text with a cursor while searching.
func searchLine(f *Frame, st *theme.Styles) string {
	switch {
	case f.Searching:
		return st.Primary.Render("/") + " " + st.Base.Render(f.Filter+"▌")
	case f.Filter != "":
		return st.Faint.Render("/") + " " + st.Base.Render(f.Filter) + st.Faint.Render("   esc clears")
	}
	return st.Faint.Render("/ to search")
}

// StartSearch begins typing into the search field, when the frame has one.
func (f *Frame) StartSearch() {
	if f.ShowFilter && !f.Input {
		f.Searching = true
	}
}

// First and Last move the highlight to the first and the last row.
func (f *Frame) First() { f.Cursor = 0 }
func (f *Frame) Last()  { f.Move(len(f.Selectable())) }

// Half moves the highlight half a page (dir is -1 or 1): half the rows the list showed last.
func (f *Frame) Half(dir int) { f.Move(dir * max(f.hitRows/2, 1)) }

// SearchKey handles a key while the search field has the keyboard. It reports whether the
// key was the search's: typed text, backspace, the moves, and Esc, which leaves the search
// and keeps the filter. Enter, the tab keys and every other key are left to the caller.
func (f *Frame) SearchKey(k string) bool {
	switch k {
	case "esc":
		f.Searching = false
	case "backspace":
		if f.Filter == "" {
			f.Searching = false
			break
		}
		r := []rune(f.Filter)
		f.Filter = string(r[:len(r)-1])
	case "up", "ctrl+p":
		f.Move(-1)
	case "down", "ctrl+n":
		f.Move(1)
	case "space", " ":
		if f.Filter == "" { // a search has several words, but cannot start with a space
			return true
		}
		f.Filter += " "
	default:
		if r := []rune(k); len(r) == 1 {
			f.Filter += k
			return true
		}
		return false
	}
	return true
}

const listRows = 8

// Render draws a small frame at the given outer width, with the default list height.
func Render(f Frame, width int, st *theme.Styles) string {
	return render(&f, width, listRows, 0, st)
}

// Large frame limits.
const (
	largeMaxW, largeMaxH = 120, 40
	largeMinW, largeMinH = 70, 18
	splitFrom            = 100 // inner width from which the detail pane sits beside the list
)

// Size is the outer width and height a frame gets on a screen of sw×sh. Small
// frames keep the picker size; large ones take about 85% of the screen.
func Size(f Frame, sw, sh int) (w, h int) {
	if !f.Large {
		return min(max(sw-8, 36), 64), 0
	}
	w = min(max(sw*85/100, largeMinW), largeMaxW)
	h = min(max(sh*85/100, largeMinH), largeMaxH)
	return min(w, max(sw-2, 24)), min(h, max(sh-2, 8))
}

// RenderBox draws a frame for a screen of sw×sh and keeps its scroll position, so
// the list moves only when the highlight reaches an edge.
func RenderBox(f *Frame, sw, sh int, st *theme.Styles) string {
	w, h := Size(*f, sw, sh)
	if !f.Large {
		rows := listRows
		if f.Rows > rows { // the box needs about 12 more rows: title, tabs, filter, preview and help
			rows = min(f.Rows, max(sh-12, listRows))
		}
		return fitHeight(f, w, rows, sh, st)
	}
	if h < 14 {
		tmp := *f
		tmp.compact = true
		tmp.Preview = nil // no room for the details under the list
		box := render(&tmp, w, 0, h, st)
		f.adopt(&tmp)
		return box
	}
	return render(f, w, 0, h, st)
}

// FitHelp shortens a help line to width columns by dropping parts from the middle, so the first
// key and the last (the way out, "esc close") stay. Parts are separated by " · " or by two spaces.
func FitHelp(help string, width int) string {
	if ansi.StringWidth(help) <= width {
		return help
	}
	sep := "  "
	if strings.Contains(help, " · ") {
		sep = " · "
	}
	parts := strings.Split(help, sep)
	if len(parts) < 3 {
		return ansi.Truncate(help, width, "…")
	}
	last := parts[len(parts)-1]
	out := last
	// add parts from the front while the line, with a "…" for what was left out, still fits
	for i := 0; i < len(parts)-1; i++ {
		cand := strings.Join(parts[:i+1], sep) + sep + "…" + sep + last
		if ansi.StringWidth(cand) > width {
			break
		}
		out = cand
	}
	if out == last && ansi.StringWidth(last) > width {
		return ansi.Truncate(last, width, "…")
	}
	return out
}

// fitHeight draws a small frame so that it is at most sh-1 rows tall, which leaves the mode line
// visible. It shortens the list first and then the preview under it; a window as short as
// creampi's minimum still gets a few rows of list.
func fitHeight(f *Frame, w, rows, sh int, st *theme.Styles) string {
	room := max(sh-1, 4)
	tmp := *f
	box := render(&tmp, w, rows, 0, st)
	if excess := strings.Count(box, "\n") + 1 - room; excess > 0 {
		tmp = *f
		tmp.compact = true // the spacer lines go before the list does
		box = render(&tmp, w, rows, 0, st)
		for excess = strings.Count(box, "\n") + 1 - room; excess > 0 && rows > 2; excess = strings.Count(box, "\n") + 1 - room {
			rows = max(rows-excess, 2) // the list may be shorter than rows: go on until the box fits or two rows are left
			if rows == 2 || excess == 1 {
				rows = max(rows, 2)
			}
			box = render(&tmp, w, rows, 0, st)
			if strings.Count(box, "\n")+1-room == excess { // no change: the list is shorter than rows
				rows--
				box = render(&tmp, w, rows, 0, st)
			}
		}
	}
	for excess := strings.Count(box, "\n") + 1 - room; excess > 0 && len(tmp.Preview) > 0; excess = strings.Count(box, "\n") + 1 - room {
		keep := max(len(tmp.Preview)-excess, 0)
		saved := tmp.scroll
		tmp.Preview = tmp.Preview[:keep]
		tmp.scroll = saved
		box = render(&tmp, w, rows, 0, st)
	}
	f.adopt(&tmp)
	return box
}

// adopt takes what a draw of a copy learned about the list (where it sat, how many rows it showed,
// how far it scrolled), which the keys and the mouse need.
func (f *Frame) adopt(from *Frame) {
	f.scroll, f.DetailScroll = from.scroll, from.DetailScroll
	f.hitTop, f.hitRows, f.hitWidth, f.hitFirst, f.hitSplitDetail = from.hitTop, from.hitRows, from.hitWidth, from.hitFirst, from.hitSplitDetail
}

// render draws f. rows is the list height; when it is 0 the height is worked out
// from the outer height wanted (outerH).
func render(f *Frame, width, rows, outerH int, st *theme.Styles) string {
	if width < 24 {
		width = 24
	}
	inner := width - 4 // border + padding
	split := f.Large && len(f.Preview) > 0 && inner >= splitFrom
	var lines []string
	title := st.Primary.Bold(true).Render(f.Title)
	// the stripes run from the title to the right edge
	titleLine := title
	if n := inner - ansi.StringWidth(f.Title) - 1; n > 0 {
		titleLine += " " + gradientFill(st, n)
	}
	lines = append(lines, ansi.Truncate(titleLine, inner, ""))
	if len(f.Tabs) > 0 {
		var tabs []string
		for i, name := range f.Tabs {
			if i == f.Tab {
				tabs = append(tabs, st.Primary.Bold(true).Underline(true).Render(name))
			} else {
				tabs = append(tabs, st.Muted.Render(name))
			}
		}
		lines = append(lines, ansi.Truncate(strings.Join(tabs, "  "), inner, "…"))
	}
	if f.Sub != "" {
		lines = append(lines, ansi.Truncate(f.Sub, inner, "…"))
	}
	if f.ShowFilter {
		lines = append(lines, searchLine(f, st))
	}
	if !f.compact {
		lines = append(lines, "")
	}
	// lines around the list: those already drawn, plus a blank, the foot and the help, plus the border
	if rows == 0 {
		below := 3
		if f.Foot != "" {
			below++
		}
		if len(f.Preview) > 0 && !split {
			below += 2 + min(len(f.Preview), 6)
		}
		floor := 5
		if outerH < 14 { // a short screen: two list rows, and no spacers (see compact)
			floor = 2
		}
		rows = max(outerH-len(lines)-below-2, floor)
	}
	if f.Input {
		lines = append(lines, inputLines(*f, inner, st)...)
		if len(f.Preview) > 0 { // for example the models a pattern matches, live
			lines = append(lines, "", st.Faint.Render(strings.Repeat("─", min(inner, 40))))
			for _, ln := range f.Preview {
				lines = append(lines, ansi.Truncate(st.Subtle.Render(ln), inner, "…"))
			}
		}
	} else {
		listW := inner
		if split {
			listW = inner*55/100 - 1
		}
		listTop := len(lines) // the box line (inside the border) where the list begins
		body := list(f, listW, rows, st)
		f.hitTop, f.hitRows, f.hitWidth, f.hitFirst, f.hitSplitDetail = listTop+1, len(body), listW, f.scroll, split
		for f.Large && len(body) < rows { // a large window keeps its height as the list gets shorter
			body = append(body, "")
		}
		switch {
		case split:
			lines = append(lines, joinPanes(body, detailLines(f, inner-listW-3, len(body), st), listW, st)...)
		default:
			lines = append(lines, body...)
			if len(f.Preview) > 0 {
				lines = append(lines, "", st.Faint.Render(strings.Repeat("─", min(inner, 40))))
				for _, ln := range f.Preview {
					lines = append(lines, ansi.Truncate(st.Subtle.Render(ln), inner, "…"))
				}
			}
		}
	}
	if !f.compact {
		lines = append(lines, "")
	}
	if f.Foot != "" {
		lines = append(lines, ansi.Truncate(st.Warn.Render(f.Foot), inner, "…"))
	}
	help := f.Help
	if help == "" {
		help = "↑↓ choose  enter select  esc close"
	}
	lines = append(lines, st.Faint.Render(FitHelp(help, inner)))
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).BorderForeground(st.T.BorderFocus).
		Padding(0, 1).Width(width)
	return box.Render(strings.Join(lines, "\n"))
}

// detailLines is the right pane: the preview text wrapped to the pane width and
// cut to the list's height, from the pane's scroll position.
func detailLines(f *Frame, w, h int, st *theme.Styles) []string {
	var all []string
	for _, ln := range f.Preview {
		wrapped := strings.Split(ansi.Wrap(ln, max(w, 8), ""), "\n")
		all = append(all, wrapped...)
	}
	maxScroll := max(len(all)-h, 0)
	f.DetailScroll = min(max(f.DetailScroll, 0), maxScroll)
	end := min(f.DetailScroll+h, len(all))
	out := make([]string, 0, h)
	for _, ln := range all[f.DetailScroll:end] {
		out = append(out, st.Subtle.Render(ansi.Truncate(ln, w, "…")))
	}
	if maxScroll > 0 && len(out) > 0 {
		out[len(out)-1] = ansi.Truncate(out[len(out)-1], max(w-12, 4), "") + st.Faint.Render(" ↓ more")
		if f.DetailScroll > 0 {
			out[0] = ansi.Truncate(out[0], max(w-10, 4), "") + st.Faint.Render(" ↑ more")
		}
	}
	return out
}

// joinPanes puts the detail pane beside the list, separated by a rule.
func joinPanes(left, right []string, leftW int, st *theme.Styles) []string {
	n := max(len(left), len(right))
	out := make([]string, n)
	sep := st.Faint.Render(" │ ")
	for i := 0; i < n; i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		pad := leftW - ansi.StringWidth(l)
		if pad < 0 {
			pad = 0
		}
		out[i] = l + strings.Repeat(" ", pad) + sep + r
	}
	return out
}

func gradientFill(st *theme.Styles, n int) string {
	return theme.Gradient(strings.Repeat("╱", n), st.T.Primary, st.T.FgFaint, false)
}

func list(f *Frame, width, listRows int, st *theme.Styles) []string {
	sel := f.Selectable()
	if f.Cursor >= len(sel) {
		f.Cursor = max(len(sel)-1, 0)
	}
	highlight := -1
	if f.Cursor >= 0 && f.Cursor < len(sel) {
		highlight = sel[f.Cursor]
	}
	// Keep the highlight inside the window, and the section header above it in view.
	if highlight >= 0 {
		if highlight < f.scroll {
			f.scroll = highlight
			if f.scroll > 0 && f.Items[f.scroll-1].Header {
				f.scroll--
			}
		}
		if highlight >= f.scroll+listRows {
			f.scroll = highlight - listRows + 1
		}
	}
	f.scroll = min(max(f.scroll, 0), max(len(f.Items)-listRows, 0))
	end := min(f.scroll+listRows, len(f.Items))
	window := f.Items[f.scroll:end]
	barAt := -1
	if len(f.Items) > listRows && len(window) > 0 {
		barAt = len(window) * f.scroll / max(len(f.Items)-listRows, 1)
		if barAt >= len(window) {
			barAt = len(window) - 1
		}
	}
	var out []string
	for i, it := range window {
		abs := f.scroll + i
		line := row(it, abs == highlight, width-1, st)
		if barAt >= 0 {
			glyph := " "
			if i == barAt {
				glyph = "┃"
			}
			line += st.Faint.Render(glyph)
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		out = append(out, st.Faint.Render("nothing matches"))
	}
	return out
}

func row(it Item, on bool, width int, st *theme.Styles) string {
	if it.Header && it.Title {
		fill := max(width-ansi.StringWidth(it.Label)-1, 0)
		return ansi.Truncate(st.Primary.Bold(true).Render(it.Label)+" "+theme.RuleFill(fill, st), width, "")
	}
	if it.Header {
		return ansi.Truncate(st.Faint.Render("─ "+it.Label), width, "")
	}
	hint := ""
	if it.Hint != "" {
		hint = " " + it.Hint
	}
	room := width - ansi.StringWidth(hint)
	label := ansi.Truncate(it.Label, max(room, 1), "…")
	gap := width - ansi.StringWidth(label) - ansi.StringWidth(hint)
	if gap < 1 {
		gap = 1
	}
	line := label + strings.Repeat(" ", gap) + strings.TrimPrefix(hint, " ")
	// hint was included with a leading space in width math; rebuild simply
	if it.Hint != "" {
		line = ansi.Truncate(label, max(width-ansi.StringWidth(it.Hint)-1, 1), "…")
		gap = width - ansi.StringWidth(line) - ansi.StringWidth(it.Hint)
		if gap < 1 {
			gap = 1
		}
		line += strings.Repeat(" ", gap) + it.Hint
	}
	if on {
		return st.Primary.Render(line)
	}
	return st.Base.Render(label) + st.Faint.Render(strings.Repeat(" ", gap)+it.Hint)
}

// Stack is the open dialogs, top last. Each layer remembers where focus and
// the draft were, so closing one puts them back.
type Stack struct {
	layers []layer
}

type layer struct {
	Frame  Frame
	Focus  keys.Focus
	Editor string
}

// Open pushes a dialog.
func (s *Stack) Open(f Frame, focus keys.Focus, editor string) {
	s.layers = append(s.layers, layer{Frame: f, Focus: focus, Editor: editor})
}

// Close pops the top dialog and returns what to restore.
func (s *Stack) Close() (focus keys.Focus, editor string, ok bool) {
	if len(s.layers) == 0 {
		return 0, "", false
	}
	top := s.layers[len(s.layers)-1]
	s.layers = s.layers[:len(s.layers)-1]
	return top.Focus, top.Editor, true
}

// Len is how many dialogs are open.
func (s *Stack) Len() int { return len(s.layers) }

// At is the dialog at depth i (0 is the lowest). Use it instead of keeping a
// pointer from Top across a call that may open another dialog: pushing can move
// the stack in memory.
func (s *Stack) At(i int) *Frame {
	if i < 0 || i >= len(s.layers) {
		return nil
	}
	return &s.layers[i].Frame
}

// Top is the dialog that owns the keyboard.
func (s *Stack) Top() *Frame {
	if len(s.layers) == 0 {
		return nil
	}
	return &s.layers[len(s.layers)-1].Frame
}

func inputLines(f Frame, width int, st *theme.Styles) []string {
	if f.Text == "" && f.Placeholder != "" {
		return []string{st.Faint.Render(ansi.Truncate(f.Placeholder, width, "…"))}
	}
	text := f.Text
	if !f.Multiline {
		return []string{st.Base.Render(ansi.Truncate(text+"▌", width, "…"))}
	}
	parts := strings.Split(text, "\n")
	var out []string
	for _, ln := range parts {
		out = append(out, st.Base.Render(ansi.Truncate(ln, width, "…")))
	}
	if len(out) == 0 {
		out = []string{st.Base.Render("▌")}
	}
	return out
}

// NoteDraft updates the draft the top dialog will restore. Used when keys
// in the grace window land in the editor after the dialog has opened.
func (s *Stack) NoteDraft(text string) {
	if len(s.layers) > 0 {
		s.layers[len(s.layers)-1].Editor = text
	}
}

// Hit says which row of the list a point in the frame's box refers to. x and y are relative
// to the box's top-left corner. row is the index into Items (a header row is a valid hit: the
// caller decides it is not selectable); list is false for a point outside the list rows, and
// pane is true for a point in the detail pane beside the list.
func (f *Frame) Hit(x, y int) (row int, list, pane bool) {
	if f.hitRows == 0 {
		return 0, false, false
	}
	if y >= f.hitTop && y < f.hitTop+f.hitRows {
		if x >= 2 && x < 2+f.hitWidth {
			i := f.hitFirst + y - f.hitTop
			if i >= 0 && i < len(f.Items) {
				return i, true, false
			}
			return 0, false, false
		}
		if f.hitSplitDetail && x >= 2+f.hitWidth {
			return 0, false, true
		}
	}
	return 0, false, false
}

// SelectItem moves the highlight to the item at index i of Items. It reports false for a
// header, which cannot be highlighted.
func (f *Frame) SelectItem(i int) bool {
	for n, idx := range f.Selectable() {
		if idx == i {
			f.Cursor = n
			return true
		}
	}
	return false
}
