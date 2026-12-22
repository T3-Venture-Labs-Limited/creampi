package app

import (
	"image"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/layout"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

// mouseMode is what the terminal is asked to report: clicks, the wheel and drags while a
// button is down. It is off when the user switched the mouse off, and while a shell
// session is attached (the program in it owns the terminal, and the terminal's own
// selection must keep working there).
func (m *Model) mouseMode() tea.MouseMode {
	if !m.mouseOn || m.sh.view != nil {
		return tea.MouseModeNone
	}
	return tea.MouseModeCellMotion
}

const (
	wheelLines     = 3                      // lines the chat or sidebar moves per wheel notch
	doubleClickGap = 400 * time.Millisecond // a second click this soon on the same row acts as Enter
)

// lastClick remembers the previous click so a second one on the same row can act as Enter.
type lastClick struct {
	at     time.Time
	x, y   int
	picker string
}

// boxOrigin is where the top dialog's box sits on the screen, and the box itself.
func (m *Model) boxOrigin() (x, y int, ok bool) {
	top := m.dialogs.Top()
	if top == nil {
		return 0, 0, false
	}
	bw, _ := dialog.Size(*top, m.w, m.h)
	if bw == 0 { // a small frame is sized by its content: measure what was drawn
		box := dialog.RenderBox(top, m.w, m.h, &m.styles)
		w, h := lipgloss.Size(box)
		return max((m.w-w)/2, 0), max((m.h-h)/2, 0), true
	}
	box := dialog.RenderBox(top, m.w, m.h, &m.styles)
	_, h := lipgloss.Size(box)
	return max((m.w-bw)/2, 0), max((m.h-h)/2, 0), true
}

// onMouse routes a mouse event by where the pointer is: an open window first, then the
// sidebar, the chat and the prompt. It does nothing while a shell session is attached or
// the mouse is switched off.
func (m *Model) onMouse(msg tea.MouseMsg) tea.Cmd {
	if !m.mouseOn || m.sh.view != nil || m.btw != nil || m.helpFull {
		m.endPress()
		return nil
	}
	if m.dv != nil { // the diff viewer takes the mouse whole: nothing behind it can be clicked
		return m.dvMouse(msg)
	}
	if m.pp != nil {
		return m.popupMouse(msg)
	}
	if m.us != nil {
		return m.usageMouse(msg)
	}
	if m.lg != nil {
		return m.loginMouse(msg)
	}
	mo := msg.Mouse()
	switch ev := msg.(type) {
	case tea.MouseWheelMsg:
		return m.onWheel(mo, ev)
	case tea.MouseClickMsg:
		if mo.Button != tea.MouseLeft {
			return nil
		}
		m.press = &heldButton{at: mo, when: m.now(), clicks: m.clickCount(mo)}
		if m.dialogs.Top() == nil && m.pressBar(mo) {
			return nil // the scrollbar took it: a click on the track or the start of a thumb drag
		}
		if m.dialogs.Top() == nil && inRect(mo, m.Layout().Chat) {
			m.list.Hold(true) // the view stays still while the button is down, whatever streams in
			return nil        // a press in the chat may start a drag: a click is decided on release
		}
		return m.onClick(mo)
	case tea.MouseMotionMsg:
		if m.press == nil {
			return nil
		}
		return m.onDrag(mo)
	case tea.MouseReleaseMsg:
		return m.onRelease(mo)
	}
	return nil
}

// press tracks a left-button press until it is released.
type heldButton struct {
	at        tea.Mouse
	when      time.Time
	anchor    chat.Cell
	selecting bool
	clicks    int  // 1, 2 or 3: how many presses landed on this cell in a row
	edge      int  // -1 above the chat, 1 below, 0 inside
	ignore    bool // the drag began outside the chat or off any text: it selects nothing
	bar       bool // the press is on the scrollbar: moving drags the thumb, nothing is selected
	grab      int  // which row of the thumb was taken, so the thumb does not jump under the pointer
}

// clickRun counts presses on one cell so a triple click is recognised.
type clickRun struct {
	x, y  int
	at    time.Time
	count int
}

// inRect says whether the pointer is inside r.
func inRect(mo tea.Mouse, r image.Rectangle) bool { return image.Pt(mo.X, mo.Y).In(r) }

func wheelDir(mo tea.Mouse) int {
	switch mo.Button {
	case tea.MouseWheelUp:
		return -1
	case tea.MouseWheelDown:
		return 1
	}
	return 0
}

func (m *Model) onWheel(mo tea.Mouse, _ tea.MouseWheelMsg) tea.Cmd {
	d := wheelDir(mo)
	if d == 0 {
		return nil
	}
	if top := m.dialogs.Top(); top != nil {
		if bx, by, ok := m.boxOrigin(); ok {
			if _, inList, pane := top.Hit(mo.X-bx, mo.Y-by); pane {
				top.DetailScroll = max(top.DetailScroll+d*wheelLines, 0)
				return nil
			} else if inList || true {
				top.Move(d) // one row per notch over the list, or anywhere else in the window
				return m.afterWheelMove()
			}
		}
		return nil
	}
	l := m.Layout()
	switch {
	case inRect(mo, l.Chat):
		m.anchorHeldPress() // the press is on the text it was on before the view moves
		m.list.ScrollBy(d * wheelLines)
		m.extendToPointer(mo)
	case !l.Sidebar.Empty() && inRect(mo, l.Sidebar):
		m.sideScroll = max(m.sideScroll+d*wheelLines, 0)
	}
	return nil
}

// pressBar handles a press on the scrollbar's column. On the thumb it starts a drag of it; on
// the track it scrolls so the thumb is centred on the pointer, and a drag then carries it on.
// It reports whether the press was the bar's. With no thumb (the whole transcript fits) the
// column is only reserved space, and the press is an ordinary one.
func (m *Model) pressBar(mo tea.Mouse) bool {
	l := m.Layout()
	if !inRect(mo, l.Chat) || mo.X != l.Chat.Max.X-1 {
		return false
	}
	top, size, ok := m.list.Thumb()
	if !ok {
		return false
	}
	row := mo.Y - l.Chat.Min.Y
	p := m.press
	p.bar = true
	if row >= top && row < top+size {
		p.grab = row - top
	} else {
		p.grab = size / 2
		m.list.ScrollToThumb(row - p.grab)
	}
	return true
}

// anchorHeldPress makes the held press the start of a selection, on the text under it now. It
// must run before the view moves, or the start would be whatever scrolled under the pointer.
func (m *Model) anchorHeldPress() {
	p := m.press
	if p == nil || p.ignore || p.selecting || !m.mouseOn {
		return
	}
	l := m.Layout()
	if c, ok := m.chatCell(l, p.at); ok && inRect(p.at, l.Chat) {
		p.anchor, p.selecting = c, true
	}
}

// extendToPointer carries a selection along while the wheel scrolls under a held button: the
// text the pointer is on now becomes the end, the start stays where the press was.
func (m *Model) extendToPointer(mo tea.Mouse) {
	p := m.press
	if p == nil || p.ignore || !p.selecting || !m.mouseOn {
		return
	}
	if c, ok := m.chatCell(m.Layout(), mo); ok {
		m.list.SetSelection(&p.anchor, &c)
	}
}

// endPress forgets the held button and lets the view follow output again.
func (m *Model) endPress() {
	m.press = nil
	m.list.Hold(false)
}

// afterWheelMove lets a window that shows details for the highlighted row refresh them.
func (m *Model) afterWheelMove() tea.Cmd {
	switch {
	case m.picker == "sessions":
		return m.refreshSessions()
	case m.picker == "settings":
		m.refreshSettings()
	case m.palette:
		m.refreshPalette()
	case m.picker == "fleet":
		return m.fleetMoved()
	}
	return nil
}

func (m *Model) onClick(mo tea.Mouse) tea.Cmd {
	if top := m.dialogs.Top(); top != nil {
		return m.clickDialog(top, mo)
	}
	l := m.Layout()
	if m.clickedDiffCounts(l, mo) {
		return m.openDiff()
	}
	if m.clickedUpdates(l, mo) {
		return m.openSettings(setPackages)
	}
	if m.clickedPiUpdate(l, mo) { // the notice's action: the same as /update pi, which asks first
		return m.updatePi()
	}
	if !l.Details.Empty() { // the panel takes the header's place, and carries the badge in its upper band
		if mo.Y == l.Details.Min.Y && m.clickedHealthBadge(l.Details, mo.X, mo.Y, m.detailsRegion) {
			return m.openHealth()
		}
	} else if !l.Header.Empty() && m.clickedHealthBadge(l.Header, mo.X, mo.Y, m.headerRegion) { // the header's health badge
		return m.openHealth()
	}
	switch {
	case inRect(mo, l.Chat):
		return m.clickChat(l, mo)
	case !l.Sidebar.Empty() && inRect(mo, l.Sidebar):
		return m.clickSidebar(l, mo)
	case !l.Above.Empty() && inRect(mo, l.Above):
		return m.clickAbove(l, mo)
	case !l.Status.Empty() && inRect(mo, l.Status):
		return m.clickStatus(l, mo)
	case inRect(mo, l.Editor):
		m.setFocus(keys.Editor)
	}
	return nil
}

// clickedDiffCounts says whether the click is on the diff counts ("+120 −8") in the header, the
// sidebar's branch line or the mode line. It reads the row as drawn, so it follows the counts
// wherever they sit and finds nothing when they were dropped for lack of room.
func (m *Model) clickedDiffCounts(l layout.Layout, mo tea.Mouse) bool {
	counts := m.diffText()
	if counts == "" {
		return false
	}
	for _, reg := range []struct {
		r    image.Rectangle
		draw func(image.Rectangle) string
	}{{l.Header, m.headerRegion}, {l.Sidebar, m.sidebarRegion}, {l.ModeLine, m.modeLine}} {
		if reg.r.Empty() || !inRect(mo, reg.r) {
			continue
		}
		rows := strings.Split(ansi.Strip(reg.draw(reg.r)), "\n")
		row := mo.Y - reg.r.Min.Y
		if row < 0 || row >= len(rows) {
			continue
		}
		i := strings.Index(rows[row], counts)
		if i < 0 {
			continue
		}
		x0 := ansi.StringWidth(rows[row][:i])
		if x := mo.X - reg.r.Min.X; x >= x0 && x < x0+ansi.StringWidth(counts) {
			return true
		}
	}
	return false
}

// clickedPiUpdate says whether the click is on the "↑ pi X" segment of the mode line.
func (m *Model) clickedPiUpdate(l layout.Layout, mo tea.Mouse) bool {
	seg := m.piSegmentText()
	if seg == "" || l.ModeLine.Empty() || !inRect(mo, l.ModeLine) {
		return false
	}
	row := ansi.Strip(m.modeLine(l.ModeLine))
	i := strings.Index(row, seg)
	if i < 0 {
		return false
	}
	x0 := ansi.StringWidth(row[:i])
	x := mo.X - l.ModeLine.Min.X
	return x >= x0 && x < x0+ansi.StringWidth(seg)
}

// clickedUpdates says whether the click is on the "↑ N" extension-update segment of the mode line.
func (m *Model) clickedUpdates(l layout.Layout, mo tea.Mouse) bool {
	seg := m.updateSegmentText()
	if seg == "" || l.ModeLine.Empty() || !inRect(mo, l.ModeLine) {
		return false
	}
	row := ansi.Strip(m.modeLine(l.ModeLine))
	i := strings.Index(row, seg)
	if i < 0 {
		return false
	}
	x0 := ansi.StringWidth(row[:i])
	x := mo.X - l.ModeLine.Min.X
	return x >= x0 && x < x0+ansi.StringWidth(seg)
}

// clickAbove opens the OpenSpec dialog when the click lands on a line of the block above the
// prompt: a change's line selects that change, the title line the first one. A click on the
// subagent block opens the fleet window.
func (m *Model) clickAbove(l layout.Layout, mo tea.Mouse) tea.Cmd {
	i := mo.Y - l.Above.Min.Y
	osRows := m.osBlockRows()
	if i < osRows {
		_, refs := m.osBlock(l.Above.Dx())
		if i < 0 || i >= len(refs) {
			return nil
		}
		return m.openOpenSpec(refs[i])
	}
	if rows := m.subBlockRows(); i < osRows+rows {
		// a child's line opens the fleet on that child; the title and "+N more" open it as it is
		if cards, n := m.subRows(), i-osRows-1; n >= 0 && n < len(cards) && (1+len(cards) <= rows || n < rows-2) {
			return m.openFleetAt(cards[n])
		}
		return m.openFleet()
	}
	return nil
}

// clickStatus opens the fleet when the click lands on the subagent counts in the status line
// ("◈ 2 running" or "! 1 need attention").
func (m *Model) clickStatus(l layout.Layout, mo tea.Mouse) tea.Cmd {
	plain := ansi.Strip(m.statusRegion(l.Status))
	x := mo.X - l.Status.Min.X
	for _, mark := range []string{subMark + " ", "! "} {
		i := strings.Index(plain, mark)
		if i < 0 {
			continue
		}
		item := plain[i:]
		if j := strings.Index(item, "  "); j >= 0 { // items are separated by two spaces
			item = item[:j]
		}
		if !strings.Contains(item, "running") && !strings.Contains(item, "need attention") {
			continue
		}
		x0 := ansi.StringWidth(plain[:i])
		if x >= x0 && x < x0+ansi.StringWidth(item) {
			return m.openFleet()
		}
	}
	return nil
}

func (m *Model) clickDialog(top *dialog.Frame, mo tea.Mouse) tea.Cmd {
	bx, by, ok := m.boxOrigin()
	if !ok {
		return nil
	}
	row, inList, _ := top.Hit(mo.X-bx, mo.Y-by)
	if !inList || !top.SelectItem(row) {
		return nil
	}
	again := m.click.picker == m.picker && m.click.x == mo.X && m.click.y == mo.Y && m.now().Sub(m.click.at) <= doubleClickGap
	m.click = lastClick{at: m.now(), x: mo.X, y: mo.Y, picker: m.picker}
	if again {
		m.click = lastClick{}
		_, cmd := m.dialogKey("enter") // a second click is Enter
		return cmd
	}
	return m.afterWheelMove() // the highlight moved: refresh what shows details for it
}

func (m *Model) clickChat(l layout.Layout, mo tea.Mouse) tea.Cmd {
	i, ok := m.list.ItemAt(mo.Y - l.Chat.Min.Y)
	if !ok {
		m.setFocus(keys.Chat)
		return nil
	}
	m.setFocus(keys.Chat)
	if c, ok := m.chatCell(l, mo); ok {
		m.list.SetCursor(c) // a click never scrolls: what was clicked is on the screen already
	}
	if it := m.list.Items()[i]; it.ID() != "" {
		switch it.(type) {
		case *chat.ToolRow, *chat.Bash, *chat.Summary, *chat.Thinking, *chat.TurnSummary, *chat.TurnFiles:
			m.list.SetExpandedKeepView(it.ID(), !m.list.Expanded(it.ID()))
		}
	}
	return nil
}

func (m *Model) clickSidebar(l layout.Layout, mo tea.Mouse) tea.Cmd {
	d := m.sideData()
	line := mo.Y - l.Sidebar.Min.Y + m.sideScroll
	for i := range sidebar.Flat(d) {
		if sidebar.EntryLine(d, l.Sidebar.Dx(), i, &m.styles) == line {
			m.setFocus(keys.Sidebar)
			m.sideSel = i
			_, cmd := m.sidebarKey("enter")
			return cmd
		}
	}
	return nil
}

// onDrag extends the selection once the pointer has moved off the pressed cell.
func (m *Model) onDrag(mo tea.Mouse) tea.Cmd {
	p := m.press
	if p == nil || !m.mouseOn {
		return nil
	}
	if p.bar {
		m.list.ScrollToThumb(mo.Y - m.Layout().Chat.Min.Y - p.grab)
		return nil
	}
	l := m.Layout()
	if p.ignore {
		return nil
	}
	if !p.selecting {
		if mo.X == p.at.X && mo.Y == p.at.Y {
			return nil
		}
		c, ok := m.chatCell(l, p.at)
		if !inRect(p.at, l.Chat) || !ok {
			p.ignore = true // a drag from outside the chat, or from off any text: not a click either
			return nil
		}
		p.anchor, p.selecting = c, true
	}
	if c, ok := m.chatCell(l, mo); ok {
		m.list.SetSelection(&p.anchor, &c)
	}
	switch {
	case mo.Y < l.Chat.Min.Y:
		p.edge = -1
	case mo.Y >= l.Chat.Max.Y:
		p.edge = 1
	default:
		p.edge = 0
	}
	return nil
}

// chatCell converts a screen point to transcript coordinates. The list's content
// starts two columns in, after the gutter.
func (m *Model) chatCell(l layout.Layout, mo tea.Mouse) (chat.Cell, bool) {
	col := mo.X - l.Chat.Min.X - chat.Gutter
	if col < 0 {
		col = 0
	}
	return m.list.CellAt(mo.Y-l.Chat.Min.Y, col)
}

// onRelease copies a selection, or treats a press without movement as a click.
func (m *Model) onRelease(mo tea.Mouse) tea.Cmd {
	p := m.press
	m.endPress()
	if p == nil || p.bar {
		return nil
	}
	if p.ignore {
		return nil
	}
	if p.selecting {
		text := m.list.SelectedText()
		if text == "" {
			return m.showToast("nothing selected")
		}
		return m.copyText(text)
	}
	if abs(mo.X-p.at.X)+abs(mo.Y-p.at.Y) > 0 {
		return nil
	}
	if p.clicks >= 2 && inRect(p.at, m.Layout().Chat) && !m.toggleRowAt(p.at) {
		return m.selectAtClick(p)
	}
	m.click = lastClick{at: p.when, x: p.at.X, y: p.at.Y}
	if m.dialogs.Top() == nil && inRect(p.at, m.Layout().Chat) {
		return m.onClick(p.at) // a press in the chat waited for its release
	}
	return nil // other clicks were handled on press
}

// clickCount is how many presses have landed on this cell in a row.
func (m *Model) clickCount(mo tea.Mouse) int {
	if m.run.x == mo.X && m.run.y == mo.Y && m.now().Sub(m.run.at) < doubleClickGap {
		m.run.count++
	} else {
		m.run = clickRun{x: mo.X, y: mo.Y, count: 1}
	}
	m.run.at = m.now()
	if m.run.count > 3 {
		m.run.count = 1
	}
	return m.run.count
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// copyText puts plain text on the clipboard and confirms it.
func (m *Model) copyText(text string) tea.Cmd {
	if text == "" {
		return nil
	}
	c := m.copier
	return func() tea.Msg { return copiedMsg{how: c.Copy(text), text: text} }
}

// selectAtClick selects the word (double click) or the line (triple click)
// under the pointer and copies it.
func (m *Model) selectAtClick(p *heldButton) tea.Cmd {
	l := m.Layout()
	c, ok := m.chatCell(l, p.at)
	if !ok {
		return nil
	}
	line := m.lineAt(c)
	var a, b chat.Cell
	if p.clicks == 2 {
		start, end := wordAt(line, c.Col)
		a, b = chat.Cell{Idx: c.Idx, Line: c.Line, Col: start}, chat.Cell{Idx: c.Idx, Line: c.Line, Col: end}
	} else { // the whole line as a person reads it: every row a wrap split it into
		first, last := m.list.LogicalLine(c.Idx, c.Line)
		a, b = chat.Cell{Idx: c.Idx, Line: first, Col: 0}, chat.Cell{Idx: c.Idx, Line: last, Col: 1 << 20}
	}
	m.list.SetSelection(&a, &b)
	return m.copyText(m.list.SelectedText())
}

// lineAt is the plain text of one transcript line.
func (m *Model) lineAt(c chat.Cell) string {
	items := m.list.Items()
	if c.Idx < 0 || c.Idx >= len(items) {
		return ""
	}
	ls := items[c.Idx].Render(m.list.Width(), &m.styles, m.list.Expanded(items[c.Idx].ID()))
	if c.Line < 0 || c.Line >= len(ls) {
		return ""
	}
	return ansi.Strip(ls[c.Line])
}

// wordAt returns the column range of the word around col.
func wordAt(line string, col int) (int, int) {
	width := ansi.StringWidth(line)
	if col < 0 {
		col = 0
	}
	if col > width {
		col = width
	}
	start := col
	for start > 0 && !isSpace(ansi.Cut(line, start-1, start)) {
		start--
	}
	end := col
	for end < width && !isSpace(ansi.Cut(line, end, end+1)) {
		end++
	}
	return start, end
}

func isSpace(s string) bool { return strings.TrimSpace(s) == "" }

// edgeScrolling reports whether a drag is being held outside the chat, so the
// clock keeps ticking to scroll it.
func (m *Model) edgeScrolling() bool {
	return m.press != nil && m.press.edge != 0 && m.press.selecting && !m.press.ignore
}

// edgeScroll moves the chat one line per clock tick while the drag is outside
// it, and extends the selection to the new edge.
func (m *Model) edgeScroll() {
	p := m.press
	if p == nil || p.edge == 0 || p.ignore || !p.selecting {
		return
	}
	m.list.ScrollBy(p.edge)
	l := m.Layout()
	row := 0
	if p.edge > 0 {
		row = l.Chat.Dy() - 1
	}
	if c, ok := m.list.CellAt(row, 0); ok {
		c.Col = 1000
		if p.edge < 0 {
			c.Col = 0
		}
		m.list.SetSelection(&p.anchor, &c)
	}
}

// toggleRowAt reports whether the pointer is over a row that a click expands or
// collapses. Those keep toggling on every click; double click selects a word in text.
func (m *Model) toggleRowAt(mo tea.Mouse) bool {
	i, ok := m.list.ItemAt(mo.Y - m.Layout().Chat.Min.Y)
	if !ok {
		return false
	}
	switch m.list.Items()[i].(type) {
	case *chat.ToolRow, *chat.Bash, *chat.Summary, *chat.Thinking, *chat.TurnSummary, *chat.TurnFiles:
		return true
	}
	return false
}
