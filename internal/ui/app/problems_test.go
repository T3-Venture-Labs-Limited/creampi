package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

func problemRowsText(m *Model) []string {
	var out []string
	for _, r := range m.problemRows("") {
		out = append(out, r.label)
	}
	return out
}

func TestProblemsListsFiveErrorsFirstThenTenWarnings(t *testing.T) {
	m := panelModel(120, 40, 3)
	m.detailsOpen = false
	run(m, m.openProblems())
	if m.picker != "problems" {
		t.Fatalf("picker %q", m.picker)
	}
	rows := problemRowsText(m)
	if len(rows) != 15 {
		t.Fatalf("%d rows, want 15: %q", len(rows), rows)
	}
	for i, r := range rows {
		if want := i < 5; strings.HasPrefix(r, "✗ ") != want || strings.HasPrefix(r, "! ") == want {
			t.Errorf("row %d should be an %s: %q", i, map[bool]string{true: "error", false: "warning"}[want], r)
		}
	}
	out := screen(m)
	for _, want := range []string{"Problems", "✗ auth/session.go:1  boom 0", "! auth/session.go:10  careful 0", "enter put @file:line in the prompt"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing:\n%s", want, out)
		}
	}
	if m.mode().Name != "PROBLEMS" {
		t.Errorf("mode %q", m.mode().Name)
	}
}

func TestProblemsListsAnExtensionThatFailedToLoadFirst(t *testing.T) {
	m := lensModel()
	m.exts = []pi.Extension{{Name: "pi-memory"}, {Name: "healthy"}}
	m.Update(ev("extension_error", `{"extensionPath":"/x/pi-memory/index.ts","event":"session_start","error":"boom\nsecond line"}`))
	m.Update(lensEv("pilens:diagnostics", `{"files":[{"path":"/work/a.go","diagnostics":[{"severity":"error","message":"undefined: x","line":4}]}]}`))
	rows := problemRowsText(m)
	if len(rows) != 2 || !strings.HasPrefix(rows[0], "✗ pi-memory  failed to load: boom second line") || !strings.HasPrefix(rows[1], "✗ a.go:4  undefined: x") {
		t.Fatalf("%q", rows)
	}
	for _, r := range rows {
		if strings.Contains(r, "healthy") {
			t.Errorf("an extension that loaded is not a problem: %q", r)
		}
	}
}

func TestProblemsSearchNarrowsTheRows(t *testing.T) {
	m := panelModel(120, 40, 3)
	m.detailsOpen = false
	run(m, m.openProblems())
	pressRun(m, "/")
	for _, c := range "careful 3" {
		pressRun(m, string(c))
	}
	rows := m.problemRows(m.dialogs.Top().Filter)
	if len(rows) != 1 || !strings.Contains(rows[0].label, "careful 3") {
		t.Fatalf("%+v", rows)
	}
	if out := screen(m); strings.Contains(out, "careful 4") || !strings.Contains(out, "careful 3") {
		t.Errorf("the window shows only the match:\n%s", out)
	}
}

func TestEnterOnAProblemPutsItInThePromptAndGivesThePromptTheKeyboard(t *testing.T) {
	m := lensModel()
	m.Update(lensEv("pilens:diagnostics", `{"files":[{"path":"/work/auth/session.go","diagnostics":[{"severity":"error","message":"nil deref","line":42}]}]}`))
	typeText(m, "fix")
	m.setFocus(keys.Chat)
	run(m, m.openProblems())
	pressRun(m, "enter")
	if m.picker == "problems" || m.dialogs.Len() != 0 {
		t.Fatal("the window should close")
	}
	if got := m.ed.Value(); got != "fix @auth/session.go:42 " {
		t.Errorf("prompt %q", got)
	}
	if m.focus != keys.Editor {
		t.Errorf("focus %v", m.focus)
	}
}

func TestProblemsWithoutPiLensSaysWhereDiagnosticsComeFromAndOpensNothing(t *testing.T) {
	m := lensModel()
	run(m, m.openProblems())
	if m.picker == "problems" || m.dialogs.Len() != 0 {
		t.Fatal("no window without a source")
	}
	if !strings.Contains(m.toast, "pi-lens") {
		t.Errorf("toast %q", m.toast)
	}
}

func TestProblemsWithPiLensAndNothingWrongSaysSo(t *testing.T) {
	m := lensModel()
	m.Update(lensEv("pilens:diagnostics", `{"files":[]}`))
	run(m, m.openProblems())
	if m.picker != "problems" || !strings.Contains(screen(m), "no problems") {
		t.Fatalf("picker %q:\n%s", m.picker, screen(m))
	}
	pressRun(m, "enter") // nothing to choose: nothing happens
	if m.picker != "problems" {
		t.Errorf("picker %q", m.picker)
	}
}

func TestProblemsIsACommandAndAPaletteEntry(t *testing.T) {
	m := panelModel(120, 40, 3)
	m.detailsOpen = false
	submitLine(m, "/problems")
	if m.picker != "problems" {
		t.Fatalf("picker %q", m.picker)
	}
}

func TestProblemsFitsA40By10Terminal(t *testing.T) {
	m := panelModel(120, 40, 3)
	m.detailsOpen = false
	run(m, m.openProblems())
	m.Resize(40, 10)
	rows := strings.Split(m.Render(), "\n")
	if len(rows) != 10 {
		t.Fatalf("%d rows", len(rows))
	}
	for i, r := range rows {
		if w := ansi.StringWidth(r); w > 40 {
			t.Errorf("row %d is %d wide", i, w)
		}
	}
	out := screen(m)
	if !strings.Contains(out, "esc close") {
		t.Errorf("the way out shows:\n%s", out)
	}
	golden.RequireEqual(t, []byte(out))
}
