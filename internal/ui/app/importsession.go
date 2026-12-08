package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

// /import <path> opens a session file from outside Pi's folders. The
// file is checked, copied into this folder's session directory, and opened through the same
// Switch every other session change uses, so the runner's tracked session and the lock move
// together. The original is never written to.

type importDoneMsg struct {
	path, from string
	copied     bool
	err        error
}

func (m *Model) importSession(args string) tea.Cmd {
	arg := strings.TrimSpace(args)
	if n := len(arg); n >= 2 && (arg[0] == '"' && arg[n-1] == '"' || arg[0] == '\'' && arg[n-1] == '\'') {
		arg = arg[1 : n-1]
	}
	if m.working {
		return m.showToast("wait until Pi is idle, then run /import again")
	}
	if arg == "" { // from the commands dialog, or typed without a path
		return m.piAskText("Import a session file (path to a .jsonl)", "", func(text string) tea.Cmd {
			if strings.TrimSpace(text) == "" {
				return nil
			}
			return m.importSession(text)
		})
	}
	if m.be == nil {
		return nil
	}
	if arg == "~" || strings.HasPrefix(arg, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			arg = filepath.Join(h, strings.TrimPrefix(arg, "~"))
		}
	}
	if !filepath.IsAbs(arg) {
		arg = filepath.Join(m.cwd, arg)
	}
	be, dir := m.be, pi.SessionDir(pi.SessionDirOpts{AgentDir: m.agentDir, Cwd: m.cwd, Env: os.Environ()})
	return func() tea.Msg {
		path, copied, err := pi.ImportSession(arg, dir)
		if err == nil {
			err = be.Switch(context.Background(), path)
		}
		return importDoneMsg{path: path, from: arg, copied: copied, err: err}
	}
}

func (m *Model) importDone(msg importDoneMsg) tea.Cmd {
	if msg.err != nil {
		return m.showToastKind("import: "+msg.err.Error()+" · nothing changed", "warning")
	}
	note := "imported " + filepath.Base(msg.from)
	if !msg.copied && msg.path != msg.from {
		note = "opened the copy you imported earlier"
	}
	return tea.Batch(m.afterSessionChange("import", nil, ""), m.showToast(note))
}

func init() {
	localCommands["import"] = func(m *Model, args string) tea.Cmd { return m.importSession(args) }
}
