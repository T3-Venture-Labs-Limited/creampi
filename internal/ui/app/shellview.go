package app

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/shell"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/shellview"
)

// shellFrameMsg says the open session's screen changed. At most one arrives per
// FrameInterval: a program that prints a lot does not make creampi redraw
// faster than that.
type shellFrameMsg struct{ id string }

// openShellView shows a session in the attach view over the chat.
func (m *Model) openShellView(id string) tea.Cmd {
	if m.sh.mgr == nil {
		return nil
	}
	s, ok := m.sh.mgr.Get(id)
	if !ok {
		return m.showToast("no shell session " + id)
	}
	m.closeShellView()
	m.sh.view = shellview.New(s, m.w, m.h)
	if s.State() == shell.Exited {
		return nil // already over: the view shows its last screen
	}
	return m.waitFrame(s)
}

// closeShellView leaves the view; the session keeps running.
func (m *Model) closeShellView() {
	if m.sh.view != nil {
		m.sh.view.Close()
		m.sh.view = nil
	}
	if m.sh.unwatch != nil {
		m.sh.unwatch()
		m.sh.unwatch = nil
	}
}

// waitFrame waits for the screen to change, then lets one frame interval pass so
// a burst of output becomes a single redraw.
func (m *Model) waitFrame(s *shell.Session) tea.Cmd {
	if m.sh.unwatch != nil {
		m.sh.unwatch()
	}
	ch, stop := s.Watch()
	m.sh.unwatch = stop
	id, gap := s.ID(), m.sh.frame
	done := s.Done()
	return func() tea.Msg {
		select {
		case <-ch:
		case <-done:
		}
		if gap > 0 {
			time.Sleep(gap)
		}
		return shellFrameMsg{id: id}
	}
}

// shellFrame redraws (the Update that carries this message does it) and waits
// for the next change.
func (m *Model) shellFrame(msg shellFrameMsg) tea.Cmd {
	v := m.sh.view
	if v == nil || v.Sess.ID() != msg.id {
		return nil
	}
	if v.Sess.State() == shell.Exited {
		// this frame shows the final state; nothing more will change, and the closed
		// Done channel would otherwise make the next wait return at once, forever
		return nil
	}
	return m.waitFrame(v.Sess)
}

// shellViewKey sends a key to the open session. The detach key closes the view.
func (m *Model) shellViewKey(msg tea.KeyPressMsg) tea.Cmd {
	if m.sh.view.Key(msg) == shellview.Detach {
		m.closeShellView()
	}
	return nil
}

// shellViewLayer draws the open view over everything else.
func (m *Model) shellViewLayer() *lipgloss.Layer {
	v := m.sh.view
	if v == nil {
		return nil
	}
	if v.W != m.w || v.H != m.h {
		v.Resize(m.w, m.h)
	}
	return lipgloss.NewLayer(v.Render(&m.styles)).X(0).Y(0).Z(30)
}
