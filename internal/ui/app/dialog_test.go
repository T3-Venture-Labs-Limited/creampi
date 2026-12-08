package app

import (
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

func TestDialogStackRestoresFocusAndDraft(t *testing.T) {
	m := newModel(&fakeBackend{})
	typeText(m, "half written")
	m.OpenDialog(dialog.Frame{Title: "Commands", Items: []dialog.Item{{Label: "Compact"}}})
	m.OpenDialog(dialog.Frame{Title: "Models", Items: []dialog.Item{{Label: "fake-1"}}})
	if !strings.Contains(screen(m), "Models") || strings.Contains(m.ed.Value(), "lost") {
		t.Fatalf("top dialog not shown")
	}
	// typing while a dialog is open must not change the saved draft
	pressRun(m, "x")
	pressRun(m, "esc")
	if m.dialogs.Top() == nil || m.dialogs.Top().Title != "Commands" {
		t.Fatal("esc should return to the palette")
	}
	if !strings.Contains(screen(m), "Commands") || strings.Contains(screen(m), "Models") {
		t.Fatalf("palette not restored:\n%s", screen(m))
	}
	pressRun(m, "esc")
	if m.dialogs.Len() != 0 || m.focus != keys.Editor || m.ed.Value() != "half written" {
		t.Fatalf("focus=%v draft=%q open=%d", m.focus, m.ed.Value(), m.dialogs.Len())
	}
}
