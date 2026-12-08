package app

import (
	"flag"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

var _ = flag.Bool

func renderAt(w, h int, setup func(*Model)) []byte {
	m := New()
	m.Resize(w, h)
	if setup != nil {
		setup(m)
	}
	return []byte(ansi.Strip(m.Render()))
}

func TestGoldenLayouts(t *testing.T) {
	for _, s := range [][2]int{{60, 15}, {100, 40}, {120, 30}, {160, 50}, {200, 60}, {50, 12}} {
		t.Run(fmt.Sprintf("%dx%d", s[0], s[1]), func(t *testing.T) {
			golden.RequireEqual(t, renderAt(s[0], s[1], nil))
		})
	}
}

func TestGoldenDetailsOpenAndSidebarHidden(t *testing.T) {
	t.Run("compact-details", func(t *testing.T) {
		golden.RequireEqual(t, renderAt(100, 40, func(m *Model) { m.ToggleDetails() }))
	})
	t.Run("wide-sidebar-hidden", func(t *testing.T) {
		golden.RequireEqual(t, renderAt(160, 50, func(m *Model) { m.toggleLayout() }))
	})
}

func TestEveryRenderIsExactlyScreenSized(t *testing.T) {
	for _, s := range [][2]int{{60, 15}, {100, 40}, {120, 30}, {160, 50}, {200, 60}, {50, 12}, {61, 16}} {
		out := renderAt(s[0], s[1], nil)
		lines := strings.Split(string(out), "\n")
		if len(lines) != s[1] {
			t.Errorf("%v: %d rows", s, len(lines))
		}
		for i, ln := range lines {
			if w := ansi.StringWidth(ln); w > s[0] {
				t.Errorf("%v: row %d is %d wide (max screen width)", s, i, w)
				break
			}
		}
	}
}

func TestResizeSwitchesLayoutWithoutRestart(t *testing.T) {
	m := New()
	m.Resize(160, 50)
	if l := m.Layout(); l.Mode.String() != "wide" || l.Sidebar.Empty() {
		t.Error("wide layout wrong")
	}
	m.Resize(100, 40)
	if l := m.Layout(); l.Mode.String() != "compact" || l.Header.Empty() || !l.Sidebar.Empty() {
		t.Error("compact layout wrong after resize")
	}
	m.Resize(39, 20) // one column under the minimum
	if got := ansi.Strip(m.Render()); !strings.Contains(got, "terminal too small") || !strings.Contains(got, "need at least 40×10") {
		t.Error("too-small message missing")
	}
	m.Resize(60, 9) // one row under it
	if got := ansi.Strip(m.Render()); !strings.Contains(got, "terminal too small") {
		t.Error("too-small message missing for a short window")
	}
	m.Resize(160, 50)
	if l := m.Layout(); l.Mode.String() != "wide" {
		t.Error("did not recover after enlarging")
	}
}

func press(m *Model, k string) {
	switch k {
	case "tab":
		m.Update(keyPress("tab"))
	default:
		m.Update(keyPress(k))
	}
}

func TestGoldenModeLinePerFocusAndState(t *testing.T) {
	last := func(m *Model) []byte {
		lines := strings.Split(ansi.Strip(m.Render()), "\n")
		return []byte(strings.TrimRight(lines[len(lines)-1], " ") + "\n")
	}
	mk := func() *Model { m := New(); m.Resize(160, 50); return m }
	t.Run("editor", func(t *testing.T) { golden.RequireEqual(t, last(mk())) })
	t.Run("chat", func(t *testing.T) {
		m := mk()
		press(m, "tab")
		golden.RequireEqual(t, last(m))
	})
	t.Run("working", func(t *testing.T) {
		m := mk()
		m.SetWorking(true)
		golden.RequireEqual(t, last(m))
	})
	t.Run("key-overlay-open", func(t *testing.T) {
		m := mk()
		press(m, "f1")
		golden.RequireEqual(t, last(m))
	})
}

func TestKeyOverlayGoldensForThePromptTheChatAndTheSidebar(t *testing.T) {
	mk := func() *Model { m := New(); m.Resize(120, 40); m.list.Append(chat.NewUser("u", "hi")); return m }
	for name, setup := range map[string]func(*Model){
		"insert": func(m *Model) {},
		"normal": func(m *Model) { press(m, "tab") },
		"visual": func(m *Model) { press(m, "tab"); press(m, "v") },
		"side":   func(m *Model) { m.setFocus(keys.Sidebar) },
	} {
		t.Run(name, func(t *testing.T) {
			m := mk()
			setup(m)
			press(m, "ctrl+/")
			if !m.helpFull {
				t.Fatal("the overlay did not open")
			}
			out := ansi.Strip(m.Render())
			if want := strings.ToUpper(name); !strings.Contains(out, want) {
				t.Fatalf("the overlay should be titled %s:\n%s", want, out)
			}
			if !strings.Contains(out, "everywhere") || !strings.Contains(out, "ctrl+/") {
				t.Fatalf("the shared keys are missing:\n%s", out)
			}
			if name == "insert" && strings.Contains(out, "h j k l") {
				t.Fatalf("the prompt does not move with h j k l:\n%s", out)
			}
			if name == "normal" && (!strings.Contains(out, "h j k l") || !strings.Contains(out, "zR/zM")) {
				t.Fatalf("the chat moves with h j k l and folds with zR/zM:\n%s", out)
			}
			golden.RequireEqual(t, []byte(out))
			press(m, "esc")
			if m.helpFull {
				t.Fatal("esc did not close the overlay")
			}
		})
	}
}

func TestQuestionMarkOpensHelpOnlyInChatFocus(t *testing.T) {
	m := New()
	m.Resize(160, 50)
	press(m, "?")
	if m.helpFull {
		t.Error("? in the editor must not open help (prompts can start with ?)")
	}
	press(m, "tab")
	press(m, "?")
	if !m.helpFull {
		t.Error("? in chat focus should open help")
	}
}

func TestTabAndEscFocusMovement(t *testing.T) {
	m := New()
	m.Resize(100, 40)
	press(m, "tab")
	if m.focus.String() != "chat" {
		t.Fatal("tab should focus chat")
	}
	press(m, "esc")
	if m.focus.String() != "editor" {
		t.Fatal("esc should return to the editor")
	}
	press(m, "ctrl+d")
	press(m, "esc")
	if m.detailsOpen {
		t.Error("esc should close the details panel first")
	}
}
