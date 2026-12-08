package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// headerModel is a conversation in the header layout (no sidebar) at w×h, with files to list.
func headerModel(w, h int) *Model {
	m := newModel(&fakeBackend{})
	m.files = []string{"a.go", "b.md", "c.txt"}
	m.sidebarShown = false
	m.Resize(w, h)
	inChat(m)
	m.Render()
	return m
}

func TestLFromTheChatOpensTheDetailsPanelInTheHeaderLayoutAndKeepsTheLayout(t *testing.T) {
	cfgFile := t.TempDir() + "/config.json"
	m := headerModel(160, 50)
	m.configFile = cfgFile
	m.Update(lensEv("pilens:diagnostics", lensTwo))
	pressRun(m, "tab")
	pressRun(m, "ctrl+w")
	pressRun(m, "l")
	if m.focus != keys.Sidebar || !m.detailsOpen || !m.detailsByFocus {
		t.Fatalf("focus %v detailsOpen %v byFocus %v", m.focus, m.detailsOpen, m.detailsByFocus)
	}
	if m.sidebarShown || !m.Layout().Sidebar.Empty() {
		t.Fatal("moving focus must not switch to the sidebar layout")
	}
	if got := config.Load(cfgFile); got.Compact {
		t.Fatal("the saved layout choice changed")
	}
	if m.sideSel != 0 {
		t.Fatalf("Changes, the first block, is highlighted: %d", m.sideSel)
	}
	if got := m.mode(); got.Name != "SIDE" {
		t.Fatalf("mode %v", got)
	}
	out := screen(m)
	if !strings.Contains(out, "▸ Changes") || strings.Contains(out, "▸ Diagnostics") {
		t.Fatalf("Changes is highlighted:\n%s", out)
	}
	pressRun(m, "j")
	if out := screen(m); !strings.Contains(out, "▸ Diagnostics") || strings.Contains(out, "▸ Changes") {
		t.Fatalf("j highlights Diagnostics:\n%s", out)
	}
	pressRun(m, "k")
	if out := screen(m); !strings.Contains(out, "▸ Changes") {
		t.Fatalf("k goes back:\n%s", out)
	}
}

func TestLeavingTheDetailsPanelClosesItOnlyWhenFocusOpenedIt(t *testing.T) {
	for _, leave := range []string{"h", "esc", "tab"} {
		m := headerModel(160, 50)
		pressRun(m, "tab")
		pressRun(m, "ctrl+w")
		pressRun(m, "l")
		pressRun(m, leave)
		if m.detailsOpen || m.detailsByFocus {
			t.Errorf("%s: the panel should close (open %v byFocus %v)", leave, m.detailsOpen, m.detailsByFocus)
		}
		want := keys.Chat
		if leave == "tab" {
			want = keys.Editor
		}
		if m.focus != want {
			t.Errorf("%s: focus %v, want %v", leave, m.focus, want)
		}
	}
	// opened by ctrl+d from the prompt: leaving with h keeps it open
	m := headerModel(160, 50)
	pressRun(m, "ctrl+d")
	if !m.detailsOpen || m.detailsByFocus {
		t.Fatal("ctrl+d is the user's own toggle")
	}
	pressRun(m, "tab")
	pressRun(m, "ctrl+w")
	pressRun(m, "l")
	pressRun(m, "h")
	if !m.detailsOpen {
		t.Fatal("a panel the user opened with ctrl+d stays open when focus leaves it")
	}
}

func TestTheHeaderAndThePanelCountOpenShellSessionsBeforeTheHint(t *testing.T) {
	m, ss := listModel(t)
	m.sidebarShown = false
	m.Resize(140, 45)
	inChat(m)
	m.Render()
	first := strings.Split(ansi.Strip(m.Render()), "\n")[0]
	if !strings.Contains(first, "2 shells") || strings.Index(first, "2 shells") > strings.Index(first, "ctrl+d open") {
		t.Fatalf("the header counts the open shell sessions before the hint (%d open): %q", len(ss), first)
	}
	pressRun(m, "ctrl+d")
	first = strings.Split(ansi.Strip(m.Render()), "\n")[0]
	if !strings.Contains(first, "2 shells") || !strings.HasSuffix(strings.TrimRight(first, " "), "ctrl+d close") {
		t.Fatalf("the panel's upper band ends with the count and the hint to close: %q", first)
	}
}

func TestCtrlBStillChangesTheLayoutAndClosesAFocusOpenedPanel(t *testing.T) {
	m := headerModel(160, 50)
	m.configFile = t.TempDir() + "/config.json"
	pressRun(m, "tab")
	pressRun(m, "ctrl+w")
	pressRun(m, "l")
	run(m, m.toggleLayout())
	if !m.sidebarShown || m.detailsOpen || m.detailsByFocus {
		t.Fatalf("shown %v open %v byFocus %v", m.sidebarShown, m.detailsOpen, m.detailsByFocus)
	}
}

func TestLOnTheStartScreenOpensNothingAndSaysWhy(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.sidebarShown = false
	m.Resize(140, 40)
	m.Render()
	pressRun(m, "tab")
	pressRun(m, "ctrl+w")
	pressRun(m, "l")
	if m.detailsOpen || m.focus != keys.Chat || !strings.Contains(m.toast, "start screen") {
		t.Fatalf("open %v focus %v toast %q", m.detailsOpen, m.focus, m.toast)
	}
}

func TestInTheWideLayoutLStillGoesToTheSidebar(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.files = []string{"a.go"}
	m.Resize(160, 50)
	inChat(m)
	m.Render()
	pressRun(m, "tab")
	pressRun(m, "ctrl+w")
	pressRun(m, "l")
	if m.focus != keys.Sidebar || m.detailsOpen || m.detailsByFocus {
		t.Fatalf("focus %v open %v", m.focus, m.detailsOpen)
	}
}
