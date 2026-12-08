package app

import (
	"context"
	"fmt"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// pendingChange is a saved change that Pi has not picked up yet.
type pendingChange struct {
	Label string
	Needs settings.Apply // ApplyReload or ApplyRestart
}

// applyState is the Apply step of the Settings screen (design S3).
type applyState struct {
	pending []pendingChange
	waiting bool // apply as soon as the running turn ends
	running bool
}

type appliedMsg struct {
	err       error
	restarted bool
	count     int
}

// addPending records a saved change that needs Apply. The same label twice is
// one entry; if either asks for a restart, the entry needs one.
func (m *Model) addPending(label string, how settings.Apply) {
	for i, p := range m.applying.pending {
		if p.Label == label {
			if how == settings.ApplyRestart {
				m.applying.pending[i].Needs = how
			}
			return
		}
	}
	m.applying.pending = append(m.applying.pending, pendingChange{Label: label, Needs: how})
}

func (m *Model) needsRestart() bool {
	for _, p := range m.applying.pending {
		if p.Needs == settings.ApplyRestart {
			return true
		}
	}
	return m.be != nil && !m.be.CanReload()
}

// pendingFooter is "3 changes pending · a Apply" (with how many need a restart).
func (m *Model) pendingFooter() string {
	n := len(m.applying.pending)
	if n == 0 {
		return ""
	}
	word := "changes"
	if n == 1 {
		word = "change"
	}
	s := fmt.Sprintf("%d %s pending", n, word)
	var restart []string
	for _, p := range m.applying.pending {
		if p.Needs == settings.ApplyRestart {
			restart = append(restart, p.Label)
		}
	}
	if len(restart) > 0 {
		s += fmt.Sprintf(" (%d need a restart)", len(restart))
	}
	// the window covers the status line, so the pending changes are named here
	return s + ": " + m.pendingLabels() + " · a Apply"
}

// applyStart is Apply (the Settings screen's `a`, the palette, and /reload).
// While Pi is running a turn it asks whether to wait or abort.
func (m *Model) applyStart() tea.Cmd {
	if m.be == nil || m.applying.running {
		return nil
	}
	if m.working {
		m.picker = "applywait"
		m.OpenDialog(dialog.Frame{
			Title:   "Pi is working",
			Items:   []dialog.Item{{Label: "Wait for the turn to finish, then apply"}, {Label: "Abort the turn and apply"}, {Label: "Cancel"}},
			Preview: []string{m.pendingFooter()},
			Help:    "enter choose · esc cancel",
		})
		return nil
	}
	return m.applyRun()
}

func (m *Model) applyChoice() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil {
		return nil
	}
	cur := top.Cursor
	m.picker = m.settingsPicker()
	m.closeDialog()
	switch cur {
	case 0:
		m.applying.waiting = true
		return m.showToast("applying when the turn finishes")
	case 1:
		m.applying.waiting = true
		return m.call("abort", map[string]any{"type": "abort"})
	}
	return nil
}

// applyWhenIdle starts a waiting Apply once the turn has ended.
func (m *Model) applyWhenIdle() tea.Cmd {
	if !m.applying.waiting || m.working {
		return nil
	}
	m.applying.waiting = false
	return m.applyRun()
}

// applyRun reloads Pi in place, or restarts it on the same session when a
// pending change needs that or the bridge is unavailable.
func (m *Model) applyRun() tea.Cmd {
	m.applying.running = true
	be, send := m.be, m.send
	restart, n := m.needsRestart(), len(m.applying.pending)
	return func() tea.Msg {
		ctx := context.Background()
		if restart {
			err := be.Restart(ctx, func() {
				if send != nil {
					send(savingMsg{})
				}
			})
			return appliedMsg{err: err, restarted: true, count: n}
		}
		return appliedMsg{err: be.Reload(ctx), count: n}
	}
}

// applied takes the result: on success the pending list is cleared and what
// Pi offers (commands, skills, models, state) is read again. The transcript,
// the editor text and the scroll position are not touched on a reload.
func (m *Model) applied(msg appliedMsg) tea.Cmd {
	m.applying.running = false
	if msg.err != nil {
		return m.showToast("apply failed: " + msg.err.Error())
	}
	m.applying.pending = nil
	if m.agentDir != "" {
		m.exts = pi.ListExtensions(m.agentDir) // the sidebar's Extensions list follows the saved filters
	}
	m.refreshSettings() // the footer
	m.refreshReasoning()
	m.skillChecked = false // skills may have changed: the next facts load checks again
	var reread tea.Cmd
	if m.set.open {
		m.set.set = settings.Load(m.agentDir, m.cwd)
		reread = m.loadSkills()
	}
	cmds := []tea.Cmd{m.loadFacts(), reread, m.runHealth()}
	if msg.restarted {
		m.crash, m.working, m.saving = nil, false, false
		m.rebuilding = true
		cmds = append(cmds, m.loadHistory(), m.showToast("applied: Pi was restarted on the same session"))
	} else {
		cmds = append(cmds, m.showToast("applied"))
	}
	if m.resendOverrides != nil { // session-only skill and memory switches (task 3.2)
		cmds = append(cmds, m.resendOverrides())
	}
	return tea.Batch(cmds...)
}

func (m *Model) pendingLabels() string {
	var s []string
	for _, p := range m.applying.pending {
		s = append(s, p.Label)
	}
	return strings.Join(s, ", ")
}
