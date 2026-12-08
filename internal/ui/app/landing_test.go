package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

func landingModel(w, h int) *Model {
	m := newModel(factsBackend())
	m.SetCwd("/home/u/creampi")
	m.branch = "main"
	m.skills = []string{"ponytail", "diagnose-crash"}
	m.landMCP = []string{"github", "linear"}
	m.rebuilding = false // the history has been read
	m.Resize(w, h)
	run(m, m.loadFacts())
	return m
}

func TestLandingScreenShowsFolderModelAndWhatIsLoaded(t *testing.T) {
	m := landingModel(150, 44)
	out := ansi.Strip(screen(m))
	for _, want := range []string{"creampi", "v" + Version, "/home/u/creampi", "⎇ main", "Fake One", "◇ high", "Skills (1)", "ponytail", "MCP servers (2)", "github", "Extensions (", "ctrl+s", "resume a session", "F2", "settings"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
	golden.RequireEqual(t, []byte(maskPathLines(ansi.Strip(screen(m)))))
}

func TestLandingScreenIsSmallerOnANarrowTerminalAndStillShowsFolderAndModel(t *testing.T) {
	m := landingModel(80, 30)
	out := ansi.Strip(screen(m))
	for _, want := range []string{"/home/u/creampi", "Fake One", "MCP servers"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "Skills (") {
		t.Errorf("narrow terminals show two columns, not three:\n%s", out)
	}
}

func TestLandingScreenGivesWayToTheChat(t *testing.T) {
	m := landingModel(150, 44)
	if !strings.Contains(ansi.Strip(screen(m)), "resume a session") {
		t.Fatal("setup: the landing screen should be showing")
	}
	m.list.Append(chat.NewUser("u1", "the first message"))
	out := ansi.Strip(screen(m))
	if strings.Contains(out, "resume a session") || !strings.Contains(out, "the first message") {
		t.Fatalf("the chat should have replaced the landing screen:\n%s", out)
	}
}

func TestLandingScreenDoesNotFlashWhileAHistoryLoadsOrATurnRuns(t *testing.T) {
	m := landingModel(150, 44)
	m.rebuilding = true // a resumed session is being read
	if strings.Contains(ansi.Strip(screen(m)), "resume a session") {
		t.Fatal("shown while the history loads")
	}
	m.rebuilding, m.working = false, true
	if strings.Contains(ansi.Strip(screen(m)), "resume a session") {
		t.Fatal("shown while a turn runs")
	}
}

func TestEveryLandingQuickActionKeyDoesSomething(t *testing.T) {
	for _, a := range landingActions {
		key := a[0]
		if strings.HasPrefix(key, "/") {
			continue // a slash command, listed in the completion
		}
		m := landingModel(150, 44)
		m.agentDir = t.TempDir() // ctrl+s needs a profile to list
		var msg tea.KeyPressMsg
		switch key {
		case "ctrl+s":
			msg = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
		case "ctrl+p":
			msg = tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}
		case "F2":
			msg = tea.KeyPressMsg{Code: tea.KeyF2}
		case "ctrl+/":
			msg = tea.KeyPressMsg{Code: '/', Mod: tea.ModCtrl}
		default:
			t.Fatalf("the landing screen lists %q, which this test does not know", key)
		}
		_, cmd := m.Update(msg)
		run(m, cmd)
		if m.dialogs.Top() == nil && !m.helpFull && !m.palette {
			t.Errorf("%s (%s) opened nothing", key, a[1])
		}
	}
}

// ---- no sidebar and no header on the start screen ------

func countOf(s, sub string) int { return strings.Count(s, sub) }

func TestStartScreenHasNoSidebarAndSaysFolderAndModelOnce(t *testing.T) {
	m := landingModel(140, 40)
	out := ansi.Strip(screen(m))
	if countOf(out, "/home/u/creampi") != 1 || countOf(out, "Fake One") != 1 {
		t.Fatalf("folder %d times, model %d times:\n%s", countOf(out, "/home/u/creampi"), countOf(out, "Fake One"), out)
	}
	if strings.Contains(out, "folder\n") || strings.Contains(out, "model\n") {
		t.Fatalf("the sidebar is showing on the start screen:\n%s", out)
	}
	if strings.Contains(strings.Split(out, "\n")[0], "ctrl+d") {
		t.Fatalf("the header is showing on the start screen:\n%s", out)
	}
	if l := m.Layout(); !l.Sidebar.Empty() || !l.Header.Empty() {
		t.Fatalf("layout: sidebar %v header %v", l.Sidebar, l.Header)
	}
}

func TestSidebarComesBackWithTheFirstMessageWithoutChangingTheChosenLayout(t *testing.T) {
	m := landingModel(140, 40)
	if m.layoutName() != "sidebar" {
		t.Fatalf("setup: %s", m.layoutName())
	}
	m.list.Append(chat.NewUser("u1", "the first message"))
	out := ansi.Strip(screen(m))
	if m.layoutName() != "sidebar" || m.Layout().Sidebar.Empty() || !strings.Contains(out, "the first message") {
		t.Fatalf("the sidebar should be back:\n%s", out)
	}
}

func TestChosenHeaderLayoutAlsoHidesTheHeaderOnTheStartScreen(t *testing.T) {
	m := landingModel(140, 40)
	m.sidebarShown = false // the user chose the header layout
	if !m.Layout().Header.Empty() {
		t.Fatal("no header on the start screen")
	}
	m.list.Append(chat.NewUser("u1", "hi"))
	if m.Layout().Header.Empty() {
		t.Fatal("the header returns with the first message")
	}
}

func TestStartScreenKeepsTheComposerAtTheBottomAndIsTypedInAtOnce(t *testing.T) {
	m := landingModel(100, 30)
	l := m.Layout()
	if l.Editor.Empty() || l.Chat.Min.Y != 0 {
		t.Fatalf("layout %+v", l)
	}
	typeText(m, "hello")
	if m.ed.Value() != "hello" {
		t.Fatalf("typed %q", m.ed.Value())
	}
}

func TestCtrlDOnTheStartScreenOpensNothing(t *testing.T) {
	m := landingModel(140, 40)
	m.sidebarShown = false
	m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if m.detailsOpen || m.toast == "" {
		t.Fatalf("details %v toast %q", m.detailsOpen, m.toast)
	}
}
