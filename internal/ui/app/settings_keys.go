package app

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// keysBody lists every creampi action with its keys, grouped by where it
// applies (replaces /hotkeys). It reads the single key table, so a key added
// anywhere shows here.
func (m *Model) keysBody() tabBody {
	groups := []struct {
		title string
		match func(a keys.Action) bool
	}{
		{"Everywhere", func(a keys.Action) bool { return len(a.Focus) == 0 }},
		{"Editor", func(a keys.Action) bool { return hasFocus(a, keys.Editor) }},
		{"Chat", func(a keys.Action) bool { return hasFocus(a, keys.Chat) }},
		{"Sidebar", func(a keys.Action) bool { return hasFocus(a, keys.Sidebar) }},
		{"Dialogs", func(a keys.Action) bool { return hasFocus(a, keys.Dialog) }},
	}
	searching := strings.TrimSpace(m.settingsSearch()) != ""
	var items []dialog.Item
	m.set.rows = nil
	for _, g := range groups {
		var acts []keys.Action
		for _, a := range keys.Table() {
			if len(a.Focus) == 0 && g.title != "Everywhere" {
				continue
			}
			if g.match(a) {
				acts = append(acts, a)
			}
		}
		if len(acts) == 0 {
			continue
		}
		folded := m.set.keysFolded[g.title] && !searching
		if searching { // a search lists the matching keys under plain headings
			items = append(items, dialog.Item{Label: g.title, Header: true})
		} else {
			mark := "▾"
			if folded {
				mark = "▸"
			}
			items = append(items, dialog.Item{Label: fmt.Sprintf("%s %s", mark, g.title), Hint: fmt.Sprintf("%d keys", len(acts))})
			m.set.rows = append(m.set.rows, setRow{kind: "keygroup", text: g.title})
		}
		if folded {
			continue
		}
		for _, a := range acts {
			items = append(items, dialog.Item{Label: "  " + a.Desc, Hint: a.Key})
			m.set.rows = append(m.set.rows, setRow{kind: "key"})
		}
	}
	return tabBody{Items: items, Help: "enter fold / unfold a group"}
}

// keysKey folds or unfolds the highlighted group.
func (m *Model) keysKey(k string) (tea.Cmd, bool) {
	if k != "enter" && k != "space" {
		return nil, false
	}
	r, ok := m.currentRow()
	if !ok || r.kind != "keygroup" {
		return nil, false
	}
	if m.set.keysFolded == nil {
		m.set.keysFolded = map[string]bool{}
	}
	m.set.keysFolded[r.text] = !m.set.keysFolded[r.text]
	m.refreshSettings()
	return nil, true
}

func hasFocus(a keys.Action, f keys.Focus) bool {
	for _, x := range a.Focus {
		if x == f {
			return true
		}
	}
	return false
}

// ---- command routing (task 2.4) ----

// tabCommand opens a Settings tab.
func tabCommand(tab int) localCommand {
	return func(m *Model, _ string) tea.Cmd { return m.openSettings(tab) }
}

func init() {
	for name, tab := range map[string]int{
		"scoped-models": setModels,
		"mcp":           setMCP,
		"skills":        setSkills,
		"tools":         setTools,
		"extensions":    setPackages,
		"memory":        setMemory,
		"hotkeys":       setKeys,
	} {
		localCommands[name] = tabCommand(tab)
	}
	localCommands["login"] = func(m *Model, args string) tea.Cmd { return m.openLogin(args) }
	localCommands["logout"] = func(m *Model, args string) tea.Cmd { return m.openLogout(args) }
	for _, name := range []string{"share", "bug"} {
		name := name
		localCommands[name] = func(m *Model, _ string) tea.Cmd { return m.usePlainPi(name) }
	}
}

// loginDoneMsg arrives when the hand-over to plain Pi ends.
type loginDoneMsg struct {
	what string
	err  error
}

// handOverToPi runs plain `pi --no-session` on the whole terminal so the user
// can sign in or out with Pi's own /login or /logout, then restarts Pi on the
// same session to pick up the credentials. It only runs while Pi is idle.
func (m *Model) handOverToPi(what string) tea.Cmd {
	if m.working {
		return m.showToast("wait until Pi is idle, then run /" + what + " again")
	}
	if m.execPi != nil {
		return m.execPi([]string{"--no-session"}, what)
	}
	bin := m.piPath
	if bin == "" {
		var err error
		if bin, err = exec.LookPath("pi"); err != nil {
			return m.showToast("pi was not found on PATH")
		}
	}
	// bin is the pi binary creampi itself started (or found on PATH) and the only argument is fixed
	c := exec.Command(bin, "--no-session") // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	c.Env = os.Environ()
	return tea.ExecProcess(c, func(err error) tea.Msg { return loginDoneMsg{what: what, err: err} })
}

// loginDone restarts Pi on the same session after the hand-over.
func (m *Model) loginDone(msg loginDoneMsg) tea.Cmd {
	if strings.HasPrefix(msg.what, "mcp ") { // MCP sign-in needs no restart: the next turn uses the new credentials
		if msg.err != nil {
			return m.showToast(msg.what + " ended with an error: " + msg.err.Error())
		}
		return tea.Batch(m.showToast(msg.what+" finished: the next turn uses it"), m.loadMCP())
	}
	m.addPending("credentials changed", settingsApplyRestart)
	restart := m.applyStart() // restart anyway: the credentials may have changed
	if msg.err != nil {
		return tea.Batch(restart, m.showToast("/"+msg.what+": plain pi ended with an error ("+msg.err.Error()+"); restarting anyway"))
	}
	return restart
}

// usePlainPi explains that a command only exists in plain Pi and offers to copy
// the command that opens this session there.
func (m *Model) usePlainPi(name string) tea.Cmd {
	cmd := "pi"
	if f := m.openFile(); f != "" {
		cmd = "pi --session " + shellQuote(f)
	}
	m.picker = "plainpi"
	m.plainPiCmd = cmd
	m.OpenDialog(dialog.Frame{
		Title:   "/" + name + " needs plain pi",
		Items:   []dialog.Item{{Label: "Copy the command that opens this session"}, {Label: "Close"}},
		Preview: []string{"creampi does not have /" + name + ".", "Open this session in plain pi and run it there:", "  " + cmd},
		Help:    "enter choose · esc close",
	})
	return nil
}

func (m *Model) plainPiChoice() tea.Cmd {
	top := m.dialogs.Top()
	cmd := m.plainPiCmd
	if top == nil || top.Cursor != 0 {
		m.picker = ""
		m.closeDialog()
		return nil
	}
	m.picker = ""
	m.closeDialog()
	c := m.copier
	return func() tea.Msg { return copiedMsg{how: c.Copy(cmd), text: cmd} }
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n'\"\\$`!&;|<>()*?[]{}~#") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// SetPiPath tells the model which pi binary to hand the terminal to.
func (m *Model) SetPiPath(p string) { m.piPath = p }
