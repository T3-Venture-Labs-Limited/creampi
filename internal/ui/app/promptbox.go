package app

import (
	"image"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/charmbracelet/x/ansi"
)

// modelText is the model as the mode line shows it, cut with "…" when longer than max columns.
// The reasoning level is a segment of its own (see modeSegments).
func modelText(name string, max int) string {
	name = strings.TrimSpace(name)
	if name == "" || max < 1 {
		return ""
	}
	return ansi.Truncate(name, max, "…")
}

// promptLabelName is the model's name: its id, not the provider.
func (m *Model) promptLabelName() string {
	if m.modelName != "" {
		return m.modelName
	}
	if i := strings.LastIndex(m.model, "/"); i >= 0 {
		return m.model[i+1:]
	}
	return m.model
}

// editorRegion draws the prompt as a thin rounded box, like Grok's. The border carries no
// text: the model and the reasoning level are on the mode line. The border takes the accent
// colour while the prompt has the keyboard.
func (m *Model) editorRegion(r image.Rectangle) string {
	if m.sec.sf != nil {
		return m.secretRegion(r)
	}
	w, h := r.Dx(), r.Dy()
	if w < 6 || h < 3 {
		return lipgloss.NewStyle().Width(max(w, 1)).Height(max(h, 1)).Render(m.ed.View())
	}
	st := &m.styles
	border := st.T.Border
	if m.focus == keys.Editor {
		border = st.T.BorderFocus
	}
	line := lipgloss.NewStyle().Foreground(border)
	inner := w - 2

	top := line.Render("╭" + strings.Repeat("─", inner) + "╮")
	var rows []string
	body := strings.Split(m.ed.View(), "\n")
	for i := 0; i < h-2; i++ {
		text := ""
		if i < len(body) {
			text = body[i]
		}
		text = ansi.Truncate(text, inner, "")
		pad := max(inner-ansi.StringWidth(text), 0)
		rows = append(rows, line.Render("│")+text+strings.Repeat(" ", pad)+line.Render("│"))
	}
	bottom := line.Render("╰" + strings.Repeat("─", inner) + "╯")
	return strings.Join(append(append([]string{top}, rows...), bottom), "\n")
}
