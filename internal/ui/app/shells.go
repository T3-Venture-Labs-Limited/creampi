package app

import (
	"fmt"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/shell"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/shelltool"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/shellview"
)

// shellState is what the app knows about the shell service.
type shellState struct {
	mgr *shell.Manager
	// open shows a session in the attach view (the agent offering a session goes through it).
	open func(id string) tea.Cmd
	view *shellview.View
	// unwatch stops the screen watcher of the open view.
	unwatch func()
	// frame is the time between redraws of a busy screen (zero in tests).
	frame time.Duration
	// agents is the agent table /spawn uses.
	agents  func() map[string]shelltool.Agent
	ticking bool
}

// SetShells gives the app the shell service. Without it there are no shell
// sessions and nothing changes for the user.
func (m *Model) SetShells(mgr *shell.Manager) {
	m.sh.mgr = mgr
	m.sh.open = m.openShellView
	m.sh.frame = shellview.FrameInterval
}

// shellsRunning lists the live shell sessions, for quitting and for the
// worktree move's warning.
func (m *Model) shellsRunning() []shell.Info {
	if m.sh.mgr == nil {
		return nil
	}
	return m.sh.mgr.Running()
}

func shellLine(i shell.Info) string {
	where := ""
	if i.Cwd != "" {
		where = " in " + filepath.Base(i.Cwd)
	}
	return fmt.Sprintf("%s: %s%s (%s)", i.Name, i.Command, where, i.State)
}

// confirmQuitWithShells asks before ending running shell sessions.
func (m *Model) confirmQuitWithShells(running []shell.Info) {
	m.chooseEnum(fmt.Sprintf("%d shell session%s still running — quit anyway?", len(running), plural(len(running))),
		"Cancel", []string{"Cancel", "Quit and end them"}, func(c string) tea.Cmd {
			if c != "Quit and end them" {
				return nil
			}
			return m.quitNow()
		})
	if top := m.dialogs.Top(); top != nil {
		for _, i := range running {
			top.Preview = append(top.Preview, shellLine(i))
		}
	}
}

// ShellOpenMsg is the agent offering a session to the user (interactive mode,
// or `attach`).
type ShellOpenMsg struct{ ID string }

// shellUIAdapter lets the shell tool service reach the UI without blocking: the
// request goes through the program's message queue, so it is handled between
// keystrokes, when the editor and dialogs can be looked at safely.
type shellUIAdapter struct{ m *Model }

// ShellUI is what the shell tool service shows sessions through.
func (m *Model) ShellUI() shelltool.UI { return shellUIAdapter{m} }

func (u shellUIAdapter) AgentOpened(id string) {
	if u.m.send != nil {
		go u.m.send(ShellOpenMsg{ID: id})
	}
}

// shellOffered handles a session the agent opened for the user. The view opens
// only when that cannot disturb the user: an empty editor and no dialog. Otherwise
// a toast says where to attach, and no keystroke goes to the session.
func (m *Model) shellOffered(msg ShellOpenMsg) tea.Cmd {
	name := msg.ID
	if m.sh.mgr != nil {
		if s, ok := m.sh.mgr.Get(msg.ID); ok {
			name = s.Info().Name
		}
	}
	if m.ed.Value() == "" && m.dialogs.Len() == 0 && !m.quitting && m.sh.open != nil {
		return m.sh.open(msg.ID)
	}
	return m.showToast("agent opened " + name + " · ctrl+o attach")
}
