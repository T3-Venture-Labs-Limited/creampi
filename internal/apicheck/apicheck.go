// Package apicheck compiles every third-party API the design names, at the
// pinned module versions. If a pin drifts or an API disappears, `go build`
// fails here first. It has no runtime behaviour.
package apicheck

import (
	"image/color"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2/quick"
	"github.com/aymanbagabas/go-udiff"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/charmtone"
	"github.com/sahilm/fuzzy"
	"golang.org/x/image/draw"
)

type model struct{}

func (model) Init() tea.Cmd                         { return nil }
func (m model) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (model) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.ReportFocus = true
	v.Cursor = tea.NewCursor(0, 0)
	return v
}

// Touch references the APIs; it is never called.
func Touch() {
	_ = tea.NewProgram(model{})
	_ = tea.Tick(50*time.Millisecond, func(time.Time) tea.Msg { return nil })
	_ = tea.SetClipboard("x")
	_ = tea.RequestBackgroundColor
	_ = tea.RequestWindowSize
	_ = tea.ExecProcess
	var _ tea.KeyboardEnhancementsMsg
	var _ tea.PasteMsg
	var _ tea.FocusMsg
	var _ tea.BlurMsg
	var _ tea.KeyPressMsg

	l := lipgloss.NewLayer("a").X(0).Y(0).Z(1)
	_ = lipgloss.NewCompositor(l).Render()
	_ = lipgloss.NewCanvas(10, 5).Compose(lipgloss.NewCompositor(l)).Render()
	_ = lipgloss.Place(10, 5, lipgloss.Center, lipgloss.Center, "x")
	_ = lipgloss.Blend1D(8, color.White, color.Black)
	_ = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Render("x")
	_ = lipgloss.JoinHorizontal(lipgloss.Top, "a", "b")

	r, _ := glamour.NewTermRenderer(glamour.WithWordWrap(80), glamour.WithChromaFormatter("terminal16m"))
	_, _ = r.Render("# x")

	ta := textarea.New()
	ta.DynamicHeight = true
	ta.ShowLineNumbers = false
	_ = textinput.New()
	_ = key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "x"))
	_ = help.New()

	_ = quick.Highlight
	_ = udiff.Unified("a", "b", "x", "y")
	_ = fuzzy.Find("a", []string{"a"})
	_ = ansi.StringWidth("x")
	_ = ansi.Truncate("x", 1, "")
	_ = ansi.SetSystemClipboard
	_ = charmtone.Charple
	_ = draw.CatmullRom
}
