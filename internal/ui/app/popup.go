package app

import (
	"regexp"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// The pop-up (Enter or p in the chat): the entry under the cursor in a window of its own, after
// Grok Build's. It is the full output of one message or tool call at the width the screen allows,
// scrolled on its own, with
//
//	/ search (n, N next and previous)   f filter the lines   v select lines, y copy them
//	w wrap or cut long lines            r raw text (messages)   Y copy the file path (tool calls)
//	Enter quote it, or the selection, into the prompt          y copy it all    esc close
//
// It reads the item every frame, so a reply still being written keeps growing in it.

type popup struct {
	id     string    // the item shown
	doc    *popupDoc // or a document: a memory file, the memory sent with the last request
	scroll int
	bodyH  int
	follow bool // pinned to the end, while the item is still being written

	nowrap bool // w: long lines are cut instead of wrapped
	raw    bool // r: a message as the text the model wrote, not as rendered

	input  string // text being typed after / or f
	typing byte   // '/', 'f' or 0
	search string // the confirmed search
	filter string // the confirmed filter
	hit    int    // which match n/N is on

	visual   bool // v: lines are being selected
	anchor   int  // the line the selection started on (an index into the shown lines)
	cur      int  // the line the selection reaches
	lastRows int  // how many lines were shown last frame, to keep cur in range
}

// popupDoc is a text the window shows instead of a chat item: a memory file, the injected memory block, a
// search hit. It is drawn as Markdown, wrapped to the window, with the same keys as a message.
type popupDoc struct {
	title  string
	path   string // the file it came from, for Y
	anchor string // text of the line to open at, for a search hit
	item   *chat.AssistantText
}

// openDocument opens text in the window at its full size. anchor, when it is not empty, is the text of the
// line the window opens at.
func (m *Model) openDocument(title, text, path, anchor string) {
	at := chat.NewAssistantText("doc", m.md)
	at.Finish(text)
	m.pp = &popup{doc: &popupDoc{title: title, path: path, anchor: anchor, item: at}}
}

// openPopup opens the item under the chat cursor.
func (m *Model) openPopup() tea.Cmd {
	it, ok := m.list.CursorItem()
	if !ok {
		return m.showToast("put the cursor on a message or a tool row, then press enter")
	}
	if _, isRule := it.(*chat.ReplyRule); isRule {
		return m.showToast("that line only names the model: put the cursor on a message or a tool row")
	}
	m.pp = &popup{id: it.ID()}
	return nil
}

func (m *Model) closePopup() { m.pp = nil }

// popupItems are the items the window shows: the item itself, or for a folded turn the tool rows
// the fold hides.
func (m *Model) popupItems() []chat.Item {
	if d := m.pp.doc; d != nil {
		return []chat.Item{d.item}
	}
	it, ok := m.list.Get(m.pp.id)
	if !ok {
		return nil
	}
	if s, ok := it.(*chat.TurnSummary); ok {
		var out []chat.Item
		for _, id := range s.Members() {
			if mem, ok := m.list.Get(id); ok {
				out = append(out, mem)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return []chat.Item{it}
}

func (m *Model) popupTitle() string {
	if d := m.pp.doc; d != nil {
		return d.title
	}
	items := m.popupItems()
	switch len(items) {
	case 0:
		return "Message"
	case 1:
		return chat.Title(items[0])
	}
	return chat.Title(items[0]) + " and " + strconv.Itoa(len(items)-1) + " more"
}

// popupRaw says whether r means anything here: the item is a message with source text.
func (m *Model) popupRaw() bool {
	items := m.popupItems()
	if len(items) != 1 {
		return false
	}
	_, ok := items[0].(chat.Copier)
	_, isTool := items[0].(*chat.ToolRow)
	return ok && !isTool
}

// popupPath is the file a tool call works on, for Y.
func (m *Model) popupPath() string {
	if d := m.pp.doc; d != nil {
		return d.path
	}
	items := m.popupItems()
	if len(items) != 1 {
		return ""
	}
	if t, ok := items[0].(*chat.ToolRow); ok {
		return t.Path()
	}
	return ""
}

// popupLines renders the items at width cw, fully expanded. Filtering keeps the lines that hold the
// filter; the lines come out coloured, and plain gives the same lines without colour.
func (m *Model) popupLines(cw int) (lines, plain []string) {
	width := cw
	if m.pp.nowrap {
		width = 400
	}
	var all []string
	for i, it := range m.popupItems() {
		if i > 0 {
			all = append(all, "")
		}
		if m.pp.raw && m.popupRaw() {
			for _, ln := range strings.Split(ansi.Wrap(chat.PlainText(it, width, &m.styles), width, ""), "\n") {
				all = append(all, ln)
			}
			continue
		}
		all = append(all, it.Render(width, &m.styles, true)...)
	}
	for _, ln := range all {
		p := strings.TrimRight(ansi.Strip(ln), " ")
		if f := strings.ToLower(m.pp.filter); f != "" && !strings.Contains(strings.ToLower(p), f) {
			continue
		}
		if m.pp.nowrap {
			ln = ansi.Truncate(ln, cw, "…")
			p = ansi.Truncate(p, cw, "…")
		}
		lines = append(lines, ln)
		plain = append(plain, p)
	}
	return lines, plain
}

var decoration = regexp.MustCompile(`^[│▎┃▏ ]{1,2}`)

// popupCopy is the text of the selected lines (or of all when nothing is selected), without the bars
// and the margin the transcript draws beside a row.
func (m *Model) popupCopy() string {
	p := m.pp
	if p.visual {
		_, plain := m.popupLines(max(m.w-6, 10))
		a, b := min(p.anchor, p.cur), max(p.anchor, p.cur)
		var out []string
		for i := a; i <= b && i < len(plain); i++ {
			out = append(out, decoration.ReplaceAllString(plain[i], ""))
		}
		return strings.Join(out, "\n")
	}
	var parts []string
	for _, it := range m.popupItems() {
		parts = append(parts, chat.PlainText(it, 200, &m.styles))
	}
	return strings.Join(parts, "\n\n")
}

func (m *Model) popupKey(msg tea.KeyPressMsg) tea.Cmd {
	p := m.pp
	k := msg.String()
	if p.typing != 0 { // text goes into the search or filter field
		switch k {
		case "esc":
			p.typing, p.input = 0, ""
		case "enter":
			if p.typing == '/' {
				p.search, p.hit = p.input, 0
				m.popupGoto(0)
			} else {
				p.filter, p.scroll = p.input, 0
			}
			p.typing, p.input = 0, ""
		case "backspace":
			if r := []rune(p.input); len(r) > 0 {
				p.input = string(r[:len(r)-1])
			}
		default:
			if msg.Text != "" && msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
				p.input += msg.Text
			}
		}
		return nil
	}
	page := max(p.bodyH-1, 1)
	p.follow = false
	rows := func() int { // how many lines there are now, not as of the last frame
		l, _ := m.popupLines(max(m.w-6, 10))
		return max(len(l), 1)
	}
	move := func(d int) {
		if p.visual {
			p.cur = min(max(p.cur+d, 0), rows()-1)
			if p.cur < p.scroll {
				p.scroll = p.cur
			}
			if p.cur >= p.scroll+p.bodyH {
				p.scroll = p.cur - p.bodyH + 1
			}
			return
		}
		p.scroll = max(p.scroll+d, 0)
	}
	switch k {
	case "esc":
		switch {
		case p.visual:
			p.visual = false
		case p.search != "" || p.filter != "":
			p.search, p.filter, p.scroll = "", "", 0
		default:
			m.closePopup()
		}
	case "q", "ctrl+c", "p":
		m.closePopup()
	case "y":
		text := m.popupCopy()
		p.visual = false
		return m.copyText(text)
	case "Y":
		if path := m.popupPath(); path != "" {
			return m.copyText(path)
		}
	case "enter":
		return m.popupQuote()
	case "/":
		p.typing, p.input = '/', p.search
	case "f":
		p.typing, p.input = 'f', p.filter
	case "n":
		m.popupGoto(1)
	case "N":
		m.popupGoto(-1)
	case "v":
		p.visual, p.anchor, p.cur = !p.visual, p.scroll, p.scroll
	case "w":
		p.nowrap = !p.nowrap
	case "r":
		if m.popupRaw() {
			p.raw = !p.raw
			p.scroll = 0
		}
	case "j", "down":
		move(1)
	case "k", "up":
		move(-1)
	case "ctrl+d":
		move(max(p.bodyH/2, 1))
	case "ctrl+u":
		move(-max(p.bodyH/2, 1))
	case "pgdown", "space":
		move(page)
	case "pgup":
		move(-page)
	case "g", "home":
		if p.visual {
			p.cur = 0
		}
		p.scroll = 0
	case "G", "end":
		if p.visual {
			p.cur = rows() - 1
		}
		p.scroll, p.follow = 1<<30, true
	}
	return nil
}

// popupQuote puts the selection, or the whole entry, into the prompt as a "> " quote, closes the
// window and gives the keyboard to the prompt: Grok's Enter.
func (m *Model) popupQuote() tea.Cmd {
	text := strings.TrimSpace(m.popupCopy())
	doc := m.pp.doc != nil
	m.closePopup()
	if doc { // the Memory window (or its search hits) sits under the reader: the prompt cannot have the keyboard with it open
		if m.set.open {
			m.closeSettings()
		}
		m.closeDialogsForViewer()
	}
	m.setFocus(keys.Editor)
	if text == "" {
		return nil
	}
	var b strings.Builder
	if cur := m.ed.Value(); cur != "" && !strings.HasSuffix(cur, "\n") {
		b.WriteString("\n")
	}
	for _, ln := range strings.Split(text, "\n") {
		b.WriteString("> " + ln + "\n")
	}
	m.ed.Insert(b.String())
	return nil
}

// popupMatches are the shown lines that hold the search text.
func (m *Model) popupMatches() []int {
	if m.pp.search == "" {
		return nil
	}
	_, plain := m.popupLines(max(m.w-6, 10))
	var out []int
	q := strings.ToLower(m.pp.search)
	for i, ln := range plain {
		if strings.Contains(strings.ToLower(ln), q) {
			out = append(out, i)
		}
	}
	return out
}

// popupGoto moves to the next (d=1), previous (d=-1) or first (d=0) match and scrolls it into view.
func (m *Model) popupGoto(d int) {
	p := m.pp
	ms := m.popupMatches()
	if len(ms) == 0 {
		return
	}
	if d == 0 {
		p.hit = 0
	} else {
		p.hit = (p.hit + d + len(ms)) % len(ms)
	}
	line := ms[p.hit]
	if line < p.scroll || line >= p.scroll+max(p.bodyH, 1) {
		p.scroll = max(line-1, 0)
	}
}

func (m *Model) popupMouse(msg tea.MouseMsg) tea.Cmd {
	if _, ok := msg.(tea.MouseWheelMsg); ok {
		if d := wheelDir(msg.Mouse()) * wheelLines; d != 0 {
			m.pp.scroll = max(m.pp.scroll+d, 0)
			m.pp.follow = false
		}
	}
	return nil
}

// popupHelp is the footer, the keys that work now.
func (m *Model) popupHelp() string {
	p := m.pp
	switch {
	case p.typing == '/':
		return "/" + p.input + "▌  · enter search · esc cancel"
	case p.typing == 'f':
		return "filter: " + p.input + "▌  · enter keep only lines with it · esc cancel"
	case p.visual:
		return "j/k extend · y copy · enter quote · esc cancel"
	}
	parts := []string{"enter quote", "/ search", "f filter", "v select", "w wrap"}
	switch {
	case m.popupRaw():
		parts = append(parts, "r raw")
	case m.popupPath() != "":
		parts = append(parts, "Y copy path")
	}
	if m.h < compactOverlayRows { // no title row on a short screen: the search and filter state goes here
		switch {
		case p.search != "":
			parts = append([]string{"/" + p.search + " (" + strconv.Itoa(len(m.popupMatches())) + ") n next"}, parts...)
		case p.filter != "":
			parts = append([]string{"filter: " + p.filter}, parts...)
		}
	}
	parts = append(parts, "esc close") // last, so a short line keeps it (FitHelp keeps the first and the last)
	return strings.Join(parts, " · ")
}

// popupLayer draws the window over the chat, nearly the whole screen.
func (m *Model) popupLayer() *lipgloss.Layer {
	p := m.pp
	if p == nil {
		return nil
	}
	st := &m.styles
	boxW := max(m.w-2, 20)
	cw := max(boxW-4, 10)
	lines, plain := m.popupLines(cw)
	if len(lines) == 0 {
		msg := "this row is gone"
		if p.filter != "" {
			msg = "no line holds \"" + p.filter + "\": esc clears the filter"
		}
		lines, plain = []string{st.Faint.Render(msg)}, []string{msg}
	}
	p.lastRows = len(lines)
	if d := p.doc; d != nil && d.anchor != "" { // a search hit: open at its line, once
		if at := anchorLine(plain, d.anchor); at >= 0 {
			p.scroll = max(at-1, 0)
		}
		d.anchor = ""
	}
	capH := m.overlayBodyRows(8) // the box adds a title, two rules, the help and a border: the mode line stays visible
	bodyH := max(min(len(lines), capH), 1)
	p.bodyH = capH
	maxScroll := max(len(lines)-p.bodyH, 0)
	if p.follow {
		p.scroll = maxScroll
	}
	p.scroll = min(max(p.scroll, 0), maxScroll)
	p.cur = min(max(p.cur, 0), len(lines)-1)
	p.anchor = min(max(p.anchor, 0), len(lines)-1)
	selA, selB := -1, -2
	if p.visual {
		selA, selB = min(p.anchor, p.cur), max(p.anchor, p.cur)
	}
	hits := map[int]bool{}
	for _, i := range m.popupMatches() {
		hits[i] = true
	}
	view := make([]string, 0, bodyH)
	for i := p.scroll; i < min(p.scroll+bodyH, len(lines)); i++ {
		ln := ansi.Truncate(lines[i], cw, "")
		switch {
		case i >= selA && i <= selB:
			ln = st.Base.Reverse(true).Render(ansi.Truncate(plain[i], cw, ""))
		case hits[i]:
			ln = st.Warn.Render(ansi.Truncate(plain[i], cw, ""))
		}
		view = append(view, ln)
	}
	for len(view) < bodyH {
		view = append(view, "")
	}
	status := ""
	switch {
	case p.search != "":
		status = "  /" + p.search + " (" + strconv.Itoa(len(hits)) + ")"
	case p.filter != "":
		status = "  filter: " + p.filter
	}
	more := ""
	switch {
	case p.scroll > 0 && p.scroll < maxScroll:
		more = "  ↑↓"
	case p.scroll > 0:
		more = "  ↑"
	case maxScroll > 0:
		more = "  ↓"
	}
	title := st.Primary.Bold(true).Render(m.popupTitle()) + st.Faint.Render(status+more)
	box := m.overlayBox(title, view, m.popupHelp(), boxW, cw)
	bw, bh := lipgloss.Size(box)
	return lipgloss.NewLayer(box).X(max((m.w-bw)/2, 0)).Y(max((m.h-1-bh)/2, 0)).Z(25)
}

// anchorLine is the first of the plain lines that holds the start of text, ignoring the Markdown marks the
// rendering takes out of it; -1 when none does.
func anchorLine(plain []string, text string) int {
	clean := strings.NewReplacer("**", "", "__", "", "`", "", "#", "", "> ", "").Replace(text)
	words := strings.Fields(clean)
	if len(words) == 0 {
		return -1
	}
	key := strings.Join(words[:min(len(words), 3)], " ")
	for i, ln := range plain {
		if strings.Contains(strings.Join(strings.Fields(ln), " "), key) {
			return i
		}
	}
	return -1
}
