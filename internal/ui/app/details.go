package app

import (
	"fmt"
	"image"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/logo"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

// The details panel is the header layout's version of the sidebar. It takes the header's place while it is
// open, edged with a band of slashes above and below, and says only what the mode line does not: the
// session's name, creampi's version and the profile with the status entries, and the totals of what has
// changed, what is wrong and which skills are on. It shows no entries, so it is as tall with one changed
// file as with a hundred; each totals block opens its full view.

// panelBlock is one totals block of the panel: Changes, Diagnostics or Skills.
type panelBlock struct {
	title string
	cmd   string // the command that opens its full view
	parts []sidebar.Badge
	ref   string // "view:diff", "view:problems" or "view:skills"
}

// panelBlocks are the blocks the panel has, in the order Changes, Diagnostics, Skills: a section that has
// nothing to say is left out.
func (m *Model) panelBlocks() []panelBlock {
	d := m.sideData()
	var out []panelBlock
	for _, title := range []string{"Changes", "Diagnostics", "Skills"} {
		for _, s := range d.Sections {
			if s.Title == title && len(s.Entries) > 0 && len(s.Entries[0].Totals) > 0 {
				out = append(out, panelBlock{title: s.Title, cmd: s.Cmd, parts: s.Entries[0].Totals, ref: s.Entries[0].Ref})
			}
		}
	}
	return out
}

// statusTexts are the extensions' status entries, one text each.
func (m *Model) statusTexts() []sidebar.Line {
	var out []sidebar.Line
	for _, e := range m.statusEntries() {
		out = append(out, sidebar.Line{Text: e.text, Warn: e.warn})
	}
	return out
}

// shellCount is the number of open shell sessions.
func (m *Model) shellCount() int {
	if m.sh.mgr == nil {
		return 0
	}
	return len(m.sh.mgr.List())
}

// headerNotes are what the header and the panel's upper band say before the details hint, only when there is
// something to say: the open shell sessions, and the badges other capabilities add.
func (m *Model) headerNotes() []string {
	var out []string
	if n := m.shellCount(); n > 0 {
		out = append(out, fmt.Sprintf("%d %s", n, shellNoun(n)))
	}
	return out
}

func shellNoun(n int) string {
	if n == 1 {
		return "shell"
	}
	return "shells"
}

// inPanel is true while the details panel is the side: the header layout, with the panel open.
func (m *Model) inPanel() bool { return m.detailsOpen && m.Layout().Sidebar.Empty() }

// headerRight is what ends the header's row and the details panel's upper band: the open shell sessions, the profile's
// health badge when there is something to look at, and the hint, in that order.
func (m *Model) headerRight(hint string) string {
	st := &m.styles
	var parts []string
	for _, n := range m.headerNotes() {
		parts = append(parts, st.Faint.Render(n))
	}
	if b := m.notificationsBadge(); b != "" {
		parts = append(parts, b)
	}
	if b := m.healthBadge(); b != "" {
		parts = append(parts, b)
	}
	parts = append(parts, st.Faint.Render(hint))
	return strings.Join(parts, "  ")
}

// panelFocused is true while the panel has the keyboard.
func (m *Model) panelFocused() bool { return m.focus == keys.Sidebar && m.inPanel() }

// bandTo is a band of slashes across w columns that ends with text, if there is room.
func (m *Model) bandTo(w int, text string) string {
	st := &m.styles
	if text == "" || ansi.StringWidth(text)+4 > w {
		return st.Faint.Render(strings.Repeat("╱", max(w, 0)))
	}
	return st.Faint.Render(strings.Repeat("╱", w-ansi.StringWidth(text)-2)) + "  " + text
}

// detailsRegion draws the panel into r. r.Dy() is what the layout could give it: ten rows when there is
// room, and on a short screen it gives up its blank rows, then the logo, then the second line of totals,
// until at five rows it is the name, the version, and the totals on one line.
func (m *Model) detailsRegion(r image.Rectangle) string {
	if m.Details != nil {
		return m.Details(r)
	}
	w, rows := max(r.Dx(), 1), max(r.Dy(), 1)
	blocks := m.panelBlocks()
	sel := -1
	if m.panelFocused() && len(blocks) > 0 {
		sel = min(max(m.sideSel, 0), len(blocks)-1)
	}

	hint := "ctrl+d close"
	if m.panelFocused() {
		hint = "esc back · enter open"
	}
	upper := m.bandTo(w, m.headerRight(hint))
	lower := m.bandTo(w, "")
	if rows <= 2 {
		return strings.Join([]string{upper, lower}[:rows], "\n")
	}
	body := m.panelBody(w, rows-2, blocks, sel)
	for len(body) < rows-2 {
		body = append(body, "")
	}
	return strings.Join(append(append([]string{upper}, body[:rows-2]...), lower), "\n")
}

// panelBody is the rows between the two bands, inner of them.
func (m *Model) panelBody(w, inner int, blocks []panelBlock, sel int) []string {
	st := &m.styles
	title := strings.TrimSpace(m.sessionTitle())
	if title == "" {
		title = "New session"
	}
	nameLine := func(room int) string {
		name := st.Base.Bold(true).Render(ansi.Truncate(title, max(room, 4), "…"))
		if wt := m.worktreeLine(); wt != "" {
			if left := room - ansi.StringWidth(title) - 4; left > 6 {
				name += st.Muted.Render("  ⌥ " + ansi.Truncate(wt, left, "…"))
			}
		}
		return name
	}
	version := "creampi v" + strings.TrimPrefix(Version, "v")
	profile := m.profile
	if profile == "" {
		profile = "default"
	}
	verLine := func(room int) string {
		left := st.Subtle.Render(version) + st.Faint.Render(" · ") + st.Primary.Render(profile)
		leftW := ansi.StringWidth(version) + 3 + ansi.StringWidth(profile)
		if leftW > room {
			return ansi.Truncate(left, max(room, 1), "…")
		}
		var texts []string
		for _, l := range m.statusTexts() {
			s := st.Subtle
			if l.Warn {
				s = st.Warn
			}
			texts = append(texts, s.Render(l.Text))
		}
		right := strings.Join(texts, st.Faint.Render("  ·  "))
		rightW := ansi.StringWidth(ansi.Strip(right))
		if rightW == 0 || leftW+3+rightW > room {
			if rightW > 0 && room-leftW-3 >= 12 { // part of the entries, cut at the end
				right = ansi.Truncate(right, room-leftW-3, "…")
				rightW = ansi.StringWidth(ansi.Strip(right))
			} else {
				return left
			}
		}
		return left + strings.Repeat(" ", room-leftW-rightW) + right
	}

	// what the panel keeps as it gets shorter: first its blank rows, then the logo, then the second line of
	// totals, until it is the name, the version and the totals on one line
	withLogo := inner >= 6 && w >= 56
	if withLogo {
		textW := w - logo.Width - 4
		cw := blockWidth(textW, len(blocks))
		grid := m.joinColumns(m.blockColumns(blocks, cw, sel, 3), cw, 3, sel) // the rules and the totals' two lines
		lg := logo.Rows(m.logoLook())
		text := [5]string{nameLine(textW), verLine(textW), "", "", ""}
		for i := 0; i < 2 && i < len(grid); i++ { // the rule and the first line of totals beside the logo's last two rows
			text[3+i] = grid[i]
		}
		var rows []string
		if inner >= 8 {
			rows = append(rows, "")
		}
		for i := range lg {
			gap := "   "
			if i >= 3 && i-3 < len(grid) {
				gap = " " // the grid's own marker columns make up the rest of the gap
			}
			rows = append(rows, " "+lg[i]+gap+text[i])
		}
		if len(grid) > 2 { // the second line of totals is under the logo
			rows = append(rows, " "+strings.Repeat(" ", logo.Width)+" "+grid[2])
		}
		if inner >= 7 {
			rows = append(rows, "")
		}
		return rows
	}
	room := w - 1 - markWidth
	lead := " " + strings.Repeat(" ", markWidth)
	rows := []string{lead + nameLine(room)}
	cw := blockWidth(room, len(blocks))
	grid := func(lines int) []string {
		return m.joinColumns(m.blockColumns(blocks, cw, sel, lines), cw, lines, sel)
	}
	switch {
	case inner >= 5: // name, version, rules, totals on two lines
		rows = append(rows, lead+verLine(room))
		for _, ln := range grid(3) {
			rows = append(rows, " "+ln)
		}
	case inner == 4: // the rule and one line of totals
		rows = append(rows, lead+verLine(room))
		for _, ln := range grid(2) {
			rows = append(rows, " "+ln)
		}
	case inner == 3:
		rows = append(rows, lead+verLine(room), lead+m.totalsOneLine(blocks, sel, room))
	case inner == 2:
		rows = append(rows, lead+m.totalsOneLine(blocks, sel, room))
	}
	return rows
}

// blockColumns are the blocks' rows, each a rule and at most lines-1 lines of totals.
func (m *Model) blockColumns(blocks []panelBlock, w int, sel, lines int) [][]string {
	var cols [][]string
	for i := range blocks {
		cols = append(cols, m.blockRows(blocks[i], w, i == sel, lines))
	}
	return cols
}

// blockWidth is the width of each of n blocks side by side in room columns: each also has the marker's
// columns before it, which are the gap between two blocks.
func blockWidth(room, n int) int {
	if n <= 0 {
		return room
	}
	return max((room-markWidth*n)/n, 8)
}

// blockRows is one block: its rule, then its totals packed into at most lines lines of width w. The
// highlighted block's totals are drawn in the primary colour; its marker is added by joinColumns.
func (m *Model) blockRows(b panelBlock, w int, selected bool, lines int) []string {
	st := &m.styles
	rows := []string{sidebar.Rule(b.title, b.cmd, w, st)}
	if lines <= 1 {
		return rows[:1]
	}
	for _, ln := range packBadges(b.parts, w, lines-1) {
		var parts []string
		for _, p := range ln {
			style := p.Kind.Style(st)
			if selected {
				style = st.Primary
			}
			parts = append(parts, style.Render(p.Text))
		}
		sep := st.Faint.Render(" · ")
		if selected {
			sep = st.Primary.Render(" · ")
		}
		rows = append(rows, strings.Join(parts, sep))
	}
	return rows
}

// packBadges fills up to maxLines lines of width w with the parts, in order, " · " between them. A part
// that does not fit on the last line is dropped.
func packBadges(parts []sidebar.Badge, w, maxLines int) [][]sidebar.Badge {
	var out [][]sidebar.Badge
	var cur []sidebar.Badge
	curW := 0
	for _, p := range parts {
		pw := ansi.StringWidth(p.Text)
		need := pw
		if len(cur) > 0 {
			need += 3
		}
		if len(cur) > 0 && curW+need > w {
			out = append(out, cur)
			cur, curW, need = nil, 0, pw
		}
		if len(out) == maxLines {
			break
		}
		cur = append(cur, p)
		curW += need
	}
	if len(cur) > 0 && len(out) < maxLines {
		out = append(out, cur)
	}
	return out
}

// markWidth is the columns before each block that hold the marker of the highlighted one.
const markWidth = 2

// joinColumns puts blocks side by side: each is markWidth columns of marker (the ▸ before the highlighted
// block's rule, spaces otherwise) and w columns of block, so a block's text lines up with the text above it
// when the first marker sits in the gap before the grid. lines is how many rows each block has.
func (m *Model) joinColumns(cols [][]string, w, lines, sel int) []string {
	if len(cols) == 0 {
		return nil
	}
	out := make([]string, lines)
	for i := range cols {
		for r := 0; r < lines; r++ {
			mark := strings.Repeat(" ", markWidth)
			if i == sel && r == 0 {
				mark = m.styles.Primary.Render("▸ ")
			}
			cell := ""
			if r < len(cols[i]) {
				cell = ansi.Truncate(cols[i][r], w, "…")
			}
			pad := max(w-ansi.StringWidth(cell), 0)
			if i == len(cols)-1 {
				pad = 0
			}
			out[r] += mark + cell + strings.Repeat(" ", pad)
		}
	}
	return out
}

// totalsOneLine is the first part of each block on one line, for a panel too short for the blocks: the
// highlighted one is marked.
func (m *Model) totalsOneLine(blocks []panelBlock, sel, room int) string {
	st := &m.styles
	var parts []string
	for i, b := range blocks {
		p := b.parts[0]
		style := p.Kind.Style(st)
		text := p.Text
		if i == sel {
			style, text = st.Primary, "▸ "+text
		}
		parts = append(parts, style.Render(text))
	}
	return ansi.Truncate(strings.Join(parts, st.Faint.Render(" · ")), max(room, 1), "…")
}

// motionPhase is the frame of the travelling fill while a turn runs, or -1 when nothing travels: idle, or
// reduced motion. The clock a running turn already keeps going is the only one there is.
func (m *Model) motionPhase() int {
	if m.reduced || !m.busy() {
		return -1
	}
	return m.frames
}
