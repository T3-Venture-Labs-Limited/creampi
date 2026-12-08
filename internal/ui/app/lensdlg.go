package app

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// lensCommands are the pi-lens commands that produce a report. They exist
// only when pi-lens is loaded in Pi (get_commands lists them).
var lensCommands = []struct{ name, label, hint string }{
	{"lens-health", "Health", "tools, LSP and runner state"},
	{"lens-map", "Map", "project structure"},
	{"lens-tdi", "TDI", "technical-debt index"},
	{"lens-perf", "Performance", "analysis timings"},
	{"lens-tools", "Tools", "installed analysis tools"},
}

// lensCapture collects the notify records that one lens command produces. Pi
// answers the command's prompt after those notifications, but creampi receives
// them by two routes, so the capture ends a moment after the answer.
type lensCapture struct {
	cmd   string
	label string
	lines []string
	gen   int
	// onDone, when set, takes the captured lines instead of the lens report.
	onDone func(lines []string, err error) tea.Cmd
}

// lensCaptureGrace is how long the capture stays open after the answer.
const lensCaptureGrace = 150 * time.Millisecond

type lensDoneMsg struct {
	gen int
	err error
}

type lensFinishMsg struct{ gen int }

// availableLens lists the lens commands this Pi has.
func (m *Model) availableLens() []int {
	have := map[string]bool{}
	for _, c := range m.commands {
		have[c.Name] = true
	}
	var out []int
	for i, lc := range lensCommands {
		if have[lc.name] {
			out = append(out, i)
		}
	}
	return out
}

func (m *Model) openLens() tea.Cmd {
	idx := m.availableLens()
	if len(idx) == 0 {
		return m.showToast("pi-lens commands are not available")
	}
	m.palette = false
	m.picker = "lens"
	f := dialog.Frame{Title: "pi-lens", Help: "enter run · esc close"}
	for _, i := range idx {
		f.Items = append(f.Items, dialog.Item{Label: lensCommands[i].label, Hint: lensCommands[i].hint})
	}
	m.OpenDialog(f)
	return nil
}

// runLens sends the highlighted command and starts capturing its notifies.
func (m *Model) runLens() tea.Cmd {
	top := m.dialogs.Top()
	idx := m.availableLens()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(idx) {
		return nil
	}
	lc := lensCommands[idx[top.Cursor]]
	m.lensGen++
	m.lensCap = &lensCapture{cmd: lc.name, label: lc.label, gen: m.lensGen}
	gen, be := m.lensGen, m.be
	m.picker = "lensrun"
	top.Title, top.Items, top.Help, top.Preview = "pi-lens · "+lc.label, []dialog.Item{{Label: "running…"}}, "esc cancel", nil
	return func() tea.Msg {
		_, err := be.Call(context.Background(), map[string]any{"type": "prompt", "message": "/" + lc.name})
		return lensDoneMsg{gen: gen, err: err}
	}
}

// lensNotify takes a notify into the open capture instead of showing a toast.
// It reports whether it did.
func (m *Model) lensNotify(text string) bool {
	if m.lensCap == nil {
		return false
	}
	m.lensCap.lines = append(m.lensCap.lines, strings.TrimRight(ansi.Strip(text), "\n"))
	return true
}

func (m *Model) lensDone(msg lensDoneMsg) tea.Cmd {
	if m.lensCap == nil || msg.gen != m.lensCap.gen {
		return nil
	}
	if msg.err != nil {
		if done := m.lensCap.onDone; done != nil {
			m.lensCap = nil
			return done(nil, msg.err)
		}
		m.lensCap = nil
		m.closeLensRun()
		return m.showToast("pi-lens: " + msg.err.Error())
	}
	gen := msg.gen
	return m.after(lensCaptureGrace, func() tea.Msg { return lensFinishMsg{gen: gen} })
}

func (m *Model) closeLensRun() {
	if m.picker == "lensrun" || m.picker == "lens" || m.picker == "lensreport" {
		m.picker = ""
		m.closeDialog()
	}
}

// lensFinish ends the capture and shows the report.
func (m *Model) lensFinish(msg lensFinishMsg) tea.Cmd {
	c := m.lensCap
	if c == nil || msg.gen != c.gen {
		return nil
	}
	m.lensCap = nil
	if c.onDone != nil {
		return c.onDone(c.lines, nil)
	}
	if m.picker != "lensrun" { // the user closed the dialog meanwhile
		return nil
	}
	m.lensReport = strings.Join(c.lines, "\n\n")
	if strings.TrimSpace(m.lensReport) == "" {
		m.lensReport = "(pi-lens printed nothing)"
	}
	top := m.dialogs.Top()
	if top == nil {
		return nil
	}
	m.picker = "lensreport"
	top.Title, top.Help = "pi-lens · "+c.label, "↑↓ scroll · y copy · esc close"
	top.Items = nil
	for _, ln := range strings.Split(ansi.Wrap(m.lensReport, 76, ""), "\n") {
		top.Items = append(top.Items, dialog.Item{Label: ln})
	}
	top.Cursor = 0
	return nil
}

// copyLensReport copies the whole report text.
func (m *Model) copyLensReport() tea.Cmd {
	c, text := m.copier, m.lensReport
	return func() tea.Msg { return copiedMsg{how: c.Copy(text), text: text} }
}
