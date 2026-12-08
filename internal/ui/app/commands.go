package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// localCommand is a command creampi runs itself. These shadow Pi commands of
// the same name (core design D3), including extension commands.
type localCommand func(m *Model, args string) tea.Cmd

// localCommands is the registry. Tasks add to it: the Settings tabs, /reload,
// /login and the hints for commands that only work in plain Pi.
var localCommands = map[string]localCommand{
	"quit": func(m *Model, _ string) tea.Cmd { m.ed.Clear(); return m.quit() },
	"exit": func(m *Model, _ string) tea.Cmd { m.ed.Clear(); return m.quit() },

	"settings":     func(m *Model, _ string) tea.Cmd { return m.openSettings(setSession) },
	"agents":       func(m *Model, _ string) tea.Cmd { m.ed.Clear(); return m.openSettings(setAgents) },
	"secrets":      func(m *Model, _ string) tea.Cmd { m.ed.Clear(); return m.openSecrets() },
	"secrets-file": func(m *Model, _ string) tea.Cmd { m.ed.Clear(); return m.openSecretsFile() },
	"spawn": func(m *Model, args string) tea.Cmd {
		if strings.TrimSpace(args) == "" {
			return m.askSpawn()
		}
		return m.spawnShell(args)
	},
	"btw":      func(m *Model, args string) tea.Cmd { return m.openBtw(args) },
	"attach":   func(m *Model, args string) tea.Cmd { return m.attachShell(args) },
	"dismiss":  func(m *Model, args string) tea.Cmd { return m.dismissShell(args) },
	"takeover": func(m *Model, args string) tea.Cmd { return m.takeoverShell(args) },
	"reload": func(m *Model, _ string) tea.Cmd {
		m.ed.Clear()
		return m.applyStart()
	},
}

func init() {
	// every slash name in the commands table runs the same action as its row does, so what
	// the dialog can do can be typed too (/sessions, /new, /model, ...). A command that
	// already has its own function above keeps it.
	for _, c := range commandTable() {
		for _, name := range c.slashes {
			if _, ok := localCommands[name]; ok || c.action == "local" {
				continue
			}
			action, label := c.action, c.label
			localCommands[name] = func(m *Model, _ string) tea.Cmd { return m.runAction(action, "", label) }
		}
	}
	// two of them take their text on the line: /name <text> and /compact <text> act at
	// once, without the dialog that asks for it
	localCommands["name"] = func(m *Model, args string) tea.Cmd {
		if args = strings.TrimSpace(args); args != "" {
			return m.doRename(args)
		}
		return m.runAction("rename", "", "Rename")
	}
	localCommands["compact"] = func(m *Model, args string) tea.Cmd {
		if args = strings.TrimSpace(args); args != "" {
			return m.runCompact(args)
		}
		return m.runAction("compact", "", "Compact session")
	}
}

// isLocalCommand reports whether /name is handled by creampi.
func isLocalCommand(name string) bool {
	_, ok := localCommands[strings.TrimSpace(name)]
	return ok
}

// runLocal runs a local command and clears the editor line it came from.
func (m *Model) runLocal(name, args string) (tea.Cmd, bool) {
	fn, ok := localCommands[name]
	if !ok {
		return nil, false
	}
	m.ed.Clear()
	return fn(m, args), true
}
