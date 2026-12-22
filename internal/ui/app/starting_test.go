package app

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

// booting is a window whose Pi has not started yet, with the backend it will get.
func booting(resuming bool) (*Model, *fakeBackend) {
	be := &fakeBackend{}
	be.respond = func(cmd map[string]any) (rpc.Response, error) {
		return rpc.Response{Success: true, Data: json.RawMessage(`{"messages":[],"commands":[]}`)}, nil
	}
	m := newModel(be)
	m.be = nil
	m.SetStarting(resuming, func(tea.Msg) {})
	return m, be
}

func sentPrompts(be *fakeBackend) []string {
	var out []string
	for _, c := range be.calls {
		if c["type"] == "prompt" {
			out = append(out, c["message"].(string))
		}
	}
	return out
}

func TestTheWindowIsThereBeforePiAndAPromptSentEarlyGoesOut(t *testing.T) {
	m, be := booting(false)
	for _, w := range []struct{ w, h int }{{120, 40}, {60, 20}, {40, 10}} {
		m.Resize(w.w, w.h)
		if out := screen(m); strings.Count(out, "\n") != w.h-1 {
			t.Fatalf("%v: %d rows", w, strings.Count(out, "\n")+1)
		}
	}
	m.Resize(120, 40)
	if out := screen(m); !strings.Contains(out, "starting Pi…") || !strings.Contains(out, "you can type already") {
		t.Fatalf("%s", out)
	}
	typeText(m, "hello")
	m.Update(tea.KeyPressMsg{Code: tea.KeyF2}) // needs Pi: nothing happens, and nothing breaks
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	m.Update(ev("extension_ui_request", `{"method":"notify","notifyType":"warning","message":"from an extension"}`)) // waits
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(be.calls) != 0 || !strings.Contains(screen(m), "hello") {
		t.Fatalf("nothing can go out yet: %v\n%s", be.calls, screen(m))
	}
	_, cmd := m.Update(StartedMsg{Backend: be, Cwd: "/w"})
	run(m, cmd)
	if got := sentPrompts(be); len(got) != 1 || got[0] != "hello" {
		t.Fatalf("sent: %v", got)
	}
	if m.ed.Value() != "" || m.cwd != "/w" || strings.Contains(screen(m), "starting Pi") {
		t.Fatalf("after the start: %q %q\n%s", m.ed.Value(), m.cwd, screen(m))
	}
	found := false
	for _, n := range m.ntf.list {
		found = found || strings.Contains(n.text, "from an extension")
	}
	if !found {
		t.Fatal("a message that came early was lost")
	}
}

func TestEscTakesAnEarlyPromptBackAndTextStaysWhenPiArrives(t *testing.T) {
	m, be := booting(true)
	if out := screen(m); !strings.Contains(out, "Opening the session…") || strings.Contains(out, "starting Pi…") {
		t.Fatalf("a session being opened is not a start screen:\n%s", out)
	}
	typeText(m, "draft")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	_, cmd := m.Update(StartedMsg{Backend: be})
	run(m, cmd)
	if got := sentPrompts(be); len(got) != 0 || m.ed.Value() != "draft" {
		t.Fatalf("sent %v, prompt %q", got, m.ed.Value())
	}
}

func TestLeavingWhilePiStarts(t *testing.T) {
	m, _ := booting(false)
	typeText(m, "x")
	if _, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); m.quitting || m.ed.Value() != "" {
		t.Fatalf("the first ctrl+c clears the prompt: %v", cmd)
	}
	m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if !m.quitting {
		t.Fatal("ctrl+c leaves at once")
	}
	m, _ = booting(false)
	m.Update(StartFailedMsg{})
	if !m.quitting {
		t.Fatal("a failed start closes the window")
	}
}
