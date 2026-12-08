package app

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// compactOverlays says the screen is too short for an overlay window's title and rules: below this
// many rows they give their space to the content.
const compactOverlayRows = 16

// overlayBox draws an overlay window's body: a title and a rule above, a rule and the help below,
// or on a short screen only the content and the help, so the content keeps its rows.
func (m *Model) overlayBox(title string, view []string, help string, boxW, cw int) string {
	st := &m.styles
	var lines []string
	if m.h >= compactOverlayRows {
		lines = append(lines, ansi.Truncate(title, cw, "…"), st.Faint.Render(strings.Repeat("─", cw)))
		lines = append(lines, view...)
		lines = append(lines, st.Faint.Render(strings.Repeat("─", cw)))
	} else {
		lines = append(lines, view...)
	}
	lines = append(lines, st.Faint.Render(dialog.FitHelp(help, cw)))
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(st.T.BorderFocus).
		Padding(0, 1).Width(boxW).Render(strings.Join(lines, "\n"))
}

// overlayBodyRows is how many content rows an overlay window may have: all but the mode line and the
// window's own chrome. full is the chrome rows on a tall screen (title, two rules, help, border).
func (m *Model) overlayBodyRows(full int) int {
	if m.h < compactOverlayRows {
		return max(m.h-4, 1) // the mode line, the help and the border
	}
	return max(m.h-full, 1)
}
