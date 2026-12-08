package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

func lensEv(name, payload string) BridgeEvent {
	b, _ := json.Marshal(map[string]any{"name": name, "seq": 1, "payload": json.RawMessage(payload)})
	return BridgeEvent{Topic: "lens", Data: b}
}

const lensTwo = `{"files":[
 {"path":"/work/internal/rpc/frame.go","diagnostics":[{"severity":"error","message":"undefined: x","line":42,"tool":"gopls"},{"severity":"warning","message":"unused","line":3}]},
 {"path":"/work/cmd/main.go","diagnostics":[{"severity":"warning","message":"w","line":10}]}]}`

func lensModel() *Model {
	m := newModel(&fakeBackend{})
	m.Resize(140, 50)
	m.cwd = "/work"
	return m
}

func TestDiagnosticsSectionGolden(t *testing.T) {
	m := lensModel()
	m.Update(lensEv("pilens:diagnostics", lensTwo))
	golden.RequireEqual(t, []byte(sideText(m)))
}

func TestDiagnosticsSectionAbsentWhenPiLensIsNotLoaded(t *testing.T) {
	m := lensModel()
	if strings.Contains(sideText(m), "Diagnostics") {
		t.Fatal("section shown without pi-lens")
	}
	m.Update(lensEv("pilens:diagnostics", `{"files":[]}`)) // pi-lens speaks: loaded, clean
	if s := sideText(m); !strings.Contains(s, "Diagnostics") || !strings.Contains(s, "no problems") {
		t.Fatalf("\n%s", s)
	}
}

func TestDiagnosticsSectionAppearsFromTheLspStatusAlone(t *testing.T) {
	m := lensModel()
	m.Update(ev("extension_ui_request", `{"id":"s","method":"setStatus","statusKey":"pi-lens-lsp","statusText":"LSP ready"}`))
	if !strings.Contains(sideText(m), "Diagnostics") {
		t.Fatalf("\n%s", sideText(m))
	}
}

func TestErrorToCleanRemovesTheFileFromTheSidebar(t *testing.T) {
	m := lensModel()
	m.Update(lensEv("pilens:diagnostics", lensTwo))
	m.Update(lensEv("pilens:diagnostics", `{"files":[{"path":"/work/internal/rpc/frame.go","diagnostics":[]}]}`))
	s := sideText(m)
	if strings.Contains(s, "frame.go") || !strings.Contains(s, "cmd/main.go") {
		t.Fatalf("\n%s", s)
	}
}

func TestTouchedShowsAPendingMark(t *testing.T) {
	m := lensModel()
	m.Update(lensEv("pilens:diagnostics", lensTwo))
	m.Update(lensEv("pilens:files:touched", `{"paths":["/work/cmd/main.go"],"reason":"format"}`))
	if s := sideText(m); !strings.Contains(s, "1W …") {
		t.Fatalf("\n%s", s)
	}
}

func TestSessionAndFolderSwitchesClearDiagnostics(t *testing.T) {
	m := lensModel()
	m.Update(lensEv("pilens:diagnostics", lensTwo))
	m.Update(switchedMsg{})
	if m.lens.Any() {
		t.Fatal("a session switch kept diagnostics")
	}
	m.Update(lensEv("pilens:diagnostics", lensTwo))
	_ = m.afterSessionChange("move", nil, "")
	if m.lens.Any() {
		t.Fatal("a session action kept diagnostics")
	}
	m.Update(lensEv("pilens:diagnostics", lensTwo))
	be := &cwdBackend{fakeBackend: &fakeBackend{}, cwd: "/elsewhere"}
	m.be = be
	m.applyFacts(factsMsg{})
	if m.lens.Any() || m.cwd != "/elsewhere" {
		t.Fatalf("a folder change kept diagnostics (cwd %q)", m.cwd)
	}
}

type cwdBackend struct {
	*fakeBackend
	cwd string
}

func (c *cwdBackend) Cwd() string { return c.cwd }

func TestEnterOnADiagnosticInsertsAtPathAndLine(t *testing.T) {
	m := lensModel()
	m.Update(lensEv("pilens:diagnostics", lensTwo))
	typeText(m, "fix") // a draft in the editor
	m.setFocus(keys.Sidebar)
	flat := sidebar.Flat(m.sideData())
	idx := -1
	for i, e := range flat {
		if strings.HasPrefix(e.Ref, "lens:/work/internal/rpc/frame.go") {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatalf("no entry: %+v", flat)
	}
	m.sideSel = idx
	pressRun(m, "enter")
	if got := m.ed.Value(); got != "fix @internal/rpc/frame.go:42 " {
		t.Fatalf("editor %q", got)
	}
	if m.focus != keys.Editor {
		t.Fatalf("focus %v", m.focus)
	}
}

func TestManyFilesAreCapped(t *testing.T) {
	m := lensModel()
	var files []string
	for i := 0; i < 20; i++ {
		files = append(files, `{"path":"/work/f`+string(rune('a'+i))+`.go","diagnostics":[{"severity":"warning","line":1}]}`)
	}
	m.Update(lensEv("pilens:diagnostics", `{"files":[`+strings.Join(files, ",")+`]}`))
	if s := sideText(m); !strings.Contains(s, "+15 more") || !strings.Contains(s, "20 warnings") {
		t.Fatalf("\n%s", s)
	}
}

func TestLensEventsWithOtherTopicsAreIgnored(t *testing.T) {
	m := lensModel()
	m.Update(BridgeEvent{Topic: "hello", Data: json.RawMessage(`{}`)})
	m.Update(BridgeEvent{Topic: "lens", Data: json.RawMessage(`garbage`)})
	if m.lens.Seen {
		t.Fatal("garbage marked pi-lens as seen")
	}
}

// ---- LSP status (task 4.3) ----

func TestLspStatusIsShownWithoutColourCodes(t *testing.T) {
	m := lensModel()
	coloured := "\x1b[38;2;80;200;120mLSP Active: gopls, typescript\x1b[39m \u00b7 \x1b[31mLSP Failed: pyright\x1b[0m"
	b, _ := json.Marshal(map[string]any{"id": "s", "method": "setStatus", "statusKey": "pi-lens-lsp", "statusText": coloured})
	m.Update(ev("extension_ui_request", string(b)))
	out := screen(m)
	if !strings.Contains(out, "LSP Active: gopls, typescript · LSP Failed: pyright") {
		t.Fatalf("status line:\n%s", out)
	}
	if strings.Contains(m.Render(), "38;2;80;200;120") || strings.Contains(m.Render(), "\x1b[31mLSP Failed") {
		t.Fatal("the extension's colour codes reached the screen")
	}
}

func TestCleanStatusMakesEntriesAlikeAndHandlesBlank(t *testing.T) {
	if got := cleanStatus("other", "\x1b[1mbold  text\x1b[0m"); got != "bold text" {
		t.Fatalf("%q", got)
	}
	if cleanStatus("pi-lens-lsp", "\x1b[2m   \x1b[0m") != "" {
		t.Fatal("blank status should vanish")
	}
	if got := cleanStatus("pi-lens-lsp", "LSP  \u2713"); got != "LSP \u2713" {
		t.Fatalf("%q", got)
	}
}

func TestLspStatusClearsWhenPiLensHidesIt(t *testing.T) {
	m := lensModel()
	m.Update(ev("extension_ui_request", `{"id":"s","method":"setStatus","statusKey":"pi-lens-lsp","statusText":"LSP Inactive"}`))
	if !strings.Contains(screen(m), "LSP Inactive") {
		t.Fatal("not shown")
	}
	m.Update(ev("extension_ui_request", `{"id":"s","method":"setStatus","statusKey":"pi-lens-lsp"}`))
	if strings.Contains(screen(m), "LSP Inactive") {
		t.Fatal("not cleared")
	}
}

// ---- lens dialog (task 4.4) ----

func notifyEv(text string) PiEvent {
	b, _ := json.Marshal(map[string]any{"id": "n", "method": "notify", "message": text, "notifyType": "info"})
	return ev("extension_ui_request", string(b))
}

func lensDlgModel() *Model {
	m := lensModel()
	m.commands = append(m.commands,
		pi.Command{Name: "lens-health", Source: "extension"},
		pi.Command{Name: "lens-map", Source: "extension"})
	m.after = func(_ time.Duration, f func() tea.Msg) tea.Cmd { return func() tea.Msg { return f() } }
	return m
}

func TestLensDialogListsOnlyCommandsPiHas(t *testing.T) {
	m := lensDlgModel()
	run(m, m.openLens())
	out := screen(m)
	if !strings.Contains(out, "Health") || !strings.Contains(out, "Map") || strings.Contains(out, "Performance") {
		t.Fatalf("\n%s", out)
	}
	m2 := lensModel()
	run(m2, m2.openLens())
	if m2.dialogs.Len() != 0 || !strings.Contains(m2.toast, "not available") {
		t.Fatalf("toast %q", m2.toast)
	}
}

func TestLensNotifiesBetweenSendAndAnswerLandInTheReportNotAsToasts(t *testing.T) {
	m := lensDlgModel()
	run(m, m.openLens())
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter}) // run Health
	if m.picker != "lensrun" || m.lensCap == nil {
		t.Fatalf("picker %q", m.picker)
	}
	// Pi's notifications arrive before the command's answer
	m.Update(notifyEv("\x1b[32mpi-lens health\x1b[0m\ntools: 12 ok"))
	m.Update(notifyEv("LSP: gopls ready"))
	if m.toast != "" {
		t.Fatalf("a captured notify became a toast: %q", m.toast)
	}
	msg := cmd() // the prompt answer
	_, cmd = m.Update(msg)
	if m.picker != "lensrun" {
		t.Fatal("the report must wait for late notifies")
	}
	// a notify that overtakes the answer on its way in is still captured
	m.Update(notifyEv("late line"))
	_, _ = m.Update(cmd())
	if m.picker != "lensreport" {
		t.Fatalf("picker %q\n%s", m.picker, screen(m))
	}
	out := screen(m)
	for _, want := range []string{"pi-lens health", "tools: 12 ok", "LSP: gopls ready", "late line"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(m.Render(), "\x1b[32mpi-lens health") {
		t.Fatal("colour codes from the extension reached the screen")
	}
	// the capture is over: a later notify is an ordinary toast
	m.Update(notifyEv("unrelated later"))
	if !hasNotice(m, "unrelated later") {
		t.Fatalf("a notify outside a capture is kept in the chat: %v", kept(m))
	}
}

func TestLensReportScrollsAndCopies(t *testing.T) {
	m := lensDlgModel()
	run(m, m.openLens())
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	var long []string
	for i := 0; i < 30; i++ {
		long = append(long, fmt.Sprintf("line %02d", i))
	}
	m.Update(notifyEv(strings.Join(long, "\n")))
	_, cmd = m.Update(cmd())
	m.Update(cmd())
	if strings.Contains(screen(m), "line 29") {
		t.Fatal("the whole report fits in 8 rows?")
	}
	for i := 0; i < 29; i++ {
		m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if !strings.Contains(screen(m), "line 29") {
		t.Fatalf("scrolling did not reach the end:\n%s", screen(m))
	}
	if !strings.Contains(m.lensReport, "line 17") {
		t.Fatal("the report text is kept whole for copying")
	}
}

func TestEscDuringALensRunStopsCapturing(t *testing.T) {
	m := lensDlgModel()
	run(m, m.openLens())
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	pressRun(m, "esc")
	if m.lensCap != nil || m.dialogs.Len() != 0 {
		t.Fatalf("cap %v dialogs %d", m.lensCap, m.dialogs.Len())
	}
	m.Update(notifyEv("after cancel"))
	if !hasNotice(m, "after cancel") {
		t.Fatalf("a notify after the capture ended is kept in the chat: %v", kept(m))
	}
	m.Update(cmd()) // the answer arrives late: nothing opens
	if m.dialogs.Len() != 0 {
		t.Fatal("a cancelled run reopened a dialog")
	}
}

func TestLensCommandErrorIsAToast(t *testing.T) {
	m := lensDlgModel()
	m.be = &fakeBackend{switchErr: nil, respond: func(map[string]any) (rpc.Response, error) { return rpc.Response{}, errors.New("pi is busy") }}
	run(m, m.openLens())
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m.Update(cmd())
	if m.lensCap != nil || m.dialogs.Len() != 0 || !strings.Contains(m.toast, "pi is busy") {
		t.Fatalf("cap %v dialogs %d toast %q", m.lensCap, m.dialogs.Len(), m.toast)
	}
}
