package app

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pane"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/secrets"
)

// Opening the secrets file: in tmux a pane to the right of creampi's, focused, running the
// editor; otherwise the terminal goes to the editor and comes back when it exits. Either way what the
// user saved is read again and sent to Pi.

// secretsWatchEvery is how often the editor pane and the file are checked.
const secretsWatchEvery = 2 * time.Second

// secretsWatch follows an editor pane we opened until it is gone.
type secretsWatch struct{ pane string }

type secretsWatchMsg struct {
	touched, gone bool
}

type secretsReloadedMsg struct {
	n        int
	changed  bool
	applied  bool
	repaired bool
	warns    []secrets.Warning
	err      error
}

// secretsEditor is the editor command line: Pi's setting, $VISUAL, $EDITOR, else the first of nvim, vim, vi found.
func (m *Model) secretsEditor() string {
	if ed := m.externalEditorCommand(); ed != "" {
		return ed
	}
	for _, name := range []string{"nvim", "vim", "vi"} {
		if _, err := m.lookPath(name); err == nil {
			return name
		}
	}
	return ""
}

func (m *Model) lookPath(name string) (string, error) {
	if m.sec.lookPath != nil {
		return m.sec.lookPath(name)
	}
	return exec.LookPath(name)
}

// editorArgv is the editor's command line opened on path. The vi family gets -n and -i NONE so no swap,
// undo or viminfo copy of the secrets is left in the user's home.
func editorArgv(ed, path string) []string {
	parts := strings.Fields(ed)
	if len(parts) == 0 {
		return nil
	}
	switch filepath.Base(parts[0]) {
	case "vi", "vim", "nvim", "view", "gvim":
		parts = append([]string{parts[0], "-n", "-i", "NONE"}, parts[1:]...)
	}
	return append(parts, path)
}

// openSecretsFile is "Secrets: open file".
func (m *Model) openSecretsFile() tea.Cmd {
	v := m.sec.vault
	if v == nil {
		return m.showToast("secrets are not available in this session")
	}
	m.closeSecretsDialog()
	if _, err := secrets.Ensure(v.Path); err != nil {
		return m.showToastKind("secrets file: "+err.Error(), "warning")
	}
	ed := m.secretsEditor()
	if ed == "" {
		return m.showToastKind("no editor: set Pi's External editor, $VISUAL or $EDITOR, or install nvim, vim or vi", "warning")
	}
	argv := editorArgv(ed, v.Path)
	bin, err := m.lookPath(argv[0])
	if err != nil {
		return m.showToastKind(fmt.Sprintf("editor %q not found", argv[0]), "warning")
	}
	argv[0] = bin
	if pane := m.splitInTmux(argv, filepath.Dir(v.Path)); pane != "" {
		m.sec.watch = &secretsWatch{pane: pane}
		return tea.Batch(m.showToast("secrets file open in the pane to the right · saved changes are applied"), m.secretsTick())
	}
	if m.execEditor != nil {
		return m.execEditor(v.Path)
	}
	// The user's own configured editor, opened on the one secrets file: running it is the feature.
	c := exec.Command(argv[0], argv[1:]...) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	return tea.ExecProcess(c, func(err error) tea.Msg { return editorDoneMsg{path: v.Path, err: err} })
}

func (m *Model) closeSecretsDialog() {
	if m.picker == "secrets" {
		m.picker = ""
		m.closeDialog()
	}
}

// paneTmux is tmux as this model reaches it: the real one, or the test hooks.
func (m *Model) paneTmux() pane.Tmux { return pane.Tmux{Getenv: m.sec.getenv, Run: m.sec.tmuxRun} }

// splitInTmux opens the editor in a new pane to the right and returns its id, or "" when this is not
// tmux or tmux refused (the caller then hands the terminal to the editor instead).
func (m *Model) splitInTmux(argv []string, dir string) string {
	tm := m.paneTmux()
	here, ok := tm.Here()
	if !ok {
		return ""
	}
	id, err := tm.Split(here, pane.Right, dir, argv)
	if err != nil {
		return ""
	}
	return id
}

func (m *Model) tmux(args ...string) (string, error) { return m.paneTmux().RunArgs(args...) }

// secretsTick checks the editor pane and the file's modification time every couple of seconds while the pane lives.
func (m *Model) secretsTick() tea.Cmd {
	w, v := m.sec.watch, m.sec.vault
	if w == nil || v == nil {
		return nil
	}
	return tea.Tick(secretsWatchEvery, func(time.Time) tea.Msg {
		_, err := m.tmux("display-message", "-p", "-t", w.pane, "#{pane_id}")
		return secretsWatchMsg{touched: v.Touched(), gone: err != nil}
	})
}

func (m *Model) secretsWatched(msg secretsWatchMsg) tea.Cmd {
	if m.sec.watch == nil {
		return nil
	}
	var cmds []tea.Cmd
	if msg.touched || msg.gone {
		cmds = append(cmds, m.reloadSecrets())
	}
	if msg.gone {
		m.sec.watch = nil
	} else {
		cmds = append(cmds, m.secretsTick())
	}
	return tea.Batch(cmds...)
}

// reloadSecrets reads the file again, repairs a looser mode, and sends the set to Pi; off the UI goroutine.
func (m *Model) reloadSecrets() tea.Cmd {
	v, sy := m.sec.vault, m.sec.sync
	if v == nil {
		return nil
	}
	return func() tea.Msg {
		repaired, _ := secrets.Ensure(v.Path)
		changed, warns, err := v.Reload()
		if err != nil {
			return secretsReloadedMsg{err: err}
		}
		out := secretsReloadedMsg{n: len(v.Set()), changed: changed, warns: warns, repaired: repaired}
		if sy != nil && changed {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			out.applied = sy.Sync(ctx) == nil
		}
		return out
	}
}

func (m *Model) secretsReloaded(msg secretsReloadedMsg) tea.Cmd {
	if msg.err != nil {
		return m.showToastKind("secrets file: "+msg.err.Error(), "warning")
	}
	for _, w := range msg.warns {
		m.AddNotice("warning", "secrets file, "+w.String())
	}
	var cmds []tea.Cmd
	if msg.repaired {
		cmds = append(cmds, m.showToastKind("the secrets file was readable by others: made private again", "warning"))
	}
	if msg.changed {
		text := fmt.Sprintf("secrets reloaded: %d variables", msg.n)
		if !msg.applied {
			text += " · they apply after the session restarts"
		}
		cmds = append(cmds, m.showToast(text))
	}
	return tea.Batch(cmds...)
}
