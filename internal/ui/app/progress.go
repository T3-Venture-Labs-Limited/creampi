package app

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// The terminal's own progress indicator (OSC 9;4): the tab or the taskbar entry says
// what the agent is doing while creampi is not the window in front. Bubble Tea writes the sequence
// when the value changes and clears it on exit.

// progressKeepAlive is how often the same state is written again while it lasts. The protocol has no
// way to tell a stale indicator, so Ghostty takes one away about 15 seconds after it last heard of
// it; a program that means it says it again.
const progressKeepAlive = 5 * time.Second

type progressTickMsg struct{}

// progressBar is the state to show, nil for none: an error after Pi has exited, a warning while
// something waits for the user (a subagent that needs attention, a secret the agent asked for), and
// an indeterminate bar while a turn, a compaction or a background subagent is going.
func (m *Model) progressBar() *tea.ProgressBar {
	if !m.termProgress {
		return nil
	}
	// Bubble Tea writes a state only when it differs from the last one, so the value steps back and
	// forth by one for every keep-alive period: too little to see, enough to be written again.
	beat := int(m.now().Unix()/int64(progressKeepAlive/time.Second)) % 2
	_, attention := m.subCounts()
	switch {
	case m.crash != nil:
		return tea.NewProgressBar(tea.ProgressBarError, 100-beat)
	case attention > 0 || m.sec.sf != nil:
		return tea.NewProgressBar(tea.ProgressBarWarning, 100-beat)
	case m.busy() || m.compacting || len(m.subCards()) > 0:
		return &tea.ProgressBar{State: tea.ProgressBarIndeterminate, Value: beat}
	}
	return nil
}

// armProgress keeps a redraw coming while a state is shown, so the keep-alive is written even when
// nothing else on the screen changes (Pi has exited, or a request waits for the user).
func (m *Model) armProgress() tea.Cmd {
	if m.progArmed || m.progressBar() == nil {
		return nil
	}
	m.progArmed = true
	return m.after(progressKeepAlive, func() tea.Msg { return progressTickMsg{} })
}
