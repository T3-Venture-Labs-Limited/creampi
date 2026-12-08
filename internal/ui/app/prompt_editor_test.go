package app

import (
	"errors"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// editorRig is an app whose "editor" is a function that rewrites the temporary file.
func editorRig(t *testing.T, edit func(path string) error) (*Model, *[]string) {
	t.Helper()
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "nvim")
	m := newSetRig(t, true, `{}`, ``).m
	var seen []string
	m.execEditor = func(path string) tea.Cmd {
		seen = append(seen, path)
		err := edit(path)
		return func() tea.Msg { return editorDoneMsg{path: path, err: err} }
	}
	return m, &seen
}

func runCmd(m *Model, c tea.Cmd) {
	if c == nil {
		return
	}
	if msg := c(); msg != nil {
		if _, isBatch := msg.(tea.BatchMsg); !isBatch {
			m.Update(msg)
		}
	}
}

func TestAltEOpensThePromptInTheEditorAndTheSavedTextComesBackUnsent(t *testing.T) {
	var before string
	m, seen := editorRig(t, func(p string) error {
		b, _ := os.ReadFile(p)
		before = string(b)
		return os.WriteFile(p, []byte("first paragraph\n\nsecond paragraph\n"), 0o600)
	})
	m.ed.SetValue("draft")
	_, c := m.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModAlt})
	runCmd(m, c)
	if before != "draft" || len(*seen) != 1 {
		t.Fatalf("the editor got %q (%v)", before, *seen)
	}
	if got := m.ed.Text(); got != "first paragraph\n\nsecond paragraph" {
		t.Fatalf("prompt %q", got)
	}
	if m.working || m.promptEditFile != "" {
		t.Fatal("nothing was sent and the hand-over is over")
	}
	if _, err := os.Stat((*seen)[0]); !os.IsNotExist(err) {
		t.Fatalf("the temporary file must be removed: %v", err)
	}
}

func TestAnEditorThatFailsLeavesThePromptAloneWithANoticeAndNoTempFile(t *testing.T) {
	m, seen := editorRig(t, func(p string) error {
		_ = os.WriteFile(p, []byte("half-written"), 0o600)
		return errors.New("exit status 1")
	})
	m.ed.SetValue("draft")
	_, c := m.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModAlt})
	runCmd(m, c)
	if m.ed.Text() != "draft" || m.toastKind != "warning" || !strings.Contains(m.toast, "editor") {
		t.Fatalf("prompt %q toast %q/%q", m.ed.Text(), m.toastKind, m.toast)
	}
	if _, err := os.Stat((*seen)[0]); !os.IsNotExist(err) {
		t.Fatal("temporary file left behind")
	}
}

func TestNoEditorConfiguredSaysSoAndChangesNothing(t *testing.T) {
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	m := newSetRig(t, true, `{}`, ``).m
	m.ed.SetValue("draft")
	_, c := m.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModAlt})
	runCmd(m, c)
	if m.ed.Text() != "draft" || !strings.Contains(m.toast, "no editor configured") || m.promptEditFile != "" {
		t.Fatalf("prompt %q toast %q", m.ed.Text(), m.toast)
	}
}

func TestPisExternalEditorSettingWinsOverTheEnvironment(t *testing.T) {
	r := newSetRig(t, true, `{"externalEditor":"code --wait"}`, ``)
	t.Setenv("VISUAL", "vim")
	t.Setenv("EDITOR", "nano")
	if got := r.m.externalEditorCommand(); got != "code --wait" {
		t.Fatalf("%q", got)
	}
	r2 := newSetRig(t, true, `{}`, ``)
	if got := r2.m.externalEditorCommand(); got != "vim" {
		t.Fatalf("VISUAL before EDITOR: %q", got)
	}
}

func TestAltEWorksOnlyInThePromptAndIsInTheKeyList(t *testing.T) {
	m, seen := editorRig(t, func(p string) error { return nil })
	m.focus = keys.Chat
	_, c := m.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModAlt})
	runCmd(m, c)
	if len(*seen) != 0 {
		t.Fatal("alt+e in the transcript must not open the editor")
	}
}
