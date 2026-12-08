package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/shell"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/shelltool"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

// ShellEventMsg says a shell session started, went quiet, woke up, ended or was
// removed. The service sends it from its own goroutines; the app only redraws.
type ShellEventMsg struct{}

// shellTickMsg refreshes the sessions list while sessions run: their last output
// line changes without any event.
type shellTickMsg struct{}

type shellTakeoverDoneMsg struct {
	id     string
	err    error
	exited bool
}

// SetShellAgents sets where /spawn finds the agent table (defaults are used when nil).
func (m *Model) SetShellAgents(f func() map[string]shelltool.Agent) { m.sh.agents = f }

func (m *Model) agentTable() map[string]shelltool.Agent {
	if m.sh.agents != nil {
		if t := m.sh.agents(); t != nil {
			return t
		}
	}
	return shelltool.DefaultAgents()
}

// ---- the list --------------------------------------------------------------

func stateIcon(s shell.State) string {
	switch s {
	case shell.Exited:
		return "○"
	case shell.Quiet:
		return "◐"
	}
	return "●"
}

// shellSection is the sidebar's Shells section: every session with its command,
// folder, state and last output line.
func (m *Model) shellSection() (sidebar.Section, bool) {
	if m.sh.mgr == nil {
		return sidebar.Section{}, false
	}
	infos := m.sh.mgr.List()
	if len(infos) == 0 {
		return sidebar.Section{}, false
	}
	sec := sidebar.Section{Title: "Shells"}
	if len(infos) > 1 {
		sec.Title += fmt.Sprintf(" · %d", len(infos))
	}
	for _, i := range infos {
		mark := string(i.State)
		if i.State == shell.Exited {
			mark = fmt.Sprintf("exited %d", i.ExitCode)
		}
		sec.Entries = append(sec.Entries, sidebar.Entry{Label: stateIcon(i.State) + " " + i.Name, Mark: mark, Ref: "shell:" + i.ID})
		sec.Entries = append(sec.Entries, sidebar.Entry{Label: i.Command, Info: true})
		detail := filepath.Base(i.Cwd)
		if i.LastLine != "" {
			detail += " · " + i.LastLine
		}
		sec.Entries = append(sec.Entries, sidebar.Entry{Label: detail, Info: true})
	}
	return sec, true
}

// shellStatusBits is the status line's count of running sessions.
func (m *Model) shellStatusBits() []string {
	n := len(m.shellsRunning())
	if n == 0 {
		return nil
	}
	return []string{m.styles.Info.Render(fmt.Sprintf("$ %d shell%s", n, plural(n)))}
}

// shellEvent redraws on an event and keeps the list fresh while sessions run.
func (m *Model) shellEvent() tea.Cmd {
	if len(m.shellsRunning()) == 0 || m.sh.ticking {
		return nil
	}
	m.sh.ticking = true
	return m.after(time.Second, func() tea.Msg { return shellTickMsg{} })
}

func (m *Model) shellTick() tea.Cmd {
	m.sh.ticking = false
	return m.shellEvent()
}

// ---- finding a session -----------------------------------------------------

// latestShell is the newest running session, else the newest session.
func (m *Model) latestShell() (shell.Info, bool) {
	if m.sh.mgr == nil {
		return shell.Info{}, false
	}
	infos := m.sh.mgr.List()
	for i := len(infos) - 1; i >= 0; i-- {
		if infos[i].State != shell.Exited {
			return infos[i], true
		}
	}
	if len(infos) > 0 {
		return infos[len(infos)-1], true
	}
	return shell.Info{}, false
}

// resolveShell finds a session by id or name (a unique prefix of either works).
func (m *Model) resolveShell(arg string) (shell.Info, bool) {
	arg = strings.TrimSpace(arg)
	if m.sh.mgr == nil {
		return shell.Info{}, false
	}
	var hit []shell.Info
	for _, i := range m.sh.mgr.List() {
		if i.ID == arg || i.Name == arg {
			return i, true
		}
		if arg != "" && (strings.HasPrefix(i.ID, arg) || strings.HasPrefix(i.Name, arg)) {
			hit = append(hit, i)
		}
	}
	if len(hit) == 1 {
		return hit[0], true
	}
	return shell.Info{}, false
}

// pickShell asks which session when there is more than one, and calls pick.
func (m *Model) pickShell(title string, pick func(shell.Info) tea.Cmd) tea.Cmd {
	infos := m.sh.mgr.List()
	switch len(infos) {
	case 0:
		return m.showToast("no shell sessions")
	case 1:
		return pick(infos[0])
	}
	var labels []string
	byLabel := map[string]shell.Info{}
	for _, i := range infos {
		l := fmt.Sprintf("%s · %s · %s", i.Name, i.Command, i.State)
		labels = append(labels, l)
		byLabel[l] = i
	}
	m.chooseEnum(title, "", labels, func(choice string) tea.Cmd { return pick(byLabel[choice]) })
	return nil
}

func (m *Model) shellTarget(arg, title string, do func(shell.Info) tea.Cmd) tea.Cmd {
	if m.sh.mgr == nil {
		return m.showToast("shell sessions are not available")
	}
	if strings.TrimSpace(arg) != "" {
		i, ok := m.resolveShell(arg)
		if !ok {
			return m.showToast("no shell session " + strings.TrimSpace(arg))
		}
		return do(i)
	}
	return m.pickShell(title, do)
}

// ---- commands --------------------------------------------------------------

// spawnShell starts an agent CLI in the working folder and opens it.
func (m *Model) spawnShell(args string) tea.Cmd {
	if m.sh.mgr == nil {
		return m.showToast("shell sessions are not available")
	}
	table := m.agentTable()
	agent, prompt := "", strings.TrimSpace(args)
	if first, rest, _ := strings.Cut(prompt, " "); first != "" {
		if _, ok := table[first]; ok {
			agent, prompt = first, strings.TrimSpace(rest)
		}
	}
	prompt = strings.Trim(prompt, `"'`)
	argv, err := shelltool.ResolveAgent(table, agent, prompt)
	if err != nil {
		return m.showToast(err.Error())
	}
	name := agent
	if name == "" {
		name = "pi"
	}
	s, err := m.sh.mgr.Start(shell.Spec{Name: name, Argv: argv, Cwd: m.cwd, Reason: "started from creampi"})
	if err != nil {
		return m.showToast("could not start " + argv[0] + ": " + err.Error())
	}
	return tea.Batch(m.openShellView(s.ID()), m.shellEvent())
}

func (m *Model) askSpawn() tea.Cmd {
	if m.sh.mgr == nil {
		return m.showToast("shell sessions are not available")
	}
	m.followUp = "setinput"
	m.set.input = func(text string) tea.Cmd { return m.spawnShell(text) }
	m.OpenDialog(dialog.Frame{
		Title: "Spawn an agent", Input: true, Placeholder: "pi · codex · claude · cursor, then an optional prompt",
		Help: "enter start · esc cancel",
	})
	return nil
}

// attachShell opens a session's view: the one named, else the latest running one.
func (m *Model) attachShell(arg string) tea.Cmd {
	if strings.TrimSpace(arg) == "" {
		if i, ok := m.latestShell(); ok {
			return m.openShellView(i.ID)
		}
		return m.showToast("no shell sessions")
	}
	return m.shellTarget(arg, "", func(i shell.Info) tea.Cmd { return m.openShellView(i.ID) })
}

// chooseAttach is the palette entry: pick which session to open.
func (m *Model) chooseAttach() tea.Cmd {
	if m.sh.mgr == nil {
		return m.showToast("shell sessions are not available")
	}
	return m.pickShell("Attach to which session?", func(i shell.Info) tea.Cmd { return m.openShellView(i.ID) })
}

func (m *Model) dismissShell(arg string) tea.Cmd {
	return m.shellTarget(arg, "Dismiss which session?", func(i shell.Info) tea.Cmd { return m.confirmDismiss(i) })
}

// confirmDismiss asks before ending a session that is still running.
func (m *Model) confirmDismiss(i shell.Info) tea.Cmd {
	if i.State == shell.Exited {
		return m.doDismiss(i.ID)
	}
	m.chooseEnum("End "+i.Name+" ("+i.Command+") and remove it?", "Cancel", []string{"Cancel", "End it"}, func(c string) tea.Cmd {
		if c != "End it" {
			return nil
		}
		return m.doDismiss(i.ID)
	})
	return nil
}

func (m *Model) doDismiss(id string) tea.Cmd {
	mgr := m.sh.mgr
	if m.sh.view != nil && m.sh.view.Sess.ID() == id {
		m.closeShellView()
	}
	return func() tea.Msg {
		_ = mgr.Dismiss(id) // waits for the program to end: not on the UI goroutine
		return ShellEventMsg{}
	}
}

// takeoverShell gives a session the whole terminal until the user detaches.
func (m *Model) takeoverShell(arg string) tea.Cmd {
	return m.shellTarget(arg, "Take over which session?", func(i shell.Info) tea.Cmd {
		s, ok := m.sh.mgr.Get(i.ID)
		if !ok {
			return nil
		}
		if s.State() == shell.Exited {
			return m.showToast(i.Name + " has exited")
		}
		m.closeShellView()
		tk := shell.NewTakeover(s)
		id := i.ID
		return tea.Exec(tk, func(err error) tea.Msg { return shellTakeoverDoneMsg{id: id, err: err, exited: tk.Exited} })
	})
}

func (m *Model) takeoverDone(msg shellTakeoverDoneMsg) tea.Cmd {
	name := msg.id
	if s, ok := m.sh.mgr.Get(msg.id); ok {
		name = s.Info().Name
	}
	switch {
	case msg.err != nil:
		return m.showToastKind("takeover of "+name+" failed: "+msg.err.Error(), "error")
	case msg.exited:
		return m.showToast(name + " exited")
	}
	return m.showToast("detached from " + name + " · it keeps running")
}

// sidebarShellKey handles the keys of a selected Shells entry. It reports whether
// the key was one of its own.
func (m *Model) sidebarShellKey(ref, k string) (tea.Cmd, bool) {
	id, ok := strings.CutPrefix(ref, "shell:")
	if !ok {
		return nil, false
	}
	i, found := m.resolveShell(id)
	if !found {
		return nil, false
	}
	switch k {
	case "enter":
		return m.openShellView(i.ID), true
	case "x":
		return m.confirmDismiss(i), true
	case "T":
		return m.takeoverShell(i.ID), true
	}
	return nil, false
}
