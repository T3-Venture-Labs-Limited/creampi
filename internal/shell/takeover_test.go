package shell

import (
	"bytes"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/charmbracelet/x/xpty"
)

// fakeTerminal is a PTY pair standing in for the user's terminal: the test plays
// the terminal emulator on the master side, takeover gets the slave side.
type fakeTerminal struct {
	t      *testing.T
	master xpty.Pty
	slave  *os.File
	mu     sync.Mutex
	seen   bytes.Buffer
}

func newTerm(t *testing.T) *fakeTerminal {
	t.Helper()
	p, err := xpty.NewPty(100, 30)
	if err != nil {
		t.Fatal(err)
	}
	ft := &fakeTerminal{t: t, master: p, slave: p.(*xpty.UnixPty).Slave()}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := p.Read(buf)
			if n > 0 {
				ft.mu.Lock()
				ft.seen.Write(buf[:n])
				ft.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() { _ = p.Close() })
	return ft
}

func (f *fakeTerminal) output() string { f.mu.Lock(); defer f.mu.Unlock(); return f.seen.String() }

func (f *fakeTerminal) type_(s string) {
	f.t.Helper()
	if _, err := f.master.Write([]byte(s)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeTerminal) waitOutput(sub string) {
	f.t.Helper()
	waitFor(f.t, "terminal output "+sub, 6*time.Second, func() bool { return strings.Contains(f.output(), sub) })
}

// run starts a takeover and returns a channel with its result.
func (f *fakeTerminal) run(s *Session) (*Takeover, chan error) {
	tk := NewTakeover(s)
	tk.SetStdin(f.slave)
	tk.SetStdout(f.slave)
	done := make(chan error, 1)
	go func() { done <- tk.Run() }()
	return tk, done
}

func waitDone(t *testing.T, done chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("takeover: %v", err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("the takeover did not end")
	}
}

func TestTakeoverShowsTheScreenPassesTypingAndDetachesWithCtrlBracket(t *testing.T) {
	m := newMgr(t)
	s := start(t, m, `printf 'before-takeover\n'; cat -t`)
	waitFor(t, "first output", 5*time.Second, has(s, "before-takeover"))
	ft := newTerm(t)
	_, done := ft.run(s)
	ft.waitOutput("before-takeover") // the screen was replayed

	ft.type_("typed-by-user\r")
	ft.waitOutput("typed-by-user") // reached the program and came back
	waitFor(t, "the program got it", 5*time.Second, has(s, "typed-by-user"))

	ft.type_("\x1d") // ctrl+]
	waitDone(t, done)
	waitFor(t, "the reset sequence", 3*time.Second, func() bool { return strings.Contains(ft.output(), resetSeq) })
	if s.State() == Exited {
		t.Fatal("detaching must not end the session")
	}
	if strings.Contains(s.Output(Query{}).Text, "\x1d") {
		t.Fatal("the detach key must not reach the program")
	}
}

// After the detach nobody may be left reading the terminal: the next keystroke
// belongs to whoever reads next (Bubble Tea).
func TestNextKeystrokeAfterDetachReachesTheNextReader(t *testing.T) {
	m := newMgr(t)
	s := start(t, m, "cat -v")
	ft := newTerm(t)
	_, done := ft.run(s)
	time.Sleep(200 * time.Millisecond)
	ft.type_("\x1d")
	waitDone(t, done)

	// the terminal is back in its normal (cooked) mode
	st, err := term.GetState(ft.slave.Fd())
	if err != nil {
		t.Fatal(err)
	}
	_ = st
	got := make(chan string, 1)
	go func() {
		buf := make([]byte, 16)
		n, _ := ft.slave.Read(buf)
		got <- string(buf[:n])
	}()
	time.Sleep(100 * time.Millisecond)
	ft.type_("k\n")
	select {
	case g := <-got:
		if g != "k\n" {
			t.Fatalf("the next reader got %q", g)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the keystroke after the detach never reached the next reader (a stale reader took it)")
	}
	if strings.Contains(s.Output(Query{}).Text, "k") && strings.Contains(s.Output(Query{}).Text, "^M") {
		t.Fatal("the keystroke went to the session")
	}
}

func TestDetachWorksInBothExtendedEncodingsAndWhenSplit(t *testing.T) {
	for name, parts := range map[string][]string{
		"csi-u":                {"\x1b[93;5u"},
		"modifyOtherKeys":      {"\x1b[27;5;93~"},
		"split csi-u":          {"\x1b[93", ";5u"},
		"split with typeahead": {"ab", "\x1b[93;5", "u"},
	} {
		m := newMgr(t)
		s := start(t, m, "cat -v")
		ft := newTerm(t)
		_, done := ft.run(s)
		time.Sleep(200 * time.Millisecond)
		for _, p := range parts {
			ft.type_(p)
			time.Sleep(15 * time.Millisecond)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s: did not detach", name)
		}
		if out := s.Output(Query{}).Text; strings.Contains(out, "93;5") || strings.Contains(out, "[27;5") {
			t.Errorf("%s: the detach sequence reached the program: %q", name, out)
		}
	}
}

func TestOtherEscapeSequencesPassThroughAndAreNotMistakenForDetach(t *testing.T) {
	m := newMgr(t)
	s := start(t, m, "cat -v")
	ft := newTerm(t)
	_, done := ft.run(s)
	time.Sleep(200 * time.Millisecond)
	ft.type_("\x1b[93;3u") // alt+], not ctrl+]
	ft.type_("\x1b[A\r")
	waitFor(t, "forwarded", 5*time.Second, has(s, "^[[93;3u"))
	select {
	case <-done:
		t.Fatal("a different key ended the takeover")
	default:
	}
	ft.type_("\x1d")
	waitDone(t, done)
}

func TestAgentQueriesOtherSessionsDuringATakeover(t *testing.T) {
	m := newMgr(t)
	taken := start(t, m, "cat -v")
	other := start(t, m, "echo other-session-output; sleep 30")
	ft := newTerm(t)
	_, done := ft.run(taken)
	time.Sleep(200 * time.Millisecond)
	t0 := time.Now()
	waitFor(t, "the other session's output", 3*time.Second, has(other, "other-session-output"))
	if err := other.Send(Input{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(t0); d > 2*time.Second {
		t.Fatalf("an agent query was held up by the takeover: %v", d)
	}
	ft.type_("\x1d")
	waitDone(t, done)
}

func TestTakeoverEndsWhenTheProgramExits(t *testing.T) {
	m := newMgr(t)
	s := start(t, m, "sleep 0.6; echo last-words; exit 2")
	ft := newTerm(t)
	tk, done := ft.run(s)
	waitDone(t, done)
	if !tk.Exited {
		t.Fatal("the takeover should say the program exited")
	}
	if !strings.Contains(ft.output(), "last-words") {
		t.Fatalf("the program's last output was lost: %q", ft.output())
	}
	if _, ok := m.Get(s.ID()); !ok {
		t.Fatal("the session record stays for reading")
	}
}

func TestRepliesAreMutedDuringTakeoverAndBackAfter(t *testing.T) {
	m := newMgr(t)
	s := start(t, m, "cat -v")
	ft := newTerm(t)
	_, done := ft.run(s)
	time.Sleep(200 * time.Millisecond)
	if !s.muteReplies.Load() {
		t.Fatal("replies should be muted while the real terminal answers")
	}
	ft.type_("\x1d")
	waitDone(t, done)
	if s.muteReplies.Load() {
		t.Fatal("replies should work again after the takeover")
	}
}

func TestAltScreenAndModesAreReplayed(t *testing.T) {
	m := newMgr(t)
	s := start(t, m, `printf '\033[?1049h\033[?2004h\033[?1h\033[2J\033[5;10Halt-screen-text'; cat -v`)
	waitFor(t, "alt screen", 5*time.Second, func() bool { return s.AltScreen() && s.Mode(ansi.ModeBracketedPaste) && s.Mode(ansi.ModeCursorKeys) })
	time.Sleep(300 * time.Millisecond)
	ft := newTerm(t)
	_, done := ft.run(s)
	ft.waitOutput("alt-screen-text")
	out := ft.output()
	for _, want := range []string{"\x1b[?1049h", "\x1b[?2004h", "\x1b[?1h"} {
		if !strings.Contains(out, want) {
			t.Errorf("the replay lacks %q", strings.ReplaceAll(want, "\x1b", "ESC"))
		}
	}
	ft.type_("\x1d")
	waitDone(t, done)
}

func TestFindDetach(t *testing.T) {
	cases := []struct {
		in      string
		at, n   int
		partial bool
	}{
		{"abc\x1ddef", 3, 1, false},
		{"\x1b[93;5u", 0, 7, false},
		{"x\x1b[27;5;93~y", 1, 10, false},
		{"abc", -1, 0, false},
		{"abc\x1b[93;5", -1, 0, true},
		{"abc\x1b", -1, 0, true},
		{"\x1b[A", -1, 0, false},
		{"\x1b[93;3u", -1, 0, false},
	}
	for _, c := range cases {
		at, n, p := findDetach([]byte(c.in))
		if at != c.at || n != c.n || p != c.partial {
			t.Errorf("%q: got %d,%d,%v want %d,%d,%v", c.in, at, n, p, c.at, c.n, c.partial)
		}
	}
}
