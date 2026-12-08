package shellview

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/shell"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

func styles() *theme.Styles {
	s := theme.Build(theme.Charm())
	return &s
}

func session(t *testing.T, script string) *shell.Session {
	t.Helper()
	m := shell.New(shell.Options{Grace: 300 * time.Millisecond})
	t.Cleanup(m.Shutdown)
	s, err := m.Start(shell.Spec{Command: script, Name: "demo", Reason: "watching a script", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	end := time.Now().Add(6 * time.Second)
	for !cond() {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func shows(v *View, sub string) func() bool {
	return func() bool { return strings.Contains(ansi.Strip(v.Render(styles())), sub) }
}

func key(code rune, mod tea.KeyMod, text string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code, Mod: mod, Text: text}
}

func TestScreenIsDrawnWithTitleStateCursorAndHelp(t *testing.T) {
	s := session(t, `printf '\033[2J\033[1;1Hscripted screen\033[3;5Hrow three\033[4;1H> '; sleep 30`)
	v := New(s, 80, 12)
	defer v.Close()
	waitFor(t, "the screen", shows(v, "row three"))
	out := ansi.Strip(v.Render(styles()))
	lines := strings.Split(out, "\n")
	if len(lines) != 12 {
		t.Fatalf("the panel must be exactly 12 rows, got %d", len(lines))
	}
	if !strings.Contains(lines[0], "demo") || !strings.Contains(lines[0], "watching a script") || !strings.Contains(lines[0], "running") {
		t.Fatalf("title: %q", lines[0])
	}
	if !strings.Contains(lines[len(lines)-1], "ctrl+]") || !strings.Contains(lines[len(lines)-1], "detach") {
		t.Fatalf("help: %q", lines[len(lines)-1])
	}
	for i, l := range lines {
		if ansi.StringWidth(l) > 80 {
			t.Fatalf("row %d is wider than the panel: %d", i, ansi.StringWidth(l))
		}
	}
	// the cursor is drawn as a reversed cell
	if raw := v.Render(styles()); !strings.Contains(raw, "\x1b[7m") && !strings.Contains(raw, ";7m") {
		t.Fatalf("no reversed cursor cell in %q", raw)
	}
	// the session was sized to the panel minus title and help line
	if i := s.Info(); i.Cols != 80 || i.Rows != 10 {
		t.Fatalf("session size %dx%d", i.Cols, i.Rows)
	}
}

func TestScriptedScreenGolden(t *testing.T) {
	s := session(t, `printf '\033[2J\033[1;1H\033[1mTask list\033[0m\033[3;1H [x] write tests\033[4;1H [ ] ship it\033[6;1H\033[32mall good\033[0m\033[8;1H$ '; sleep 30`)
	v := New(s, 44, 10)
	defer v.Close()
	waitFor(t, "the screen", shows(v, "$"))
	time.Sleep(100 * time.Millisecond)
	golden.RequireEqual(t, []byte(ansi.Strip(v.Render(styles()))))
}

func TestTypedKeysReachTheProgramIncludingEscAndNotTheDetachKey(t *testing.T) {
	s := session(t, "cat -t")
	v := New(s, 60, 12)
	defer v.Close()
	time.Sleep(200 * time.Millisecond)
	for _, ch := range "ls" {
		v.Key(key(ch, 0, string(ch)))
	}
	v.Key(key(tea.KeyEnter, 0, ""))
	v.Key(key(tea.KeyEscape, 0, ""))
	v.Key(key(tea.KeyUp, 0, ""))
	v.Key(key('x', tea.ModAlt, "x"))
	v.Key(key(tea.KeyTab, 0, ""))
	v.Key(key(tea.KeyEnter, 0, ""))
	waitFor(t, "all keys echoed", shows(v, "^[x^I"))
	out := ansi.Strip(v.Render(styles()))
	for _, want := range []string{"ls", "^[", "^[[A", "^[x", "^I"} {
		if !strings.Contains(out, want) {
			t.Errorf("the program never got %q:\n%s", want, out)
		}
	}
	if act := v.Key(key(']', tea.ModCtrl, "")); act != Detach {
		t.Fatal("ctrl+] must detach")
	}
	time.Sleep(150 * time.Millisecond)
	if strings.Contains(s.Output(shell.Query{}).Text, "^]") {
		t.Fatal("the detach key reached the program")
	}
	if s.State() == shell.Exited {
		t.Fatal("detaching must leave the session running")
	}
}

func TestApplicationCursorKeysFollowTheProgramsMode(t *testing.T) {
	s := session(t, `printf '\033[?1h'; cat -v`)
	v := New(s, 60, 12)
	defer v.Close()
	waitFor(t, "app cursor mode", func() bool { return s.Mode(ansi.ModeCursorKeys) })
	time.Sleep(100 * time.Millisecond)
	v.Key(key(tea.KeyUp, 0, ""))
	v.Key(key(tea.KeyEnter, 0, ""))
	waitFor(t, "SS3 up", shows(v, "^[OA"))
}

func TestPasteIsBracketedOnlyWhenTheProgramAskedForIt(t *testing.T) {
	plain := session(t, "cat -v")
	asks := session(t, `printf '\033[?2004h'; cat -v`)
	vp, va := New(plain, 60, 12), New(asks, 60, 12)
	defer vp.Close()
	defer va.Close()
	time.Sleep(250 * time.Millisecond)
	vp.Paste("one\n")
	va.Paste("two\n")
	waitFor(t, "plain paste", shows(vp, "one"))
	waitFor(t, "bracketed paste", shows(va, "^[[200~two"))
	if strings.Contains(ansi.Strip(vp.Render(styles())), "200~") {
		t.Fatal("paste was bracketed for a program that did not ask")
	}
}

func TestResizeResizesTheSessionAndRedrawsToTheNewSize(t *testing.T) {
	s := session(t, `sleep 0.3; stty size; trap 'stty size' WINCH; while true; do sleep 0.2; done`)
	v := New(s, 60, 12)
	defer v.Close()
	waitFor(t, "first size", shows(v, "10 60"))
	v.Resize(80, 20)
	waitFor(t, "new size", shows(v, "18 80"))
	lines := strings.Split(ansi.Strip(v.Render(styles())), "\n")
	if len(lines) != 20 {
		t.Fatalf("%d rows", len(lines))
	}
}

func TestExitedSessionShowsItsStateAndEscClosesTheView(t *testing.T) {
	s := session(t, "echo final words; exit 5")
	v := New(s, 60, 10)
	defer v.Close()
	waitFor(t, "exit", func() bool { return s.State() == shell.Exited })
	out := ansi.Strip(v.Render(styles()))
	if !strings.Contains(out, "final words") || !strings.Contains(out, "exited (5)") || !strings.Contains(out, "esc") {
		t.Fatalf("%s", out)
	}
	if v.Key(key('a', 0, "a")) != None {
		t.Fatal("typing into an exited session does nothing")
	}
	if v.Key(key(tea.KeyEscape, 0, "")) != Detach {
		t.Fatal("esc closes the view once the program has exited")
	}
}

func TestKeyBytes(t *testing.T) {
	s := session(t, "sleep 5")
	cases := []struct {
		k    tea.KeyPressMsg
		want string
	}{
		{key('a', 0, "a"), "a"}, {key('é', 0, "é"), "é"}, {key('A', tea.ModShift, "A"), "A"},
		{key('x', tea.ModAlt, "x"), "\x1bx"}, {key('c', tea.ModCtrl, ""), "\x03"},
		{key(tea.KeyEnter, 0, ""), "\r"}, {key(tea.KeyBackspace, 0, ""), "\x7f"}, {key(tea.KeySpace, 0, " "), " "},
		{key(tea.KeyUp, tea.ModCtrl, ""), "\x1b[1;5A"}, {key(tea.KeyF5, 0, ""), "\x1b[15~"}, {key(tea.KeyTab, tea.ModShift, ""), "\x1b[Z"},
	}
	for _, c := range cases {
		if got := string(KeyBytes(c.k, s)); got != c.want {
			t.Errorf("%q: got %q want %q", c.k.String(), got, c.want)
		}
	}
}
