package app

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

// The mode line is the bottom row, in the manner of nvim's status line: a coloured block that
// names the mode, then the folder and the branch, and at the right the model, the context
// use, the compactions, the token rate and the turn's time. It replaces the row of key hints:
// the keys of the place are one key away (ctrl+/).

// The powerline separators. They are in the private-use area of a patched font.
const (
	plRight = "\ue0b0" // the point of a segment that ends on its right
	plLeft  = "\ue0b2" // the point of a segment that starts on its left
)

// mlSeg is one segment of the mode line.
type mlSeg struct {
	text string
	// prio is the order segments are dropped in when the row is too narrow: the lowest goes
	// first. 0 is never dropped.
	prio int
	// style colours the text; a zero style takes the segment's default.
	style *lipgloss.Style
	// parts, when set, are drawn instead of text, each in its own colour: the diff counts are
	// green and red in one segment. text is still their plain concatenation.
	parts []mlPart
}

// mlPart is a piece of a segment with its own foreground.
type mlPart struct {
	text string
	fg   color.Color
}

// modeLine draws the bottom row at the width of r.
func (m *Model) modeLine(r image.Rectangle) string {
	w := max(r.Dx(), 1)
	left, right := m.modeSegments()
	for {
		line := m.renderModeLine(left, right, w)
		if ansi.StringWidth(line) <= w {
			return line
		}
		next := dropLeast(&left, &right)
		if !next { // nothing droppable is left: cut what remains, never wrap
			return ansi.Truncate(line, w, "")
		}
	}
}

// modeSegments lists the segments left and right of the filler, in drawing order.
func (m *Model) modeSegments() (left, right []mlSeg) {
	if m.saving {
		left = append(left, mlSeg{text: "saving memory…", style: &m.styles.Warn})
	}
	// the start screen already says the folder, the branch and the model: they are said once
	landing := m.showLanding()
	if m.cwd != "" && !landing {
		left = append(left, mlSeg{text: sidebar.ShortPath(m.cwd, m.homeDir(), 28), prio: 4})
	}
	if m.branch != "" && !landing {
		left = append(left, mlSeg{text: "⎇ " + m.branch, prio: 5})
		// the counts go before the folder and the branch when the row is short
		if a, d := m.diffParts(); a != "" {
			left = append(left, mlSeg{text: a + " " + d, prio: 3, parts: []mlPart{{a, m.styles.T.DiffAdd}, {d, m.styles.T.DiffDel}}})
		}
	}

	// the model and the reasoning level are two segments, so a narrow row can drop the level
	// and keep the model
	if name := modelText(m.promptLabelName(), 28); name != "" && !landing {
		right = append(right, mlSeg{text: name, prio: 7})
	}
	if lvl := strings.TrimSpace(m.thinking); lvl != "" && !landing {
		right = append(right, mlSeg{text: "◇ " + lvl, prio: 3})
	}
	if m.compactions > 0 {
		right = append(right, mlSeg{text: fmt.Sprintf("↻ %d", m.compactions), prio: 2})
	}
	if m.rate.has {
		text := tokenRate(m.rate.tps)
		if m.rate.guess {
			text = "~" + text
		}
		right = append(right, mlSeg{text: text, prio: 1})
	}
	if t := m.piSegmentText(); t != "" {
		warn := m.styles.Warn
		right = append(right, mlSeg{text: t, prio: 2, style: &warn})
	}
	if t := m.updateSegmentText(); t != "" {
		warn := m.styles.Warn
		right = append(right, mlSeg{text: t, prio: 2, style: &warn})
	}
	ctx := sidebar.PercentStyle(m.percent, &m.styles)
	right = append(right, mlSeg{text: sidebar.PercentText(m.percent), style: &ctx})
	// the session's cost follows the context use: it is dropped after the branch and before the model
	if m.hasCost && m.cost != 0 {
		right = append(right, mlSeg{text: costText(m.cost), prio: 6})
	}
	if m.busy() && !m.runStart.IsZero() {
		right = append(right, mlSeg{text: chat.Live(m.now().Sub(m.runStart))})
	}
	return left, right
}

// costText is the session's cost: "$4.12", or "$0.0042" when it is under a cent.
func costText(v float64) string {
	if v < 0.01 && v > -0.01 {
		return fmt.Sprintf("$%.4f", v)
	}
	return fmt.Sprintf("$%.2f", v)
}

// tokenRate is "48 tok/s", with a decimal below ten.
func tokenRate(v float64) string {
	if v < 10 {
		return fmt.Sprintf("%.1f tok/s", v)
	}
	return fmt.Sprintf("%.0f tok/s", v)
}

// dropLeast removes the droppable segment with the lowest priority from either side. It
// reports false when every segment left is one that is never dropped.
func dropLeast(left, right *[]mlSeg) bool {
	best, side, at := 0, 0, -1
	for si, list := range []*[]mlSeg{left, right} {
		for i, s := range *list {
			if s.prio > 0 && (at < 0 || s.prio < best) {
				best, side, at = s.prio, si, i
			}
		}
	}
	if at < 0 {
		return false
	}
	list := []*[]mlSeg{left, right}[side]
	*list = append((*list)[:at:at], (*list)[at+1:]...)
	return true
}

// renderModeLine draws the segments at width w, with the filler between the two groups.
func (m *Model) renderModeLine(left, right []mlSeg, w int) string {
	st := &m.styles
	mode := m.mode()
	modeCol := m.modeColour(mode.Kind)
	block := lipgloss.NewStyle().Background(modeCol).Foreground(st.T.Bg).Bold(true).Render(" " + mode.Name + " ")

	var l, r string
	if m.powerline {
		l, r = m.powerlineGroups(block, modeCol, left, right)
	} else {
		l, r = m.plainGroups(block, left, right)
	}
	pad := w - ansi.StringWidth(l) - ansi.StringWidth(r)
	if pad < 0 {
		return l + r // too wide: the caller drops a segment
	}
	return l + strings.Repeat(" ", pad) + r
}

// powerlineGroups draws the left group (block, then segments, each ending in a point) and the
// right group (each starting in a point) on alternating raised backgrounds.
func (m *Model) powerlineGroups(block string, modeCol color.Color, left, right []mlSeg) (string, string) {
	st := &m.styles
	bgs := []color.Color{st.T.BgRaised, st.T.BgOverlay}
	paint := func(i int, s mlSeg) string {
		style := lipgloss.NewStyle().Background(bgs[i%2])
		if len(s.parts) > 0 {
			var b strings.Builder
			b.WriteString(style.Render(" "))
			for k, p := range s.parts {
				if k > 0 {
					b.WriteString(style.Render(" "))
				}
				b.WriteString(style.Foreground(p.fg).Render(p.text))
			}
			b.WriteString(style.Render(" "))
			return b.String()
		}
		if s.style != nil {
			style = style.Foreground(s.style.GetForeground())
		} else {
			style = style.Foreground(st.T.FgSubtle)
		}
		return style.Render(" " + s.text + " ")
	}
	point := func(glyph string, fg, bg color.Color) string {
		s := lipgloss.NewStyle().Foreground(fg)
		if bg != nil {
			s = s.Background(bg)
		}
		return s.Render(glyph)
	}

	var l strings.Builder
	l.WriteString(block)
	prev := modeCol
	for i, s := range left {
		l.WriteString(point(plRight, prev, bgs[i%2]))
		l.WriteString(paint(i, s))
		prev = bgs[i%2]
	}
	l.WriteString(point(plRight, prev, nil))

	var r strings.Builder
	for i, s := range right {
		next := bgs[i%2]
		r.WriteString(point(plLeft, next, prevBg(i, bgs)))
		r.WriteString(paint(i, s))
	}
	return l.String(), r.String()
}

// prevBg is the background to the left of right-group segment i: none for the first one, which
// opens onto the bar, else the segment before it.
func prevBg(i int, bgs []color.Color) color.Color {
	if i == 0 {
		return nil
	}
	return bgs[(i-1)%2]
}

// plainGroups draws the same segments with spaces between them and no point glyphs.
func (m *Model) plainGroups(block string, left, right []mlSeg) (string, string) {
	st := &m.styles
	join := func(segs []mlSeg) string {
		var parts []string
		for _, s := range segs {
			if len(s.parts) > 0 {
				var ps []string
				for _, p := range s.parts {
					ps = append(ps, lipgloss.NewStyle().Foreground(p.fg).Render(p.text))
				}
				parts = append(parts, strings.Join(ps, " "))
				continue
			}
			style := st.Subtle
			if s.style != nil {
				style = *s.style
			}
			parts = append(parts, style.Render(s.text))
		}
		return strings.Join(parts, "  ")
	}
	l := block
	if len(left) > 0 {
		l += " " + join(left)
	}
	r := join(right)
	if r != "" {
		r += " "
	}
	return l, r
}

// modeColour is the theme's colour for a kind of mode.
func (m *Model) modeColour(k ModeKind) color.Color {
	t := m.styles.T
	switch k {
	case KindNormal:
		return t.ModeNormal
	case KindSide:
		return t.ModeSide
	case KindSearch:
		return t.ModeSearch
	case KindPanel:
		return t.ModePanel
	case KindShell:
		return t.ModeShell
	case KindVisual:
		return t.ModeVisual
	case KindSecret:
		return t.Warning
	}
	return t.ModeInsert
}
