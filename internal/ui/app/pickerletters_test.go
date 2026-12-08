package app

import (
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// Letters reach every picker's own handler. A stray letter must do nothing, and each
// documented letter key must still work (task 3.5).

func TestOpenSpecPickerStrayLetterDoesNothingAndItsLetterTypesTheCommand(t *testing.T) {
	m := dlgModel(t, false, "add-auth")
	openDlg(t, m, "")
	pressRun(m, "z")
	if m.picker != "openspec" || m.ed.Value() != "" || m.dialogs.Len() != 1 {
		t.Fatalf("a stray letter acted: picker %q editor %q dialogs %d", m.picker, m.ed.Value(), m.dialogs.Len())
	}
	pressRun(m, "a")
	if m.ed.Value() != "/opsx-apply add-auth" || m.dialogs.Len() != 0 {
		t.Fatalf("a: editor %q dialogs %d", m.ed.Value(), m.dialogs.Len())
	}
}

func TestFleetPickerStrayLetterDoesNothingAndStopAsksBeforeActing(t *testing.T) {
	r := newFleetRig(t)
	r.open(t)
	r.moveTo(t, "a scout") // a running child of this session
	pressRun(r.m, "z")
	if r.m.picker != "fleet" || len(r.be.subCalls) != 0 {
		t.Fatalf("a stray letter acted: picker %q calls %v", r.m.picker, r.be.subCalls)
	}
	pressRun(r.m, "x")
	if r.m.picker != "fleetconfirm" {
		t.Fatalf("x should ask first: picker %q", r.m.picker)
	}
	for _, c := range r.be.subCalls {
		if strings.HasPrefix(c, "stop") {
			t.Fatalf("stopped without confirmation: %v", r.be.subCalls)
		}
	}
	pressRun(r.m, "esc")
	if r.m.picker != "fleet" {
		t.Fatalf("esc should go back to the list: %q", r.m.picker)
	}
}

func TestSettingsStrayLetterDoesNothingAndScopeKeyStillSwitchesScope(t *testing.T) {
	r := newSetRig(t, true, "", "")
	run(r.m, r.m.openSettings(setSession))
	pending := len(r.m.applying.pending)
	pressRun(r.m, "z")
	pressRun(r.m, "q")
	if r.m.picker != "settings" || len(r.m.applying.pending) != pending || r.m.dialogs.Len() != 1 || r.m.dialogs.Top().Filter != "" {
		t.Fatalf("a stray letter acted: picker %q pending %d dialogs %d filter %q", r.m.picker, len(r.m.applying.pending), r.m.dialogs.Len(), r.m.dialogs.Top().Filter)
	}
	pressRun(r.m, "s")
	if r.m.set.scope != settings.Project {
		t.Fatalf("s should switch the scope, it is %q", r.m.set.scope)
	}
}

func TestLensReportStrayLetterDoesNothingAndYCopies(t *testing.T) {
	m := newModel(&fakeBackend{})
	var copied []string
	m.copier = clipRecorder(&copied)
	m.lensReport = "diagnostics: all clear"
	m.picker = "lensreport"
	m.OpenDialog(dialog.Frame{Title: "pi-lens", Items: []dialog.Item{{Label: "diagnostics: all clear"}}, Help: "y copy"})
	pressRun(m, "z")
	if m.picker != "lensreport" || len(copied) != 0 || m.dialogs.Len() != 1 {
		t.Fatalf("a stray letter acted: picker %q copied %v", m.picker, copied)
	}
	pressRun(m, "y")
	if len(copied) != 1 || copied[0] != "diagnostics: all clear" {
		t.Fatalf("y should copy the report: %v", copied)
	}
}

func TestTreeStrayLetterDoesNothingAndFOnAReplySaysForkStartsFromAMessage(t *testing.T) {
	be := treeBackend()
	m := newModel(be)
	run(m, m.loadTree())
	if m.picker != "tree" {
		t.Fatalf("picker %q", m.picker)
	}
	moveTo(t, m, "a1") // an assistant reply
	calls := len(be.calls)
	pressRun(m, "z")
	if m.picker != "tree" || len(be.calls) != calls || len(be.forks) != 0 {
		t.Fatalf("a stray letter acted: picker %q calls %d→%d", m.picker, calls, len(be.calls))
	}
	pressRun(m, "f")
	if !strings.Contains(m.toast, "fork starts from a user message") || len(be.forks) != 0 {
		t.Fatalf("toast %q forks %v", m.toast, be.forks)
	}
}

func TestPackageLogStrayLetterAndXWithNothingRunningDoNothing(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.openPkgLog()
	if m.picker != "pkglog" {
		t.Fatalf("picker %q", m.picker)
	}
	pressRun(m, "z")
	pressRun(m, "x") // nothing is running: there is nothing to stop
	if m.picker != "pkglog" || m.dialogs.Len() != 1 {
		t.Fatalf("picker %q dialogs %d", m.picker, m.dialogs.Len())
	}
}
