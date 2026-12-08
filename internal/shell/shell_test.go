package shell

import (
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func waitFor(t *testing.T, what string, d time.Duration, cond func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for !cond() {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func newMgr(t *testing.T) *Manager {
	t.Helper()
	m := New(Options{Grace: 500 * time.Millisecond})
	t.Cleanup(m.Shutdown)
	return m
}

func start(t *testing.T, m *Manager, script string) *Session {
	t.Helper()
	s, err := m.Start(Spec{Command: script, Cwd: t.TempDir(), QuietAfter: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func has(s *Session, sub string) func() bool {
	return func() bool { return strings.Contains(s.Output(Query{Lines: 200}).Text, sub) }
}

func TestOutputIsRenderedAndStateGoesRunningQuietExited(t *testing.T) {
	m := newMgr(t)
	s := start(t, m, "echo hello; sleep 1.2; echo again; exit 3")
	waitFor(t, "hello", 5*time.Second, has(s, "hello"))
	if s.State() != Running {
		t.Fatalf("state %s", s.State())
	}
	waitFor(t, "quiet", 3*time.Second, func() bool { return s.State() == Quiet })
	waitFor(t, "more output makes it running again", 5*time.Second, has(s, "again"))
	waitFor(t, "exit", 5*time.Second, func() bool { return s.State() == Exited })
	<-s.Done()
	i := s.Info()
	if i.ExitCode != 3 || i.State != Exited || i.ID == "" || i.Name != i.ID || !strings.Contains(i.LastLine, "again") {
		t.Fatalf("%+v", i)
	}
	if got := s.Output(Query{}).Text; !strings.Contains(got, "hello") || !strings.Contains(got, "again") {
		t.Fatalf("output after exit: %q", got)
	}
	if err := s.Send(Input{Text: "x"}); err == nil {
		t.Fatal("writing to an exited session must fail")
	}
}

func TestSessionsDoNotGetCreampisPrivateEnvironment(t *testing.T) {
	t.Setenv("CREAMPI_BRIDGE_TOKEN", "sekret")
	t.Setenv("TMUX", "/tmp/tmux-1/default,1,0")
	m := newMgr(t)
	s := start(t, m, `echo "tok=[$CREAMPI_BRIDGE_TOKEN] tmux=[$TMUX] term=[$TERM]"`)
	waitFor(t, "env line", 5*time.Second, has(s, "term=["))
	got := s.Output(Query{}).Text
	if !strings.Contains(got, "tok=[] tmux=[] term=[xterm-256color]") {
		t.Fatalf("%q", got)
	}
}

// A program that asks the terminal who it is must get an answer and carry on.
func TestTerminalQueryIsAnsweredAndTheProgramDoesNotHang(t *testing.T) {
	bash, err := exec.LookPath("bash") // the script uses read -d and -t, which /bin/sh (dash) lacks
	if err != nil {
		t.Skip("bash needed")
	}
	m := newMgr(t)
	script := `stty raw -echo; printf '\033[c'; IFS= read -r -d c -t 4 reply; stty sane; echo "GOT:${#reply}"`
	s := start(t, m, bash+" -c '"+strings.ReplaceAll(script, "'", `'\''`)+"'")
	waitFor(t, "a reply", 6*time.Second, func() bool {
		out := s.Output(Query{}).Text
		i := strings.Index(out, "GOT:")
		return i >= 0 && strings.TrimSpace(out[i+4:]) != "" && strings.TrimSpace(out[i+4:]) != "0"
	})
	// and agent queries kept working the whole time
	if s.Output(Query{}).Total == 0 {
		t.Fatal("no output")
	}
}

func TestMutedRepliesLeaveTheQueryUnanswered(t *testing.T) {
	m := newMgr(t)
	s, err := m.Start(Spec{Command: `sleep 0.4; stty raw -echo; printf '\033[c'; IFS= read -r -d c -t 1 reply; stty sane; echo "GOT:${#reply}"`, Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	s.MuteReplies(true)
	waitFor(t, "the timeout path", 6*time.Second, has(s, "GOT:0"))
}

func TestRawSubscriberThatFallsBehindIsDroppedAndTheReaderNeverWaits(t *testing.T) {
	m := newMgr(t)
	s := start(t, m, "sleep 0.3; yes abcdefghijklmnopqrstuvwxyz | head -n 80000; echo line-done; sleep 0.5")
	slow := s.Subscribe() // never read
	fast := s.Subscribe()
	var got atomic.Int64
	go func() {
		for b := range fast.C {
			got.Add(int64(len(b)))
		}
	}()
	waitFor(t, "all output", 60*time.Second, func() bool { // the raw ring is cheap to poll; the rendered screen is not, under a flood
		d, _, _ := s.Ring().Since(0)
		return strings.Contains(string(d), "line-done")
	})
	if !slow.Dropped() {
		t.Fatal("the slow subscriber should have been dropped")
	}
	if fast.Dropped() || got.Load() == 0 {
		t.Fatalf("the fast subscriber was affected: dropped=%v bytes=%d", fast.Dropped(), got.Load())
	}
}

func TestWatchersGetCoalescedSignals(t *testing.T) {
	m := newMgr(t)
	s := start(t, m, "sleep 0.3; echo a; echo b; echo c; sleep 0.3")
	w, stop := s.Watch()
	defer stop()
	select {
	case <-w:
	case <-time.After(5 * time.Second):
		t.Fatal("no screen change signal")
	}
}

func TestIDsAreReadableAndUnique(t *testing.T) {
	m := newMgr(t)
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		s := start(t, m, "sleep 5")
		if !strings.Contains(s.ID(), "-") || seen[s.ID()] {
			t.Fatalf("id %q", s.ID())
		}
		seen[s.ID()] = true
	}
	if len(m.Running()) != 20 {
		t.Fatalf("%d running", len(m.Running()))
	}
}

func TestRingKeepsTheTailAndReportsDroppedOutput(t *testing.T) {
	r := NewRing(10)
	r.Write([]byte("0123456789"))
	if d, end, tr := r.Since(0); string(d) != "0123456789" || end != 10 || tr {
		t.Fatalf("%q %d %v", d, end, tr)
	}
	r.Write([]byte("abc"))
	d, end, tr := r.Since(0)
	if string(d) != "3456789abc" || end != 13 || !tr {
		t.Fatalf("%q %d %v", d, end, tr)
	}
	if d, _, tr := r.Since(11); string(d) != "bc" || tr {
		t.Fatalf("%q %v", d, tr)
	}
	r.Write([]byte(strings.Repeat("x", 25)))
	if d, end, tr := r.Since(5); len(d) != 10 || end != 38 || !tr {
		t.Fatalf("%d %d %v", len(d), end, tr)
	}
	if d, _, _ := r.Since(99); len(d) != 0 {
		t.Fatal("an offset past the end returns nothing")
	}
}

func TestEncodeKeys(t *testing.T) {
	cases := []struct {
		name string
		app  bool
		want string
	}{
		{"enter", false, "\r"}, {"tab", false, "\t"}, {"shift+tab", false, "\x1b[Z"}, {"esc", false, "\x1b"},
		{"backspace", false, "\x7f"}, {"space", false, " "}, {"ctrl+c", false, "\x03"}, {"ctrl+d", false, "\x04"},
		{"ctrl+]", false, "\x1d"}, {"ctrl+space", false, "\x00"}, {"alt+x", false, "\x1bx"}, {"alt+enter", false, "\x1b\r"},
		{"up", false, "\x1b[A"}, {"up", true, "\x1bOA"}, {"home", false, "\x1b[H"}, {"end", true, "\x1bOF"},
		{"ctrl+up", false, "\x1b[1;5A"}, {"shift+left", true, "\x1b[1;2D"}, {"ctrl+alt+right", false, "\x1b[1;7C"},
		{"delete", false, "\x1b[3~"}, {"pgup", false, "\x1b[5~"}, {"ctrl+pgdn", false, "\x1b[6;5~"},
		{"f1", false, "\x1bOP"}, {"f5", false, "\x1b[15~"}, {"f12", false, "\x1b[24~"}, {"shift+f5", false, "\x1b[15;2~"},
		{"a", false, "a"}, {"shift+a", false, "A"}, {"+", false, "+"}, {"ctrl++", false, ""},
	}
	for _, c := range cases {
		got, err := EncodeKey(c.name, c.app)
		if c.want == "" {
			if err == nil {
				t.Errorf("%s: expected an error, got %q", c.name, got)
			}
			continue
		}
		if err != nil || string(got) != c.want {
			t.Errorf("%s (app=%v): got %q err %v, want %q", c.name, c.app, got, err, c.want)
		}
	}
	for _, bad := range []string{"hyper+x", "wat", "f13", ""} {
		if _, err := EncodeKey(bad, false); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
	b, err := ParseHex([]string{"0x1b", "5b", `\x41`})
	if err != nil || string(b) != "\x1b[A" {
		t.Fatalf("%q %v", b, err)
	}
	if _, err := ParseHex([]string{"zz"}); err == nil {
		t.Fatal("bad hex")
	}
}

func TestInputTextKeysHexAndSubmitReachTheProgram(t *testing.T) {
	m := newMgr(t)
	s := start(t, m, "cat -t")
	waitFor(t, "cat running", 3*time.Second, func() bool { return s.State() != Exited })
	time.Sleep(150 * time.Millisecond)
	if err := s.Send(Input{Text: "hi", Keys: []string{"up", "alt+x"}, Hex: []string{"0x09"}, Submit: true}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "echoed bytes", 5*time.Second, has(s, "hi^[[A^[x^I"))
	if err := s.Send(Input{}); err == nil {
		t.Fatal("empty input is an error")
	}
	if err := s.Send(Input{Keys: []string{"nope"}}); err == nil {
		t.Fatal("unknown key is an error")
	}
	if err := s.Send(Input{Keys: []string{"ctrl+d"}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "cat quits on ctrl+d", 5*time.Second, func() bool { return s.State() == Exited })
}

func TestPasteIsBracketedOnlyWhenTheProgramAskedForIt(t *testing.T) {
	m := newMgr(t)
	off := start(t, m, "cat -v")
	on := start(t, m, `printf '\033[?2004h'; cat -v`)
	waitFor(t, "mode tracked", 5*time.Second, func() bool { return on.Mode(ansi.ModeBracketedPaste) })
	time.Sleep(150 * time.Millisecond)
	if off.Mode(ansi.ModeBracketedPaste) {
		t.Fatal("mode should be off")
	}
	_ = off.Send(Input{Paste: "one\n"})
	_ = on.Send(Input{Paste: "two\n"})
	waitFor(t, "plain paste", 5*time.Second, has(off, "one"))
	waitFor(t, "bracketed paste", 5*time.Second, has(on, "^[[200~two"))
	if strings.Contains(off.Output(Query{}).Text, "200~") {
		t.Fatal("paste was bracketed for a program that did not ask")
	}
}

func lines(n int) string {
	return "i=1; while [ $i -le " + itoa(n) + " ]; do echo row-$i; i=$((i+1)); done; sleep 3"
}
func itoa(n int) string {
	return strings.TrimSpace(strings.Repeat(" ", 0) + string(rune('0'+n/100%10)) + string(rune('0'+n/10%10)) + string(rune('0'+n%10)))
}

func TestTailPagingAndLimits(t *testing.T) {
	m := newMgr(t)
	s := start(t, m, lines(120))
	waitFor(t, "120 rows", 8*time.Second, has(s, "row-120"))
	// default: the last 20 lines
	r := s.Output(Query{})
	if r.Lines != 20 || !strings.HasSuffix(r.Text, "row-120") || !strings.HasPrefix(r.Text, "row-101") {
		t.Fatalf("%d %q", r.Lines, r.Text)
	}
	// more than the maximum is cut to 200 lines
	if r = s.Output(Query{Lines: 5000}); r.Lines > MaxLines || r.Lines != min(r.Total, MaxLines) {
		t.Fatalf("lines %d total %d", r.Lines, r.Total)
	}
	// paging by offset from the first line of all output
	p1 := s.Output(Query{Paged: true, Offset: 0, Lines: 5})
	p2 := s.Output(Query{Paged: true, Offset: p1.Next, Lines: 5})
	if p1.Lines != 5 || p2.Offset != p1.Next || p2.Next != p1.Next+5 || p1.Text == p2.Text {
		t.Fatalf("%+v %+v", p1, p2)
	}
	first := strings.Split(s.Output(Query{Paged: true, Lines: 200}).Text, "\n")
	if len(first) == 0 || !strings.Contains(strings.Join(first, "\n"), "row-1") {
		t.Fatal("paging from 0 did not reach the first row")
	}
	if past := s.Output(Query{Paged: true, Offset: 100000}); past.Lines != 0 || past.Text != "" {
		t.Fatalf("%+v", past)
	}
	// the character cap
	c := s.Output(Query{Lines: 200, MaxChars: 30})
	if len(c.Text) > 30+len("…") || !c.Truncated {
		t.Fatalf("%d %v %q", len(c.Text), c.Truncated, c.Text)
	}
	if big := s.Output(Query{MaxChars: 10_000_000}); len(big.Text) > MaxChars+8 {
		t.Fatal("max chars not enforced")
	}
}

func TestIncrementalReturnsOnlyNewLinesPerCaller(t *testing.T) {
	m := newMgr(t)
	s := start(t, m, "echo one; echo two; sleep 0.6; echo three; echo four; sleep 3")
	waitFor(t, "two", 5*time.Second, has(s, "two"))
	a1 := s.Output(Query{Incremental: true, Caller: "agent-a"})
	if !strings.Contains(a1.Text, "one") || !strings.Contains(a1.Text, "two") || strings.Contains(a1.Text, "three") {
		t.Fatalf("first: %q", a1.Text)
	}
	waitFor(t, "four", 5*time.Second, has(s, "four"))
	a2 := s.Output(Query{Incremental: true, Caller: "agent-a"})
	if strings.Contains(a2.Text, "one") || strings.Contains(a2.Text, "two") || !strings.Contains(a2.Text, "three") || !strings.Contains(a2.Text, "four") {
		t.Fatalf("second: %q", a2.Text)
	}
	if a3 := s.Output(Query{Incremental: true, Caller: "agent-a"}); a3.Text != "" {
		t.Fatalf("third should be empty: %q", a3.Text)
	}
	// another caller has its own cursor
	if b := s.Output(Query{Incremental: true, Caller: "agent-b"}); !strings.Contains(b.Text, "one") {
		t.Fatalf("b: %q", b.Text)
	}
}

func TestDrainReturnsNewRawOutputAndFlagsDroppedOutput(t *testing.T) {
	m := New(Options{RingBytes: 4096, Grace: 300 * time.Millisecond})
	t.Cleanup(m.Shutdown)
	s := start(t, m, "echo first; sleep 0.5; echo second; sleep 0.5; i=0; while [ $i -lt 2000 ]; do echo flood-$i; i=$((i+1)); done; sleep 3")
	waitFor(t, "first", 5*time.Second, has(s, "first"))
	d1 := s.Output(Query{Drain: true, Caller: "x"})
	if !strings.Contains(d1.Text, "first") || d1.Truncated {
		t.Fatalf("%q %v", d1.Text, d1.Truncated)
	}
	waitFor(t, "second", 5*time.Second, has(s, "second"))
	time.Sleep(100 * time.Millisecond)
	d2 := s.Output(Query{Drain: true, Caller: "x"})
	if strings.Contains(d2.Text, "first") || !strings.Contains(d2.Text, "second") {
		t.Fatalf("d2 %q", d2.Text)
	}
	waitFor(t, "flood", 10*time.Second, has(s, "flood-1999"))
	d3 := s.Output(Query{Drain: true, Caller: "x", MaxChars: 50_000})
	if strings.Contains(d3.Text, "\x1b") {
		t.Fatal("escape codes should be stripped from drained text")
	}
	if !d3.Truncated {
		t.Fatal("output older than the ring was dropped but not flagged")
	}
	if !strings.Contains(d3.Text, "flood-1999") {
		t.Fatal("the newest output must be kept")
	}
	// a caller that never drained starts at the oldest byte kept
	if d := s.Output(Query{Drain: true, Caller: "late"}); !d.Truncated {
		t.Fatal("a late caller must be told older output is gone")
	}
}

func TestResizeChangesPtyAndScreen(t *testing.T) {
	m := newMgr(t)
	s := start(t, m, `sleep 0.3; stty size; trap 'stty size' WINCH; for i in 1 2 3 4 5 6 7 8 9 10; do sleep 0.3; done`)
	waitFor(t, "initial size", 5*time.Second, has(s, "40 120"))
	if err := s.Resize(90, 30); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "new size", 5*time.Second, has(s, "30 90"))
	if s.Emulator().Width() != 90 || s.Emulator().Height() != 30 || s.Info().Cols != 90 {
		t.Fatal("emulator size not updated")
	}
	if err := s.Resize(1, 1); err == nil {
		t.Fatal("tiny sizes are refused")
	}
}

func TestStartErrorsAndDirectArgv(t *testing.T) {
	m := newMgr(t)
	if _, err := m.Start(Spec{Argv: []string{"/definitely/not/here"}}); err == nil {
		t.Fatal("expected an error")
	}
	s, err := m.Start(Spec{Argv: []string{"/bin/echo", "direct", "args"}, Cwd: os.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "output", 5*time.Second, has(s, "direct args"))
	if err := m.Kill("nope"); err == nil {
		t.Fatal("unknown id")
	}
	<-s.Done()
	if err := m.Dismiss(s.ID()); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Get(s.ID()); ok || len(m.List()) != 0 {
		t.Fatal("dismissed session still listed")
	}
}

// A profile's secrets reach shell sessions through Options.Env; creampi's own variables still do not.
func TestSessionsGetTheProfilesSecretsButNotCreampisPrivateVariables(t *testing.T) {
	t.Setenv("CREAMPI_BRIDGE_TOKEN", "private")
	m := New(Options{Grace: 500 * time.Millisecond, Env: func() []string {
		return Overlay([]string{"CREAMPI_BRIDGE_TOKEN=private", "KEEP=1"}, map[string]string{"RAILWAY_TOKEN": "rw-value"})
	}})
	t.Cleanup(m.Shutdown)
	s := start(t, m, `echo "rw=[$RAILWAY_TOKEN] keep=[$KEEP] priv=[$CREAMPI_BRIDGE_TOKEN]"`)
	waitFor(t, "env line", 5*time.Second, has(s, "priv=["))
	if got := s.Output(Query{}).Text; !strings.Contains(got, "rw=[rw-value] keep=[1] priv=[]") {
		t.Fatalf("%q", got)
	}
}

func Overlay(env []string, set map[string]string) []string {
	for k, v := range set {
		env = append(env, k+"="+v)
	}
	return env
}
