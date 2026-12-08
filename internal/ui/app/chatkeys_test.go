package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/clip"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

func pressRun(m *Model, k string) {
	var msg tea.KeyPressMsg
	switch k {
	case "tab":
		msg = tea.KeyPressMsg{Code: tea.KeyTab}
	case "esc":
		msg = tea.KeyPressMsg{Code: tea.KeyEscape}
	case "enter":
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "space":
		msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "alt+d":
		msg = tea.KeyPressMsg{Code: 'd', Mod: tea.ModAlt}
	case "alt+delete":
		msg = tea.KeyPressMsg{Code: tea.KeyDelete, Mod: tea.ModAlt}
	case "ctrl+a":
		msg = tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl}
	case "ctrl+w", "ctrl+d", "ctrl+u", "ctrl+p", "ctrl+b", "ctrl+s":
		msg = tea.KeyPressMsg{Code: []rune(k)[5], Mod: tea.ModCtrl}
	case "ctrl+/":
		msg = tea.KeyPressMsg{Code: '/', Mod: tea.ModCtrl}
	case "pgdown":
		msg = tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "pgup":
		msg = tea.KeyPressMsg{Code: tea.KeyPgUp}
	default:
		msg = tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
	}
	_, cmd := m.Update(msg)
	run(m, cmd)
}

func chatWith(n int) *Model {
	m := newModel(&fakeBackend{})
	for i := 0; i < n; i++ {
		m.Update(ev("message_start", fmt.Sprintf(`{"message":{"role":"user","content":[{"type":"text","text":"message number %d"}]}}`, i)))
	}
	m.Render()
	return m
}

func TestTabKKThenYCopiesTheMessageTwoAboveTheNewest(t *testing.T) {
	m := chatWith(10)
	var copied []string
	m.copier = clip.Copier{
		LookPath: func(string) (string, error) { return "/bin/wl-copy", nil },
		Run:      func(_ string, _ []string, in string) error { copied = append(copied, in); return nil },
	}
	pressRun(m, "tab")
	if m.focus != keys.Chat {
		t.Fatal("tab should focus the chat")
	}
	if c, _ := m.list.Cursor(); c.Idx != 9 {
		t.Fatalf("entering the chat puts the cursor on the newest message, got %+v", c)
	}
	pressRun(m, "K") // the first line of the message above
	pressRun(m, "K")
	if c, _ := m.list.Cursor(); c.Idx != 7 {
		t.Fatalf("cursor %+v, want the message two above the newest", c)
	}
	if out := screen(m); !strings.Contains(out, "▌ ") && !strings.Contains(out, "┌ ") {
		t.Fatalf("the entry under the cursor is framed in the margin:\n%s", out)
	}
	if hl := hilite(m.Render()); !strings.Contains(hl, "⟦m⟧essage number 7") && !strings.Contains(hl, "⟦m⟧") {
		t.Fatalf("the cursor should be drawn on the message:\n%s", hl)
	}
	pressRun(m, "Y")
	if len(copied) != 1 || copied[0] != "message number 7" {
		t.Fatalf("copied %q", copied)
	}
	if !strings.Contains(m.toast, "copied 1 line") {
		t.Errorf("toast %q", m.toast)
	}
}

func TestCopyStripsColourAndDecoration(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(ev("tool_execution_start", `{"toolCallId":"c","toolName":"bash","args":{"command":"echo hi"}}`))
	m.Update(ev("tool_execution_end", `{"toolCallId":"c","toolName":"bash","result":{"content":[{"type":"text","text":"hi"}]},"isError":false,"durationMs":3}`))
	m.Render()
	var got string
	m.copier = clip.Copier{
		LookPath: func(string) (string, error) { return "/bin/wl-copy", nil },
		Run:      func(_ string, _ []string, in string) error { got = in; return nil },
	}
	pressRun(m, "tab")
	pressRun(m, "Y")
	if strings.Contains(got, "\x1b") || strings.ContainsAny(got, "✓×▎") || got != "$ echo hi\nhi" {
		t.Fatalf("copied text has decoration: %q", got)
	}
}

func TestCopyFallsBackToTheTerminalClipboard(t *testing.T) {
	m := chatWith(3)
	m.copier = clip.Copier{
		LookPath: func(string) (string, error) { return "", fmt.Errorf("none") },
		Run:      func(string, []string, string) error { t.Fatal("no tool should run"); return nil },
	}
	var osc string
	m.setClip = func(s string) tea.Cmd { osc = s; return nil }
	pressRun(m, "tab")
	pressRun(m, "Y")
	if osc != "message number 2" || !strings.Contains(m.toast, "copied") {
		t.Fatalf("osc=%q toast=%q", osc, m.toast)
	}
}

func TestCopyAlsoSendsTheTerminalClipboardWhenALocalToolWorked(t *testing.T) {
	// Over SSH wl-copy can succeed on the server's own desktop; the terminal must still get the text.
	m := chatWith(3)
	var tool string
	m.copier = clip.Copier{
		LookPath: func(string) (string, error) { return "/bin/wl-copy", nil },
		Run:      func(_ string, _ []string, in string) error { tool = in; return nil },
	}
	var osc string
	m.setClip = func(s string) tea.Cmd { osc = s; return nil }
	pressRun(m, "tab")
	pressRun(m, "Y")
	if tool != "message number 2" || osc != "message number 2" || m.toast != "copied 1 line" {
		t.Fatalf("tool=%q osc=%q toast=%q", tool, osc, m.toast)
	}
}

func TestCopyOnAMacUsesOnlyPbcopy(t *testing.T) {
	m := chatWith(3)
	m.copier = clip.Copier{
		GOOS:     "darwin",
		LookPath: func(string) (string, error) { return "/usr/bin/pbcopy", nil },
		Run:      func(string, []string, string) error { return nil },
	}
	m.setClip = func(string) tea.Cmd { t.Fatal("pbcopy worked; no terminal escape"); return nil }
	pressRun(m, "tab")
	pressRun(m, "Y")
}

func TestSpaceExpandsAndFoldsTheItemUnderTheCursorAndEnterOpensIt(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Update(ev("tool_execution_start", `{"toolCallId":"c","toolName":"bash","args":{"command":"seq"}}`))
	m.Update(ev("tool_execution_end", `{"toolCallId":"c","toolName":"bash","result":{"content":[{"type":"text","text":"1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n14\n15\n16"}]},"isError":false,"durationMs":3}`))
	m.Render()
	if !strings.Contains(screen(m), "… 6 more lines") {
		t.Fatalf("not collapsed:\n%s", screen(m))
	}
	pressRun(m, "tab")
	pressRun(m, "space")
	if out := screen(m); strings.Contains(out, "more lines") || !strings.Contains(out, "  16") {
		t.Fatalf("not expanded:\n%s", out)
	}
	pressRun(m, "space")
	if !strings.Contains(screen(m), "… 6 more lines") {
		t.Fatal("space should fold it again")
	}
	pressRun(m, "enter")
	if m.pp == nil {
		t.Fatal("enter opens the entry in its own window")
	}
	pressRun(m, "esc")
	if m.list.NewBelow() {
		t.Error("expanding is not new content")
	}
}

func TestViewScrollKeys(t *testing.T) {
	m := chatWith(60)
	pressRun(m, "tab")
	pressRun(m, "g")
	pressRun(m, "g")
	if !strings.Contains(screen(m), "message number 0") {
		t.Fatal("gg should go to the top")
	}
	pressRun(m, "G")
	if !strings.Contains(screen(m), "message number 59") || !m.list.Following() {
		t.Fatal("G should go to the bottom and follow")
	}
	pressRun(m, "ctrl+u")
	if m.list.Following() {
		t.Fatal("moving up must stop following")
	}
	pressRun(m, "ctrl+d")
	pressRun(m, "pgup")
	pressRun(m, "pgdown")
	pressRun(m, "k")
	pressRun(m, "j")
	// keys that moved are not bound any more
	for _, k := range []string{"d", "u", "f", "b", "e"} {
		before, _ := m.list.Cursor()
		pressRun(m, k)
		if after, _ := m.list.Cursor(); after != before && k != "b" {
			t.Errorf("%s moved the cursor: it is not a chat key now", k)
		}
	}
}

func TestEscPriority(t *testing.T) {
	m := chatWith(5)
	be := m.be.(*fakeBackend)
	m.Update(ev("agent_start", `{}`))
	pressRun(m, "tab")
	m.detailsOpen = true
	pressRun(m, "esc") // 3: details first
	if m.detailsOpen || m.focus != keys.Chat {
		t.Fatalf("details=%v focus=%v", m.detailsOpen, m.focus)
	}
	pressRun(m, "esc") // 4: leave chat focus
	if m.focus != keys.Editor || contains(be.types(), "abort") {
		t.Fatalf("focus=%v calls=%v", m.focus, be.types())
	}
	pressRun(m, "esc") // 5: abort the run
	if !contains(be.types(), "abort") {
		t.Fatalf("no abort: %v", be.types())
	}
	m.Update(ev("agent_settled", `{}`))
	n := len(be.types())
	pressRun(m, "esc") // 6: nothing
	if len(be.types()) != n {
		t.Fatal("esc with nothing to do must do nothing")
	}
}

func TestSidebarFocusRoundTrip(t *testing.T) {
	m := chatWith(3)
	pressRun(m, "tab")
	pressRun(m, "ctrl+w")
	pressRun(m, "l")
	if m.focus != keys.Sidebar {
		t.Fatalf("focus %v", m.focus)
	}
	pressRun(m, "h")
	if m.focus != keys.Chat {
		t.Fatalf("focus %v", m.focus)
	}
	pressRun(m, "ctrl+w")
	pressRun(m, "l")
	pressRun(m, "ctrl+w") // and ctrl+w h goes back, as ctrl+w l came
	pressRun(m, "h")
	if m.focus != keys.Chat {
		t.Fatalf("ctrl+w h should return to the chat, got %v", m.focus)
	}
	pressRun(m, "ctrl+w")
	pressRun(m, "l")
	pressRun(m, "esc")
	if m.focus != keys.Chat {
		t.Fatalf("esc from the sidebar should return to the chat, got %v", m.focus)
	}
	pressRun(m, "esc")
	if m.focus != keys.Editor {
		t.Fatalf("a second esc reaches the editor, got %v", m.focus)
	}
}

func TestQuestionMarkOnlyOpensHelpInChatFocus(t *testing.T) {
	m := chatWith(2)
	typeText(m, "?")
	if m.helpFull || m.ed.Value() != "?" {
		t.Fatal("? in the editor must type a question mark")
	}
	pressRun(m, "tab")
	pressRun(m, "?")
	if !m.helpFull {
		t.Fatal("? in chat focus opens help")
	}
}
