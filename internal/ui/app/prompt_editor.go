package app

import (
	"errors"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// The prompt in an external editor: Pi's own TUI offers the same for
// long prompts. The editor is the one Pi's `externalEditor` setting names, else $VISUAL, else
// $EDITOR; it gets the terminal, and whatever it saves comes back into the prompt unsent.

// externalEditorCommand is the editor command line to use, or "" when none is configured.
func (m *Model) externalEditorCommand() string {
	if v := settings.Load(m.agentDir, m.cwd).Get("externalEditor"); v.Found {
		if s := strings.TrimSpace(v.String()); s != "" {
			return s
		}
	}
	for _, name := range []string{"VISUAL", "EDITOR"} {
		if s := strings.TrimSpace(os.Getenv(name)); s != "" {
			return s
		}
	}
	return ""
}

func (m *Model) editPromptExternally() tea.Cmd {
	if m.promptEditFile != "" {
		return nil // already open
	}
	ed := m.externalEditorCommand()
	if ed == "" && m.execEditor == nil {
		return m.showToastKind("no editor configured: set Pi's External editor in Settings, or $VISUAL / $EDITOR", "warning")
	}
	f, err := os.CreateTemp("", "creampi-prompt-*.md") // 0600, in $TMPDIR
	if err != nil {
		return m.showToastKind("prompt editor: "+err.Error(), "warning")
	}
	_, werr := f.WriteString(m.ed.Text())
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(f.Name())
		return m.showToastKind("prompt editor: "+werr.Error(), "warning")
	}
	m.promptEditFile = f.Name()
	if m.execEditor != nil {
		return m.execEditor(f.Name())
	}
	return editorCmd(ed, f.Name())
}

// promptEdited puts the saved text back in the prompt. The temporary file always goes.
func (m *Model) promptEdited(msg editorDoneMsg) tea.Cmd {
	path := m.promptEditFile
	m.promptEditFile = ""
	b, rerr := os.ReadFile(path)
	_ = os.Remove(path)
	if msg.err != nil {
		var exit interface{ ExitCode() int }
		text := "the editor failed: " + msg.err.Error()
		if errors.As(msg.err, &exit) {
			text = "the editor exited with an error: the prompt is unchanged"
		}
		return m.showToastKind(text, "warning")
	}
	if rerr != nil {
		return m.showToastKind("prompt editor: "+rerr.Error()+" · the prompt is unchanged", "warning")
	}
	text := strings.TrimRight(string(b), "\r\n") // editors end a file with a newline
	if text != m.ed.Text() {
		m.ed.SetValue(text)
	}
	return nil
}
